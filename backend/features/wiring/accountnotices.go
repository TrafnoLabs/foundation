package wiring

import (
	"context"
	"strconv"
	"time"

	core "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/identity/passkey"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/notifications"
)

var accountLog = logging.In("identity").Tags("notices")

// What a person must know of how their account signs in (forge 88l-2):
// mailed to their address by the deployment's sender, and in the bell of the
// tenant they last worked in. It never keeps the request waiting.
func init() {
	Register(Feature{
		Name: "accountnotices",
		Contribute: func(_ *extensions.Registry, env *Env) error {
			if env == nil {
				return nil
			}
			// Passkeys belong to the host of the server's public address (88l-5)
			passkey.SetPublicURL(func() string { return env.Connections().PublicBase })
			factors.Install(func(ctx context.Context, u identity.User, n factors.Notice) {
				ctx = context.WithoutCancel(ctx)
				go func() {
					ctx, cancel := context.WithTimeout(ctx, time.Minute)
					defer cancel()
					tellAccount(ctx, env, u, n)
				}()
			})
			return nil
		},
	})
}

func tellAccount(ctx context.Context, env *Env, u identity.User, n factors.Notice) {
	subject, body := n.Text()
	if u.Email != "" {
		if err := sendDeploymentMail(ctx, env, guest.Message{To: u.Email, Subject: subject, Body: body}); err != nil {
			accountLog.With("userId", u.ID, "notice", n.Kind).Warn(ctx, "a notice about an account was not mailed: %v", err)
		}
	}
	if u.LastTenantID == 0 || env.Records == nil {
		return
	}
	args := core.ServiceArgs{Ctx: ctx, Principal: core.ServicePrincipal(u.LastTenantID)}
	// Notify logs its own failures
	_, _ = notifications.Notify(args, env.RecordDeps(), notifications.Notification{Recipients: []string{strconv.FormatUint(u.ID, 10)}, Title: subject, Body: body})
}
