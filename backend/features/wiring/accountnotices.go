package wiring

import (
	"context"
	"errors"
	"strconv"
	"strings"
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
			factors.InstallMail(func(ctx context.Context, l factors.Letter) error { return mailLetter(ctx, env, l) })
			return nil
		},
		// Those who are let back in after a wait are told of it each day (88l-6)
		Start: func(ctx context.Context, env *Env) error {
			if env == nil || env.Identity == nil {
				return nil
			}
			keeper := factors.Keeper{DB: env.Identity.DB, Cipher: env.Identity.Signer.Cipher()}
			go func() {
				tick := time.NewTicker(time.Minute)
				defer tick.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-tick.C:
						if env.Work.Held() {
							continue
						}
						if _, err := keeper.SweepLost(ctx); err != nil && ctx.Err() == nil {
							accountLog.Warn(ctx, "cannot look for people who wait to get back in: %v", err)
						}
					}
				}
			}()
			return nil
		},
	})
}

// mailLetter mails a letter with its link, which needs the server's public
// address: never one a request named.
func mailLetter(ctx context.Context, env *Env, l factors.Letter) error {
	if l.Path == "" {
		return sendDeploymentMail(ctx, env, guest.Message{To: l.To, Subject: l.Subject, Body: l.Body})
	}
	base := strings.TrimRight(env.Connections().PublicBase, "/")
	if base == "" {
		return errors.New("the server has no public address for a link")
	}
	body := l.Body
	if l.Path != "" {
		body += "\n\n" + base + l.Path
	}
	return sendDeploymentMail(ctx, env, guest.Message{To: l.To, Subject: l.Subject, Body: body})
}

func tellAccount(ctx context.Context, env *Env, u identity.User, n factors.Notice) {
	subject, body := n.Text()
	if u.Email != "" && !n.InApp {
		if err := sendDeploymentMail(ctx, env, guest.Message{To: u.Email, Subject: subject, Body: body}); err != nil {
			accountLog.With("userId", u.ID, "notice", n.Kind).Warn(ctx, "a notice about an account was not mailed: %v", err)
		}
	}
	if !n.InApp && env.Identity != nil {
		factors.Keeper{DB: env.Identity.DB}.TellPrivately(ctx, []uint64{u.ID}, subject, body)
	}
	if u.LastTenantID == 0 || env.Records == nil {
		return
	}
	args := core.ServiceArgs{Ctx: ctx, Principal: core.ServicePrincipal(u.LastTenantID)}
	// Notify logs its own failures
	_, _ = notifications.Notify(args, env.RecordDeps(), notifications.Notification{Recipients: []string{strconv.FormatUint(u.ID, 10)}, Title: subject, Body: body})
}
