// Package indexsource contributes the index's chunks to retrieval as the
// library source (documentation/ContextRetrieval.md): Volume text,
// on the Library side of the Chronicle ↔ Library dial.
package indexsource

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
)

// ID names the source in settings, round segments and feedback.
const ID = "library"

// Stores gives a tenant's store of chunks (forge 68s-1: each tenant's own).
type Stores func(ctx context.Context, tenant uint64) (indexservice.Store, error)

// Single keeps every tenant's chunks in one store (tests).
func Single(store indexservice.Store) Stores {
	return func(context.Context, uint64) (indexservice.Store, error) { return store, nil }
}

// Contribute registers the library source, searching the caller's
// tenant's store; base is the knowledge base directory holding each
// tenant's root, whose sidecars give each chunk's position, and guides says which of
// the documentation's guides a caller searches (nil: every one).
func Contribute(reg *extensions.Registry, stores Stores, base string, guides *volumeservice.Guides) {
	retrieval.Sources.Register(reg, retrieval.Source{
		Descriptor: extensions.Descriptor{ID: ID, Order: 200, Source: "index"},
		Title:      "Volumes",
		Axis:       retrieval.AxisLibrary,
		VectorSearch: func(ctx context.Context, vector []float32, k int, f retrieval.Filter) ([]retrieval.Segment, error) {
			return search(ctx, stores, base, guides, k, f, func(store indexservice.Store, filter indexservice.Filter) ([]indexservice.Match, error) {
				return store.VectorSearch(ctx, vector, k, filter)
			})
		},
		KeywordSearch: func(ctx context.Context, query string, k int, f retrieval.Filter) ([]retrieval.Segment, error) {
			return search(ctx, stores, base, guides, k, f, func(store indexservice.Store, filter indexservice.Filter) ([]indexservice.Match, error) {
				return store.KeywordSearch(ctx, query, k, filter)
			})
		},
	})
}

// search runs one search in the caller's tenant's store and, for a
// member of another tenant, in the global tenant's store narrowed to its
// global managed Volumes (forge 170j-6: the Axiom Documentation), taking
// the two rankings in turn up to k.
func search(ctx context.Context, stores Stores, base string, guides *volumeservice.Guides, k int, f retrieval.Filter,
	run func(indexservice.Store, indexservice.Filter) ([]indexservice.Match, error)) ([]retrieval.Segment, error) {
	src, store, err := tenantOf(ctx, stores, base)
	if err != nil {
		return nil, err
	}
	except := f.ExceptVolumeIDs
	if !f.Closed {
		// What is closed to AI is not found for one (forge 81c-1)
		except = slices.Clone(except)
		for id := range volumeservice.ClosedVolumes(src.root) {
			except = append(except, id)
		}
	}
	matches, err := run(store, indexservice.Filter{VolumeIDs: f.VolumeIDs, ExceptVolumeIDs: except, ExceptPaths: f.ExceptPaths})
	if err != nil {
		return nil, err
	}
	own := src.segments(readable(ctx, matches))
	ids := globalIDs(ctx, base, src.tenant, f)
	if len(ids) == 0 {
		return own, nil
	}
	gstore, err := stores(ctx, features.GlobalTenantID)
	if err != nil {
		return own, nil // the documentation is extra: a failing store leaves the caller's own results
	}
	unsearched := slices.Clone(f.ExceptPaths)
	if p, _, ok := features.CallFrom(ctx); ok {
		// The guides of applications the caller has not got (forge 170j-12)
		unsearched = append(unsearched, guides.Unsearched(features.ServiceArgs{Ctx: ctx, Principal: p}, base)...)
	}
	gmatches, err := run(gstore, indexservice.Filter{VolumeIDs: ids, ExceptPaths: unsearched})
	if err != nil {
		return own, nil
	}
	global := source{root: kbservice.TenantRoot(base, features.GlobalTenantID), tenant: features.GlobalTenantID}.segments(gmatches)
	out := make([]retrieval.Segment, 0, min(k, len(own)+len(global)))
	for i := 0; len(out) < k && (i < len(own) || i < len(global)); i++ {
		if i < len(own) {
			out = append(out, own[i])
		}
		if i < len(global) && len(out) < k {
			out = append(out, global[i])
		}
	}
	return out, nil
}

// globalIDs is the global managed Volumes the call's principal reads by
// being a member, narrowed by the filter; none for the global tenant
// itself (whose own search already holds them) or for a guest.
func globalIDs(ctx context.Context, base string, tenant uint64, f retrieval.Filter) []uint64 {
	if tenant == features.GlobalTenantID {
		return nil
	}
	if p, _, ok := features.CallFrom(ctx); ok && !volumeservice.MayReadGlobal(p) {
		return nil
	}
	var ids []uint64
	for _, id := range volumeservice.GlobalIDs(base) {
		if len(f.VolumeIDs) > 0 && !slices.Contains(f.VolumeIDs, id) {
			continue
		}
		if slices.Contains(f.ExceptVolumeIDs, id) {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// tenantOf is the call's tenant's root and store; a call naming no
// principal is the default tenant's.
func tenantOf(ctx context.Context, stores Stores, base string) (source, indexservice.Store, error) {
	p, _, _ := features.CallFrom(ctx)
	tenant := p.TenantID
	if tenant == 0 {
		tenant = features.LocalTenantID
	}
	store, err := stores(ctx, tenant)
	return source{root: kbservice.TenantRoot(base, tenant), tenant: tenant}, store, err
}

// readable keeps the matches in Volumes the call's principal may read.
func readable(ctx context.Context, matches []indexservice.Match) []indexservice.Match {
	p, _, ok := features.CallFrom(ctx)
	if !ok {
		return matches
	}
	may := map[uint64]bool{}
	out := matches[:0]
	for _, m := range matches {
		allowed, seen := may[m.VolumeID]
		if !seen {
			res := authz.Tenant(p) + "/" + authz.Resource("volume", m.VolumeID)
			allowed = authz.Check(ctx, p, "volume.read", res).Allowed
			may[m.VolumeID] = allowed
		}
		if allowed {
			out = append(out, m)
		}
	}
	return out
}

type source struct {
	root   string
	tenant uint64
}

// segments turns matches into segments, locating each chunk from its
// file's sidecar; positions are best effort.
func (s source) segments(matches []indexservice.Match) []retrieval.Segment {
	metas := map[string]indexservice.Meta{}
	classes := map[uint64]dataclass.Class{}
	out := make([]retrieval.Segment, 0, len(matches))
	for _, m := range matches {
		meta, ok := metas[m.Path]
		if !ok {
			meta, _ = indexservice.ReadMeta(filepath.Join(s.root, filepath.FromSlash(m.Path)))
			metas[m.Path] = meta
		}
		loc := retrieval.Location{VolumeID: m.VolumeID, Path: m.Path}
		if m.Ordinal < len(meta.Chunks) && meta.Chunks[m.Ordinal].Hash == m.Hash {
			c := meta.Chunks[m.Ordinal]
			loc.Start, loc.End, loc.StartLine, loc.EndLine, loc.Heading = c.Start, c.End, c.StartLine, c.EndLine, c.Heading
		}
		out = append(out, retrieval.Segment{
			SourceID: ID,
			ID:       m.Path + "#" + strconv.Itoa(m.Ordinal),
			Key:      m.Hash,
			Title:    title(m.Path, loc.Heading),
			Text:     m.Text,
			Location: loc,
			Class:    s.classOf(m.VolumeID, m.Path, classes),
		})
	}
	return out
}

// title is the file's folders and name without its extension, then its
// heading: "veritas/notes › Install".
func title(path, heading string) string {
	dir, base := "", path
	if i := strings.LastIndex(path, "/"); i >= 0 {
		dir, base = path[:i+1], path[i+1:]
	}
	if name, _, ok := kbservice.SplitFile(base); ok {
		base = name
	}
	if heading == "" {
		return dir + base
	}
	return dir + base + " › " + strings.ReplaceAll(heading, " > ", " › ")
}

// classOf is the data class of the Volume holding path (forge 64f-2),
// read once per Volume.
func (s source) classOf(volumeID uint64, path string, classes map[uint64]dataclass.Class) dataclass.Class {
	if c, ok := classes[volumeID]; ok {
		return c
	}
	c := volumeservice.ClassOf(s.root, filepath.Dir(filepath.Join(s.root, filepath.FromSlash(path))))
	classes[volumeID] = c
	return c
}
