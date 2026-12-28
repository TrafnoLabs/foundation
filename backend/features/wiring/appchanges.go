package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/changes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Using one change to an app and taking it back (forge 97c-2).
func init() {
	Register(Feature{
		Name: "appchanges",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			changes.Contribute(reg, func() changes.Deps {
				d := env.RecordDeps()
				p, _ := d.Projections.(branches.Projections)
				return changes.Deps{Bus: d.Bus, Projections: p}
			})
			return nil
		},
	})
}
