package wiring

import (
	"context"
	"encoding/json"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gtmbook "github.com/SgtFlame/foundation/backend/features/gtm/book"
	gtmlanding "github.com/SgtFlame/foundation/backend/features/gtm/landing"
	gtmtrack "github.com/SgtFlame/foundation/backend/features/gtm/track"
	"github.com/SgtFlame/foundation/backend/features/store/etsy"
	storepublic "github.com/SgtFlame/foundation/backend/features/store/public"
	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
	"github.com/SgtFlame/foundation/backend/features/text/picture"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/gin-gonic/gin"
)

// The Store (forge 74a-2): shops at /s/<tenant>/<shop>, and the Render shop
// page and Shop address nodes. The store library app itself is seeded by
// Forge's starter after billing.
func init() {
	var registry *extensions.Registry
	Register(Feature{
		Name: "store",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			if env != nil {
				registry = reg // the serving registry, not a catalog's
			}
			storepublic.Contribute(reg, func() storepublic.Deps { return storeDeps(env, reg) })
			return nil
		},
		Routes: func(router gin.IRouter, env *Env) {
			storepublic.Register(router, func() storepublic.Deps { return storeDeps(env, registry) })
		},
	})
}

func storeDeps(env *Env, reg *extensions.Registry) storepublic.Deps {
	d := storepublic.Deps{Base: func(ctx context.Context, tenant uint64) string { return formsBase(ctx, env, tenant) }}
	if env == nil {
		return d
	}
	d.Records, d.JetStream, d.Files = env.RecordDeps(), env.JetStreamFor, landingFiles(env)
	if exe := env.Executable(); exe != "" {
		d.Resize = picture.Child(exe)
	}
	// the pictures of listings brought from Etsy (forge 74e-1)
	d.Bring = etsy.Deps{Fetcher: webDepsOf().Fetcher, Files: env.RecordFiles(), Resize: d.Resize}
	d.Script = func(ctx context.Context, tenant uint64) string {
		return gtmtrack.ScriptURL(ctx, trackDeps(env), tenant)
	}
	d.Joins = func(ctx context.Context, tenant uint64, ids []string) map[string]string {
		return landingJoins(ctx, env, tenant, ids)
	}
	d.Assets = func(ctx context.Context, tenant uint64, ids []string) map[string]gtmlanding.Asset {
		return gtmlanding.ReadAssets(ctx, env.RecordDeps(), tenant, ids)
	}
	// a service is booked on the business's booking pages (forge 74c-3)
	d.Book = func() gtmbook.Deps {
		return gtmbook.Deps{Records: env.RecordDeps(), JetStream: env.JetStreamFor, Tools: func(args foundation.ServiceArgs) []tools.Tool {
			if reg == nil {
				return nil
			}
			return tools.Available(reg, args)
		}}
	}
	// a buyer pays through Billing's Stripe connection (forge 74b-1)
	d.Call = func(args foundation.ServiceArgs, c connectors.Call) (json.RawMessage, *connectors.Error) {
		dp := env.Connectors().Dispatcher
		if dp == nil {
			return nil, connectors.Errorf(connectors.CodeUnavailable, "there is no connector bus here")
		}
		return dp.Call(args, c)
	}
	return d
}

// storeGoods gives landing pages' products and collection sections what the
// tenant's shop sells.
func storeGoods(env *Env) gtmlanding.GoodsFunc {
	return func(ctx context.Context, tenant uint64) func(landinghtml.Section) (landinghtml.Shelf, bool) {
		if env == nil {
			return nil
		}
		return storepublic.Goods(ctx, env.RecordDeps(), tenant, formsBase(ctx, env, tenant))
	}
}
