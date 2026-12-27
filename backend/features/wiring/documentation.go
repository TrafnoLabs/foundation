package wiring

import (
	"context"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	kblive "github.com/SgtFlame/foundation/backend/features/kb/live"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// Which guides of the documentation a reader is shown (forge 170j-12): the
// documentation section and the kb.documentation query.
func init() {
	Register(Feature{
		Name: "documentation",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			kblive.ContributeGuides(reg, func() string { return env.Knowledge().Root }, DocumentationGuides(func() *Env { return env }))
			return nil
		},
	})
}

// DocumentationGuides decides it from the installs of the reader's tenant
// and their documentation setting. Until the server is up, no guide is left
// out.
func DocumentationGuides(env func() *Env) *volumeservice.Guides {
	return &volumeservice.Guides{
		Installed: func(ctx context.Context, tenant uint64, app string) bool {
			store := env().RecordDeps().Projections
			if store == nil {
				return true
			}
			_, ok := installs.Running(ctx, store, tenant, app)
			return ok
		},
		Tenants: func(ctx context.Context, user uint64) []uint64 {
			e := env()
			if e == nil || e.Identity == nil {
				return nil
			}
			tenants, err := identity.TenantLister(e.Identity.DB)(ctx, user)
			if err != nil {
				return nil
			}
			var ids []uint64
			for _, t := range tenants {
				ids = append(ids, t.ID)
			}
			return ids
		},
		All: func(args foundation.ServiceArgs) bool {
			e := env()
			return e != nil && kblive.EveryApp(e.Config, args)
		},
	}
}
