package wiring

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/myday"
)

// My day (forge 79c-1): today and tomorrow in every tenant a person belongs
// to, joined for their own connection.
func init() {
	Register(Feature{
		Name: "myday",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			myday.Contribute(reg, func() myday.Deps {
				if env == nil || env.Identity == nil {
					return myday.Deps{}
				}
				return myday.Deps{Subscriptions: env.Subscriptions, Tenants: func(ctx context.Context, user uint64) ([]myday.Tenant, error) {
					list, err := identity.DayTenants(ctx, env.Identity.DB, user)
					out := make([]myday.Tenant, 0, len(list))
					for _, t := range list {
						out = append(out, myday.Tenant{ID: t.ID, Name: t.Name, Personal: t.Personal(), Asks: t.Asks})
					}
					return out, err
				}}
			})
			return nil
		},
	})
}
