package impl

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

type service struct {
	root     string
	embedder embedservice.Service
	stores   func(ctx context.Context, tenant uint64) (indexservice.Store, error)
	events   volumeservice.FileEvents
	debounce time.Duration
	chunker  chunker

	settle func(ctx context.Context, tenant uint64, model string, dimensions int) error
	parts  []*part // what else search covers

	movedMu sync.Mutex
	moved   map[string]string // a file under a new name -> its old one, until it is indexed

	settling settling
	queue    *queue
	indexMu  sync.Mutex // one file is indexed at a time
}

// start runs the indexing worker and queues files the bus reports written.
// The wait it gives returns once ctx has ended and nothing is being indexed.
func (s *service) start(ctx context.Context) (wait func()) {
	var working sync.WaitGroup
	working.Go(func() {
		s.queue.run(ctx, func(file string, force bool) {
			_, _, failure := s.indexFile(features.BackgroundArgs(ctx), file, force, force) // logged by Fail
			s.settling.note(file, failure)
			if failure != nil && passing(failure.Code) {
				s.queue.retry(file)
			} else {
				s.queue.settled(file)
			}
		}, func() { s.settleNow(ctx) })
	})
	for _, p := range s.parts {
		working.Go(func() { p.run(ctx) })
	}
	if s.events != nil {
		s.events.Subscribe(func(e volumeservice.FileEvent) {
			if !indexable(e.File) {
				return
			}
			switch e.Op {
			case volumeservice.FileMoved:
				s.movedMu.Lock()
				if s.moved == nil {
					s.moved = map[string]string{}
				}
				s.moved[e.File] = e.From
				s.movedMu.Unlock()
				s.queue.push(e.File, false) // first, for the vectors of the old name
				s.queue.push(e.From, false)
			case volumeservice.FileDeleted, volumeservice.FileRead:
				s.queue.push(e.File, false) // nobody is typing in it
			default:
				s.queue.touch(e.File)
			}
		})
	}
	return working.Wait
}

// movedFrom is the name a file had before, once.
func (s *service) movedFrom(file string) string {
	s.movedMu.Lock()
	defer s.movedMu.Unlock()
	from := s.moved[file]
	delete(s.moved, file)
	return from
}

// passing reports a failure worth trying again: the embedding model was
// busy, limited or out of reach.
func passing(code uint16) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// indexable reports whether file is one of a kind whose text is read, rather
// than a dotted one such as a sidecar or a temp file.
func indexable(file string) bool {
	base := filepath.Base(file)
	_, fileType, ok := kbservice.SplitFile(base)
	return ok && volumeservice.IsText(fileType)
}

// fileType is a file's type from its name.
func fileType(file string) string {
	_, t, _ := kbservice.SplitFile(filepath.Base(file))
	return t
}

// tenantOf is the tenant whose root holds file, and that root (forge
// 68s-1); 0 for a file outside every tenant's root.
func (s *service) tenantOf(file string) (uint64, string) {
	tenant, root, ok := kbservice.TenantOfFile(s.root, file)
	if !ok {
		return 0, ""
	}
	return tenant, root
}

// storeOf is tenant's store of chunks, in its own LanceDB directory.
func (s *service) storeOf(ctx context.Context, tenant uint64) (indexservice.Store, error) {
	return s.stores(ctx, tenant)
}

// tenantFor is the tenant a request reads; work naming none is the
// default tenant's.
func tenantFor(p features.Principal) uint64 {
	if p.TenantID == 0 {
		return features.LocalTenantID
	}
	return p.TenantID
}

// volumeOf returns the ID of the volume holding file, or 0 outside a volume.
func (s *service) volumeOf(file string) uint64 {
	_, root := s.tenantOf(file)
	for dir := filepath.Dir(file); ; dir = filepath.Dir(dir) {
		if volumeservice.IsVolume(dir) {
			marker, err := volumeservice.ReadMarker(dir)
			if err != nil {
				return 0
			}
			return marker.ID
		}
		if dir == root || root == "" || dir == filepath.Dir(dir) {
			return 0
		}
	}
}

// rel is file relative to its tenant's root with '/' separators, the key
// both stores use.
func (s *service) rel(file string) string {
	_, root := s.tenantOf(file)
	if root == "" {
		return filepath.Base(file)
	}
	return volumeservice.Rel(root, file)
}

// abs is tenant's file at rel.
func (s *service) abs(tenant uint64, rel string) string {
	return filepath.Join(kbservice.TenantRoot(s.root, tenant), filepath.FromSlash(rel))
}

// folders splits a store path into the folders down to the file's name,
// without the extension, and the file's type.
func folders(rel string) ([]string, string) {
	parts := strings.Split(rel, "/")
	base, fileType, _ := kbservice.SplitFile(parts[len(parts)-1])
	parts[len(parts)-1] = base
	return parts, fileType
}

var log = logging.In("index")

func failed(resp features.ServiceResponse) *features.ServiceResponse {
	if resp.Code >= 300 {
		return &resp
	}
	return nil
}

// title is a file's name without its extension.
func title(file string) string {
	if base, _, ok := kbservice.SplitFile(filepath.Base(file)); ok {
		return base
	}
	return strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
}
