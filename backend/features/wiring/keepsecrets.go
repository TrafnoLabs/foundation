package wiring

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	core "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config/services/configservice"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/mailservice"
	"github.com/SgtFlame/foundation/backend/features/secrets"
)

// Only somebody with a second step of their own gives Axiom a secret to
// keep (forge 88l-4). $FOUNDATION_SECOND_FACTOR_FOR_SECRETS=off asks
// nobody, for a server that is only tried things on; no page turns it off.
// $FOUNDATION_SECOND_FACTOR_NOTICE_DAYS is the notice of those who gave
// some before, 14 days.
func init() {
	Register(Feature{
		Name: "keepsecrets",
		Start: func(ctx context.Context, env *Env) error {
			identity.InstallSecretRule(nil)
			if env.Identity == nil || env.Identity.DB == nil || os.Getenv("FOUNDATION_SECOND_FACTOR_FOR_SECRETS") == "off" {
				return nil
			}
			days, err := strconv.Atoi(os.Getenv("FOUNDATION_SECOND_FACTOR_NOTICE_DAYS"))
			if err != nil || days < 0 {
				days = 14
			}
			identity.InstallSecretRule(&identity.SecretRule{DB: env.Identity.DB, NoticeDays: days, Kept: env.keptSecrets})
			go func() {
				if !env.Work.Wait(ctx) { // a restored server's people were told, or will be
					return
				}
				told, days, err := identity.NoticeSecrets(ctx)
				if err != nil && ctx.Err() == nil {
					accountLog.Error(ctx, err, "who keeps secrets without a second step cannot be read; the next start tries again")
				}
				for _, u := range told {
					by := time.Now().AddDate(0, 0, days)
					(factors.Keeper{DB: env.Identity.DB}).ToldNeeded(ctx, u, by)
				}
			}()
			return nil
		},
	})
}

// keptSecrets lists what people have given the server to keep, each named
// as its person knows it.
func (e *Env) keptSecrets(ctx context.Context) (out []identity.Kept, err error) {
	tenants, err := identity.AllTenants(ctx, e.Identity.DB)
	if err != nil {
		return nil, err
	}
	if d := e.Connections(); d.Projections != nil {
		for _, t := range tenants {
			list, err := connections.All(ctx, d.Projections, t.ID)
			if err != nil {
				return nil, err
			}
			for _, c := range list {
				if by := c.KeptBy(); by != 0 {
					out = append(out, identity.Kept{UserID: by, What: fmt.Sprintf("the connection “%s” in %s", c.Name, t.Name)})
				}
			}
		}
	}
	if s, ok := e.Config.(interface {
		Keepers(configservice.KeepersArgs) configservice.KeepersResponse
	}); ok {
		resp := s.Keepers(configservice.KeepersArgs{ServiceArgs: deploymentArgs(ctx)})
		if resp.Common.Code != 200 {
			return nil, errors.New(resp.Common.Message)
		}
		for _, k := range resp.Keepers {
			out = append(out, identity.Kept{UserID: k.UserID, What: "a key in Settings › " + k.Title})
		}
	}
	server, err := secrets.Keepers(ctx, e.Identity.DB)
	if err != nil {
		return nil, err
	}
	for name, by := range server {
		out = append(out, identity.Kept{UserID: by, What: "the server's secret " + strings.TrimPrefix(name, "server/")})
	}
	if e.Records == nil {
		return out, nil
	}
	boxes, err := mailservice.Of(core.ServiceArgs{Ctx: ctx, Principal: core.ServicePrincipal(core.RootTenantID)}, e.MailService(), 0)
	if err != nil {
		return nil, err
	}
	for _, s := range boxes {
		for _, m := range s.Mailboxes {
			if by, _ := strconv.ParseUint(m.Person, 10, 64); by != 0 && len(s.Passwords[m.ID]) > 0 {
				out = append(out, identity.Kept{UserID: by, What: "a device password of " + m.Address})
			}
		}
	}
	return out, nil
}
