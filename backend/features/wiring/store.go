package wiring

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	gtmlanding "github.com/SgtFlame/foundation/backend/features/gtm/landing"
	gtmtrack "github.com/SgtFlame/foundation/backend/features/gtm/track"
	storepublic "github.com/SgtFlame/foundation/backend/features/store/public"
	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
	"github.com/SgtFlame/foundation/backend/features/text/picture"
	"github.com/gin-gonic/gin"
)

// The Store (forge 74a-2): shops at /s/<tenant>/<shop>, and the Render shop
// page and Shop address nodes. The store library app itself is seeded by
// Forge's starter after billing.
func init() {
	Register(Feature{
		Name: "store",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			storepublic.Contribute(reg, func() storepublic.Deps { return storeDeps(env) })
			return nil
		},
		Routes: func(router gin.IRouter, env *Env) {
			storepublic.Register(router, func() storepublic.Deps { return storeDeps(env) })
		},
	})
}

func storeDeps(env *Env) storepublic.Deps {
	d := storepublic.Deps{Base: func(ctx context.Context, tenant uint64) string { return formsBase(ctx, env, tenant) }}
	if env == nil {
		return d
	}
	d.Records, d.JetStream, d.Files = env.RecordDeps(), env.JetStreamFor, landingFiles(env)
	if exe := env.Executable(); exe != "" {
		d.Resize = picture.Child(exe)
	}
	d.Script = func(ctx context.Context, tenant uint64) string {
		return gtmtrack.ScriptURL(ctx, trackDeps(env), tenant)
	}
	d.Joins = func(ctx context.Context, tenant uint64, ids []string) map[string]string {
		return landingJoins(ctx, env, tenant, ids)
	}
	d.Assets = func(ctx context.Context, tenant uint64, ids []string) map[string]gtmlanding.Asset {
		return gtmlanding.ReadAssets(ctx, env.RecordDeps(), tenant, ids)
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
