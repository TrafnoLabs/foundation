package wiring

import (
	"context"
	"strconv"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/amounts"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/nats-io/nats.go/jetstream"
)

var counts = &keywatch.Watch{} // one per process

// Prepaid AI credits (forge 250b-1): each call on the deployment's own AI
// keys is asked of the meter first.
func init() {
	Register(Feature{
		Name: "aicredits",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			credits.Contribute(reg, env.AICredits)
			return nil
		},
		Start: func(ctx context.Context, env *Env) error {
			told := &credits.Told{}
			amounts.SetInCredits(func(ctx context.Context, p foundation.Principal) bool { return told.InCredits(ctx, env.AICredits(), p) })
			if r := env.Recorder(); r != nil {
				r.SetMeter(credits.Meter{Deps: env.AICredits})
			}
			return nil
		},
	})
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
