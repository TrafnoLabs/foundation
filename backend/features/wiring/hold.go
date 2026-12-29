package wiring

import (
	"context"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/hold/release"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/jobs"
)

// Work held after a restore (forge 23d-7d): the work.hold query and the
// calls that list and release it. serve holds the work itself.
func init() {
	Register(Feature{
		Name: "hold",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			release.Contribute(reg, func() release.Deps {
				if env == nil || env.Work == nil || env.Identity == nil {
					return release.Deps{}
				}
				c := env.Connections()
				return release.Deps{Hold: env.Work, Jobs: jobs.Deps{Projections: c.Projections, Bus: c.Bus, Config: env.Config},
					Tenants: func(ctx context.Context) ([]release.Tenant, error) { return heldTenants(ctx, env) }}
			})
			return nil
		},
	})
}

// heldTenants are the tenants whose jobs serve runs: the default one, and
// every other.
func heldTenants(ctx context.Context, env *Env) ([]release.Tenant, error) {
	var rows []identity.Tenant
	if err := env.Identity.DB.WithContext(ctx).Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	if err := identity.HidePersonal(ctx, env.Identity.DB, rows, 0); err != nil {
		return nil, err
	}
	out := []release.Tenant{}
	first := false
	for _, r := range rows {
		first = first || r.ID == foundation.LocalTenantID
		out = append(out, release.Tenant{ID: r.ID, Name: r.Name})
	}
	if !first {
		out = append([]release.Tenant{{ID: foundation.LocalTenantID, Name: "Default"}}, out...)
	}
	return out, nil
}
