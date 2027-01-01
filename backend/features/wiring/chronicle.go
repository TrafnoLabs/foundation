package wiring

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/chronicle/entries"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/project"
)

// memory is what the commands over Chronicles need of the server.
func (e *Env) memory() entries.Deps {
	var d entries.Deps
	if e == nil {
		return d
	}
	d.Changes = e.ChronicleChanges
	if e.Chronicle != nil {
		d.Entries = e.Chronicle()
	}
	d.Projections, _ = e.RecordDeps().Projections.(*project.Projections)
	return d
}

// A person's own Chronicles made and changed by commands (forge 77g-6).
func init() {
	var env *Env
	Register(Feature{
		Name: "chronicle",
		Contribute: func(reg *extensions.Registry, e *Env) error {
			if e != nil {
				env = e
			}
			entries.Contribute(reg, e.memory)
			return nil
		},
		SeedTenant: func(ctx context.Context, s Started, tenant uint64) error {
			p, ok := s.Store.(*project.Projections)
			d := env.memory()
			if !ok || d.Entries == nil {
				return nil
			}
			return entries.Follow(ctx, d, p, tenant)
		},
	})
}
