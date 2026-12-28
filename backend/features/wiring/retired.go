package wiring

import (
	"context"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/retired"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

// What an application gone from Axiom left in the tenants is hidden at the
// server's start (forge 099-090).
func init() {
	Register(Feature{
		Name:       "retired",
		Contribute: func(*extensions.Registry, *Env) error { return nil },
		SeedTenant: func(ctx context.Context, s Started, t uint64) error {
			return retired.Hide(ctx, s.Store, s.Bus, t)
		},
		// SeedTenant leaves out the global tenant. This is not worth stopping
		// the server for.
		Seed: func(ctx context.Context, s Started) error {
			if err := retired.Hide(ctx, s.Store, s.Bus, foundation.GlobalTenantID); err != nil {
				logging.In("retired").Error(ctx, err, "cannot hide a retired app's parts in the global tenant")
			}
			return nil
		},
	})
}
