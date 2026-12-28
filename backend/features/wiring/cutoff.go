package wiring

import (
	"context"

	core "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
)

// The live connections of an account that is switched off, signed out
// everywhere (forge 88l-2), or taken out of the tenant, end (forge 77a-2).
func init() {
	Register(Feature{
		Name: "cutoff",
		Contribute: func(_ *extensions.Registry, env *Env) error {
			if env != nil {
				liveservice.SetBarred(func(ctx context.Context, p core.Principal) string {
					if env.Identity == nil {
						return ""
					}
					return identity.AccessEnded(ctx, env.Identity.DB, p)
				})
			}
			return nil
		},
	})
}
