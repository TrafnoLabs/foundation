package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/updates"
	"github.com/SgtFlame/foundation/backend/features/apps/updates/nodes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// An app's own copy of a shared prefab (forge 97a-1): app.adopt.
func init() {
	Register(Feature{
		Name: "appupdates",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			updates.Contribute(reg, func() updates.Deps {
				d := env.RecordDeps()
				p, _ := d.Projections.(branches.Projections)
				return updates.Deps{Bus: d.Bus, Projections: p}
			})
			nodes.Contribute(reg, AppCatalog) // Review update and Take update (forge 97d-1)
			return nil
		},
	})
}
