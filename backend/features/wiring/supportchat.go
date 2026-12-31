package wiring

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/presence"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	supportchat "github.com/SgtFlame/foundation/backend/features/support/chat"
	"github.com/gin-gonic/gin"
)

// Website chat (forge 60j-1): the window and the button of the Support
// app's live chat, at /h/<tenant>/<chat>, for visitors without an account.
func init() {
	Register(Feature{
		Name: "supportchat",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			supportchat.ContributeShare(reg, func() data.Deps { return env.RecordDeps() }, func(ctx context.Context, tenant uint64) string {
				return formsBase(ctx, env, tenant)
			})
			return nil
		},
		Routes: func(router gin.IRouter, env *Env) {
			supportchat.Register(router, func() supportchat.Deps {
				users := env.RecordDeps().Users
				return supportchat.Deps{Records: env.RecordDeps(), Offer: func(ctx context.Context, tenant uint64) string { return helpOffer(ctx, env, tenant) }, Subscriptions: env.Subscriptions, JetStream: env.JetStreamFor, Presence: func() *presence.Presence { return env.Presence }, Name: func(_ context.Context, tenant, user uint64) string {
					if users == nil {
						return ""
					}
					return users(tenant, []uint64{user})[user].DisplayName // never the name they sign in with
				}}
			})
		},
	})
}
