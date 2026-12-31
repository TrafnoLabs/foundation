package wiring

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	supporthelp "github.com/SgtFlame/foundation/backend/features/support/help"
	"github.com/gin-gonic/gin"
)

// Public help pages (forge 60k-1): the Support app's articles, at
// /help/<tenant>, for anybody.
func init() {
	Register(Feature{
		Name: "supporthelp",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			supporthelp.ContributeShare(reg, func() data.Deps { return env.RecordDeps() }, func(ctx context.Context, tenant uint64) string {
				return formsBase(ctx, env, tenant)
			})
			return nil
		},
		Routes: func(router gin.IRouter, env *Env) {
			supporthelp.Register(router, func() supporthelp.Deps { return helpDeps(env) })
		},
	})
}

func helpDeps(env *Env) supporthelp.Deps {
	return supporthelp.Deps{Records: env.RecordDeps(), JetStream: env.JetStreamFor}
}

// helpOffer is where the website chat and a support form ask for the help
// pages that fit what is being written (forge 60k-3).
func helpOffer(ctx context.Context, env *Env, tenant uint64) string {
	return supporthelp.OfferPath(ctx, helpDeps(env), tenant)
}
