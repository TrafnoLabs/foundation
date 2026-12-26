package chronicle

import "github.com/SgtFlame/foundation/backend/features/events"

// Changed says that something of a project's story bible changed (forge
// 81b-1): an entry, a link or a type. It names the project, and the entry
// when it is one, and holds nothing of either.
type Changed struct {
	TenantID uint64
	Scope    string
	EntryID  uint64
}

// BusTenant is the event's tenant (events.Tenanted).
func (c Changed) BusTenant() uint64 { return c.TenantID }

// Changes carries Changed to those who have the bible open, through the
// story queries (features/manuscript/story).
type Changes = events.Bus[Changed]

func NewChanges() *Changes { return events.NewBus[Changed]() }
