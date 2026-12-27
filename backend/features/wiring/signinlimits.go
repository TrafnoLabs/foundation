package wiring

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity/limits"
	"github.com/nats-io/nats.go/jetstream"
)

// The sign-in limits (forge 88l-1): their settings, and the counter that
// every place checking a member's password asks.
func init() {
	Register(Feature{
		Name: "signinlimits",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			limits.Contribute(reg)
			if env == nil {
				return nil
			}
			limits.Install(&limits.Limiter{
				JetStream: func() jetstream.JetStream {
					if env.Identity == nil {
						return nil
					}
					return env.Identity.JetStream()
				},
				Settings: func(ctx context.Context) limits.Settings {
					if env.Config == nil {
						return limits.DefaultSettings
					}
					s, _ := config.Read[limits.Settings](env.Config, deploymentArgs(ctx), limits.SectionID)
					return s
				},
			})
			return nil
		},
	})
}
