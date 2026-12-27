package wiring

import (
	"context"
	"time"

	feat "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gtmbook "github.com/SgtFlame/foundation/backend/features/gtm/book"
	gtmjoin "github.com/SgtFlame/foundation/backend/features/gtm/join"
	gtmlanding "github.com/SgtFlame/foundation/backend/features/gtm/landing"
	gtmmode "github.com/SgtFlame/foundation/backend/features/gtm/mode"
	gtmprefs "github.com/SgtFlame/foundation/backend/features/gtm/prefs"
	gtmtrack "github.com/SgtFlame/foundation/backend/features/gtm/track"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/gin-gonic/gin"
)

// Go to market (forge 62a-3): the 🧭 GTM strategist chat mode; the
// preference centre at /prefs/<token> and its Preferences link node
// (forge 62b-2), at the forms' public address. The gtm library app itself
// is seeded by Forge's starter after crm. The public booking pages at
// /book/<token> and their Booking link node (forge 62g-2). Landing pages
// at /p/<tenant>/<slug> and the Render landing page node (forge 62f-1);
// tracking at /gtm.js and /gtm/c and the Tracking snippet node (forge 62f-2).
func init() {
	var registry *extensions.Registry
	Register(Feature{
		Name: "gtm",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			gtmmode.Contribute(reg)
			if env != nil {
				registry = reg // the serving registry, not a catalog's
			}
			jsFor := func() gtmprefs.JetStreamFor {
				if env == nil {
					return nil
				}
				return env.JetStreamFor
			}
			gtmbook.Contribute(reg, func(ctx context.Context, tenant uint64) string { return formsBase(ctx, env, tenant) }, jsFor)
			gtmlanding.ContributeLinks(reg, func(ctx context.Context, tenant uint64) string { return formsBase(ctx, env, tenant) }, gtmlanding.Links{
				Joins: func(ctx context.Context, tenant uint64, ids []string) map[string]string {
					return landingJoins(ctx, env, tenant, ids)
				},
				Assets: func(ctx context.Context, tenant uint64, ids []string) map[string]gtmlanding.Asset {
					return gtmlanding.ReadAssets(ctx, env.RecordDeps(), tenant, ids)
				},
				Goods: storeGoods(env),
			})
			gtmtrack.Contribute(reg, func() gtmtrack.Deps { return trackDeps(env) })
			gtmprefs.Contribute(reg, func(ctx context.Context, tenant uint64) string { return formsBase(ctx, env, tenant) }, func() gtmprefs.JetStreamFor {
				if env == nil {
					return nil
				}
				return env.JetStreamFor
			})
			return nil
		},
		Routes: func(router gin.IRouter, env *Env) {
			gtmprefs.Register(router, func() gtmprefs.Deps {
				return gtmprefs.Deps{Records: env.RecordDeps(), JetStream: env.JetStreamFor}
			})
			gtmlanding.Register(router, func() gtmlanding.Deps {
				return gtmlanding.Deps{
					Records:   env.RecordDeps(),
					JetStream: env.JetStreamFor,
					Base:      func(ctx context.Context, tenant uint64) string { return formsBase(ctx, env, tenant) },
					Script: func(ctx context.Context, tenant uint64) string {
						return gtmtrack.ScriptURL(ctx, trackDeps(env), tenant)
					},
					Joins: func(ctx context.Context, tenant uint64, ids []string) map[string]string {
						return landingJoins(ctx, env, tenant, ids)
					},
					Assets: func(ctx context.Context, tenant uint64, ids []string) map[string]gtmlanding.Asset {
						return gtmlanding.ReadAssets(ctx, env.RecordDeps(), tenant, ids)
					},
					Files: landingFiles(env),
					Goods: storeGoods(env),
				}
			})
			gtmtrack.Register(router, func() gtmtrack.Deps { return trackDeps(env) })
			gtmbook.Register(router, func() gtmbook.Deps {
				return gtmbook.Deps{
					Records:   env.RecordDeps(),
					JetStream: env.JetStreamFor,
					Tools: func(args feat.ServiceArgs) []tools.Tool {
						if registry == nil {
							return nil
						}
						return tools.Available(registry, args)
					},
					Base: func(ctx context.Context, tenant uint64) string { return formsBase(ctx, env, tenant) },
				}
			})
		},
	})
}

// trackDeps is tracking's deps (forge 62f-2): its settings are the gtm app's
// section as the tenant's service principal reads it.
// landingJoins gives the join links of the open invites landing pages'
// join sections name, on the guest host (forge 68u-1).
func landingJoins(ctx context.Context, env *Env, tenant uint64, ids []string) map[string]string {
	if env == nil {
		return nil
	}
	return gtmjoin.Links(ctx, env.RecordDeps(), tenant, guestSettings(ctx, env).Hosts, ids, time.Now())
}

func trackDeps(env *Env) gtmtrack.Deps {
	d := gtmtrack.Deps{Base: func(ctx context.Context, tenant uint64) string { return formsBase(ctx, env, tenant) }}
	if env == nil {
		return d
	}
	d.Records, d.JetStream = env.RecordDeps(), env.JetStreamFor
	if env.Config != nil {
		d.Settings = func(ctx context.Context, tenant uint64) (gtmtrack.Settings, error) {
			args := feat.ServiceArgs{Ctx: ctx, Principal: feat.ServicePrincipal(tenant)}
			return config.Read[gtmtrack.Settings](env.Config, args, gtmtrack.SectionID)
		}
	}
	return d
}

// landingFiles opens record files for landing pages' uploaded images
// (forge 62f-5), or nil before the store is made.
func landingFiles(env *Env) gtmlanding.Opener {
	f := env.RecordFiles()
	if f == nil {
		return nil
	}
	return f.Open
}
