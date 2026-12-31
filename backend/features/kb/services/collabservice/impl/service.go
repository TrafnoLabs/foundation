package impl

import (
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

type service struct {
	root        string
	gracePeriod time.Duration // how long an empty room is kept, so a reload rejoins it
	events      volumeservice.FileEvents

	// files is held for writing while a file is renamed or deleted, and for
	// reading while one is saved or opened; taken before mu
	files sync.RWMutex

	mu     sync.Mutex
	rooms  map[uint64]*room
	byPath map[string]*room // by document key: a file's absolute path, doc:<key> for others
	kinds  func(kind string) (collabservice.DocumentKind, bool)
}

func (s *service) room(id uint64) *room {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rooms[id]
}

// dropRoom forgets r unless a client rejoined it meanwhile.
func (s *service) dropRoom(r *room) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.empty() && s.rooms[r.id] == r {
		delete(s.rooms, r.id)
		delete(s.byPath, r.doc.key())
		r.drop()
	}
}

// forgetRoom drops r at once, clients or not (a refused suggestion,
// 35b-3): whoever opens its document next gets a new room.
func (s *service) forgetRoom(r *room) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rooms[r.id] == r {
		delete(s.rooms, r.id)
		delete(s.byPath, r.doc.key())
	}
	r.drop()
}

func (s *service) rel(p string) string {
	return volumeservice.Rel(s.rootOf(p), p)
}

var log = volumeservice.Log.Tags("collab")

// rootOf is the knowledge base root of the tenant whose files hold p
// (forge 68s-1): the root under which p was resolved.
func (s *service) rootOf(p string) string {
	if _, root, ok := kbservice.TenantOfFile(s.root, p); ok {
		return root
	}
	return s.root
}
