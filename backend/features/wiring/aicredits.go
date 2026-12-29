package wiring

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/amounts"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/ai/credits/buying"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/apps/selling"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
)

var counts = &keywatch.Watch{} // one per process

// Prepaid AI credits (forge 250b-1): each call on the deployment's own AI
// keys is asked of the meter first.
func init() {
	Register(Feature{
		Name: "aicredits",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			removal.People.Register(reg, removal.PersonPart{Descriptor: extensions.Descriptor{ID: "aicredits", Order: 245, Source: "ai"}, Title: "What they used of their month's AI",
				Remove: func(ctx context.Context, p removal.Person) error {
					if env.JetStreamFor == nil {
						return nil
					}
					js, err := env.JetStreamFor(ctx, foundation.RootTenantID)
					if err != nil {
						return err
					}
					return credits.Forget(ctx, js, p.ID)
				}})
			credits.Contribute(reg, env.AICredits)
			buying.Contribute(reg, env.creditSales)
			return nil
		},
		Start: func(ctx context.Context, env *Env) error {
			told := &credits.Told{}
			amounts.SetInCredits(func(ctx context.Context, p foundation.Principal) bool { return told.InCredits(ctx, env.AICredits(), p) })
			if r := env.Recorder(); r != nil {
				r.SetMeter(credits.Meter{Deps: env.AICredits})
			}
			if env.Identity != nil && env.Identity.DB != nil {
				buying.Start(ctx, env.creditSales)
			}
			return nil
		},
		// Where credits are paid by card (forge 250b-4)
		Routes: func(router gin.IRouter, env *Env) { buying.Register(router, env.creditSales) },
	})
}

// creditSales is what selling AI credits by card needs (forge 250b-4).
func (e *Env) creditSales() buying.Deps {
	d := buying.Deps{Credits: e.AICredits(), Records: e.RecordDeps(),
		Sells: func(context.Context) bool { return false }, Seller: func(context.Context) (uint64, error) { return 0, nil }}
	if e == nil || e.Config == nil || e.Identity == nil {
		return d
	}
	d.Base = strings.TrimRight(e.Connections().PublicBase, "/")
	d.Sells = func(ctx context.Context) bool {
		s, err := config.Read[buying.Settings](e.Config, foundation.BackgroundArgs(ctx), buying.SectionID)
		return err == nil && s.Sell
	}
	d.Seller = func(ctx context.Context) (uint64, error) {
		resp := AppCatalog().Holds(appcatalogservice.HoldsArgs{ServiceArgs: foundation.BackgroundArgs(ctx)})
		if resp.Common.Code >= 300 {
			return 0, logging.In("ai").Errorf("%s", resp.Common.Message)
		}
		return resp.Seller, nil
	}
	d.Run = func(ctx context.Context, seller uint64, graph string, inputs map[string]any) (map[string]any, error) {
		return selling.Run(ctx, e.RecordDeps(), e.Engine, seller, graph, inputs)
	}
	d.Call = func(args foundation.ServiceArgs, c connectors.Call) (json.RawMessage, *connectors.Error) {
		dp := e.Connectors().Dispatcher
		if dp == nil {
			return nil, connectors.Errorf(connectors.CodeUnavailable, "there is no connector bus here")
		}
		return dp.Call(args, c)
	}
	d.Changed = func(ctx context.Context) (<-chan struct{}, error) {
		out, err := e.appsChanged(ctx)
		if err != nil || e.ConfigChanges == nil {
			return out, err
		}
		both := make(chan struct{}, 1)
		tell := func() {
			select {
			case both <- struct{}{}:
			default:
			}
		}
		stop := e.ConfigChanges.Subscribe(func(c config.Changed) {
			if c.Section == buying.SectionID {
				tell()
			}
		})
		go func() {
			defer stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-out:
					tell()
				}
			}
		}()
		return both, nil
	}
	d.Owners = func(ctx context.Context, tenant uint64) ([]uint64, error) {
		return selling.Owners(authz.Installed())(ctx, tenant)
	}
	d.Working = func() bool { return !e.Work.Held() }
	return d
}

// AICredits is what prepaid AI credits need.
func (e *Env) AICredits() credits.Deps {
	d := credits.Deps{Records: e.RecordDeps(), Counts: counts}
	if e == nil || e.Config == nil || e.JetStreamFor == nil {
		return d
	}
	d.JetStream = func(ctx context.Context) (jetstream.JetStream, error) {
		return e.JetStreamFor(ctx, foundation.RootTenantID)
	}
	d.Providers = func(ctx context.Context, p foundation.Principal) (aisettings.Providers, error) {
		// Settings of no tenant are the deployment's own
		return config.Read[aisettings.Providers](e.Config, foundation.ServiceArgs{Ctx: ctx, Principal: p}, aisettings.ProvidersID)
	}
	d.Models = func(ctx context.Context) (aisettings.Models, error) {
		return config.Read[aisettings.Models](e.Config, foundation.BackgroundArgs(ctx), aisettings.ModelsID)
	}
	if e.Identity != nil {
		gdb := e.Identity.DB
		d.Monthly = e.monthlyCredits
		d.Person = func(ctx context.Context, u uint64) string { return identity.UserName(ctx, gdb, u) }
		d.Tenants = func(ctx context.Context) ([]credits.Named, error) {
			l, err := identity.StaffTenants(ctx, gdb)
			out := make([]credits.Named, 0, len(l))
			for _, t := range l {
				out = append(out, credits.Named{ID: strconv.FormatUint(t.ID, 10), Name: t.Name})
			}
			return out, err
		}
	}
	d.Sold = func(ctx context.Context) bool { return e.creditSales().Open(ctx) }
	if nc := e.servicesConn(); nc != nil {
		d.TenantsChanged = GrantChanges(nc)
	}
	if e.ConfigChanges != nil {
		d.Given = func(tenant uint64) {
			// What could not be embedded is, as when the tenant sets a key
			e.ConfigChanges.Publish(config.Changed{Section: aisettings.ProvidersID, Scope: "tenant:" + strconv.FormatUint(tenant, 10)})
		}
	}
	return d
}
