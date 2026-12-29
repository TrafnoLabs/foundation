package wiring

import (
	"context"
	"strconv"
	"time"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/takeout"
	"github.com/SgtFlame/foundation/backend/features/takeout/parts"
)

// What people take with them from a tenant (forge 88k-11): every process
// looks for copies that are asked for, and one at a time makes each.
func init() {
	var reg *extensions.Registry
	Register(Feature{
		Name: "takeout",
		Contribute: func(r *extensions.Registry, env *Env) error {
			reg = r
			parts.Contribute(r, parts.Deps{
				Records: env.RecordDeps,
				Docs:    func() docs.Deps { return docsDeps(env) },
				Conversations: func() conversationservice.Service {
					if env.Conversations == nil {
						return nil
					}
					return env.Conversations()
				},
				Chronicle: func() chronicleservice.Service {
					if env.Chronicle == nil {
						return nil
					}
					return env.Chronicle()
				},
				Root: func() string { return env.Knowledge().Root },
			})
			return nil
		},
		Start: func(ctx context.Context, env *Env) error {
			if env == nil || env.Identity == nil || env.JetStreamFor == nil {
				return nil
			}
			m := &takeout.Maker{DB: env.Identity.DB, Registry: reg, JetStream: env.JetStreamFor, Ready: func(ctx context.Context, e identity.Export, ok bool) { tellExport(ctx, env, e, ok) }}
			identity.SetExportFile(m.Open)
			log := logging.In("identity").Tags("takeout")
			go func() {
				tick := time.NewTicker(5 * time.Second)
				defer tick.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-tick.C:
					}
					if err := m.Sweep(ctx); err != nil && ctx.Err() == nil {
						log.Warn(ctx, "copies people take with them: %v", err)
					}
				}
			}()
			return nil
		},
	})
}

// tellExport puts a copy that is ready, or that failed, in the person's bell.
func tellExport(ctx context.Context, env *Env, e identity.Export, ok bool) {
	if e.Parting { // they are in no bell of that tenant any more
		factors.Keeper{DB: env.Identity.DB}.TellParting(ctx, e, ok)
		return
	}
	n := notifications.Notification{
		Recipients: []string{strconv.FormatUint(e.UserID, 10)}, App: "account", Kind: "export", Key: "account:export-" + strconv.FormatUint(e.ID, 10) + ":done",
		Title: "Your download is ready", Body: "You have 7 days to fetch it.", Link: "workbench:account/tenants",
	}
	if !ok {
		n.Title, n.Body = "Your download could not be made", "Open your account to try again."
	}
	args := foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(e.TenantID)}
	_, _ = notifications.Notify(args, env.RecordDeps(), n) // it logs its own failures
}
