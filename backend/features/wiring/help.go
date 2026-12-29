package wiring

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	tenantimpl "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/impl"
	tenantproxy "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/services"
)

// Help (forge 77b-4): accounts let into a tenant for a while. Every process
// asks for what is over and what is untold; both are harmless twice, since
// ending is of what is still there and the news has a key.
func init() {
	Register(Feature{
		Name: "help",
		Start: func(ctx context.Context, env *Env) error {
			if env == nil || env.Identity == nil {
				return nil
			}
			go func() {
				tick := time.NewTicker(20 * time.Second)
				defer tick.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-tick.C:
						// Access ends on time even while work is held after a
						// restore; only the news waits
						args := tenantservice.SweepHelpArgs{ServiceArgs: foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(foundation.LocalTenantID)}}
						if !env.Work.Held() {
							args.Tell = func(ctx context.Context, h identity.Help, account string, owners []uint64) error {
								return tellHelp(ctx, env.RecordDeps(), h, account, owners)
							}
							args.TellAsked = func(ctx context.Context, a identity.PersonalAsk, account string) error {
								return tellAsked(ctx, env.RecordDeps(), a, account)
							}
						}
						tenants := env.tenants()
						resp := tenants.SweepHelp(args)
						if resp.Common.Code >= 300 && resp.Common.ErrorCode != services.CodeLocal && ctx.Err() == nil {
							logging.In("identity").Tags("help").Warn(ctx, "cannot take up the help in tenants: %s", resp.Common.Message)
						}
						// A server restored from a backup closes nothing before
						// somebody has looked (forge 79a-4)
						if env.Work.Held() {
							continue
						}
						if resp := tenants.SweepPersonal(tenantservice.SweepPersonalArgs{ServiceArgs: args.ServiceArgs}); resp.Common.Code >= 300 && resp.Common.ErrorCode != services.CodeLocal && ctx.Err() == nil {
							logging.In("identity").Tags("personal").Warn(ctx, "cannot close personal tenants: %s", resp.Common.Message)
						}
					}
				}
			}()
			return nil
		},
	})
}

// tellHelp tells a tenant's Owners who was let in, what they may see and
// until when.
func tellHelp(ctx context.Context, d notifications.Deps, h identity.Help, account string, owners []uint64) error {
	if len(owners) == 0 {
		return nil
	}
	n := helpNews(h, account)
	for _, o := range owners {
		n.Recipients = append(n.Recipients, strconv.FormatUint(o, 10))
	}
	if _, f := notifications.Notify(foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(h.TenantID)}, d, n); f != nil {
		return fmt.Errorf("%s", f.Message)
	}
	return nil
}

func helpNews(h identity.Help, account string) notifications.Notification {
	until := h.Until.UTC().Format("2 January 2006, 15:04 UTC")
	sees := "It sees your members, your apps and how they run (logs and background jobs), not what you keep in them, and changes nothing."
	if h.Roles != "" {
		sees = "It sees your members, your apps and how they run (logs and background jobs), and holds these roles in your apps: " +
			strings.ReplaceAll(h.Roles, "\n", ", ") + "."
	}
	return notifications.Notification{
		Kind:  "help",
		Title: account + " is helping in your tenant",
		Body: "Axiom's administrator let " + account + " in to look for the cause of a problem. " + sees +
			" This ends by itself on " + until + "; you can end it sooner in Administration › Tenants, or in Account › Tenants if this is a personal tenant.",
		Key: fmt.Sprintf("help:%d", h.ID),
	}
}

// tellAsked tells whose personal side it is that somebody asks to help in it.
func tellAsked(ctx context.Context, d notifications.Deps, a identity.PersonalAsk, account string) error {
	n := notifications.Notification{
		Recipients: []string{strconv.FormatUint(a.UserID, 10)}, Kind: "help",
		Title: account + " asks to help in your personal tenant",
		Body:  "Nobody comes in unless you say yes. Read what they would see, and answer, in Account › Tenants.",
		Key:   fmt.Sprintf("helpAsked:%d", a.ID),
	}
	if _, f := notifications.Notify(foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(a.TenantID)}, d, n); f != nil {
		return fmt.Errorf("%s", f.Message)
	}
	return nil
}

// tenants is the tenants' service, here or in the process that has it.
func (e *Env) tenants() tenantservice.Service {
	return tenantproxy.Use(e.Services(), func() tenantservice.Service {
		return tenantimpl.CreateService(tenantimpl.WithDB(e.Identity.DB))
	})
}
