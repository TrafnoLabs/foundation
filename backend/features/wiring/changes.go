package wiring

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/chronicle/entries"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/changes"
	"github.com/nats-io/nats.go/jetstream"
)

// Previews of changes, and applying exactly what was previewed (forge
// 77b-1): change.preview and change.apply.
func init() {
	Register(Feature{
		Name: "changes",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			changes.Contribute(reg, func() changes.Deps {
				d := changes.Deps{Reg: reg, Areas: map[live.Area]changes.Area{live.AreaMemory: entries.Area(env.memory)}}
				if env == nil {
					return d
				}
				if env.Records != nil {
					d.Records, d.Bus = *env.Records, env.Records.Bus
				}
				d.JetStream = func(ctx context.Context, tenant uint64) (jetstream.JetStream, error) {
					return env.JetStreamFor(ctx, tenant)
				}
				d.TenantName = func(ctx context.Context, tenant uint64) string {
					if env.Identity == nil {
						return ""
					}
					return identity.TenantName(ctx, env.Identity.DB, tenant)
				}
				return d
			})
			return nil
		},
	})
}
