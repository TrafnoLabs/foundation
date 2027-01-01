package chronicle

import "github.com/SgtFlame/foundation/backend/features/events"

// Changed says that something of a project's story bible changed (forge
// 81b-1): an entry, a link or a type. It names the project, and the entry
// when it is one, and holds nothing of either. With an empty Scope it is a
// person's own memory in the tenant that changed (forge 099-181); whoever
// follows story bibles passes over those (IsProject).
type Changed struct {
	TenantID uint64
	Scope    string
	EntryID  uint64
}

// BusTenant is the event's tenant (events.Tenanted).
func (c Changed) BusTenant() uint64 { return c.TenantID }

// Changes carries Changed to those who have the bible open, through the
// story queries (features/manuscript/story), and to who has their own
// Chronicles open (chronicle.revision).
type Changes = events.Bus[Changed]

func NewChanges() *Changes { return events.NewBus[Changed]() }
