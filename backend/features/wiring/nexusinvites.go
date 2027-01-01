package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gtmjoin "github.com/SgtFlame/foundation/backend/features/gtm/join"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	tenantimpl "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/impl"
	tenantproxy "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/mailservice"
	"github.com/SgtFlame/foundation/backend/features/nexus/invites"
	nexuspublic "github.com/SgtFlame/foundation/backend/features/nexus/public"
	"github.com/gin-gonic/gin"
)

// Nexus invites (forge 68c-1): the Invite code and Mail an invite nodes the
// Nexus app's invite graphs use, over the services account's JetStream
// (codes unique in the deployment), the application database (is the
// address a member's?) and the mail senders: the tenant's invite
// connection, or the deployment's sender.
func init() {
	Register(Feature{
		Name: "nexusinvites",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			invites.Contribute(reg, func() invites.Deps { return inviteDeps(env) })
			invites.ContributeAccess(reg, func() invites.AccessDeps { return accessDeps(env) })
			return nil
		},
		// The join pages and their API on the guest host (forge 68c-2).
		Routes: func(router gin.IRouter, env *Env) {
			if env == nil || env.Identity == nil {
				return
			}
			nexuspublic.Register(router, func() nexuspublic.Deps {
				id := env.Identity
				return nexuspublic.Deps{
					Records: env.RecordDeps(),
					Guest:   guestDeps(env),
					Tenants: tenants(env),
					Settings: func(ctx context.Context, tenant uint64) nexuspublic.Settings {
						if env.Config == nil {
							return nexuspublic.Settings{}
						}
						st, _ := config.Read[nexuspublic.Settings](env.Config, foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}, "app.nexus")
						return st
					},
					TenantName: func(ctx context.Context, tenant uint64) string { return identity.TenantName(ctx, id.DB, tenant) },
					LeaveTenant: func(ctx context.Context, tenant, user uint64) (bool, error) {
						return leaveTenant(ctx, env, tenant, user)
					},
					// consent topics and joins from landing pages are the Go
					// to market app's (forge 68u-1)
					Topics: func(ctx context.Context, tenant uint64, ids []string) []nexuspublic.Topic {
						return gtmjoin.Topics(ctx, env.RecordDeps(), tenant, ids)
					},
					Joined: func(ctx context.Context, j nexuspublic.Joined) { gtmjoin.Record(ctx, env.RecordDeps().Bus, j) },
				}
			})
		},
	})
}

func inviteDeps(env *Env) invites.Deps {
	if env == nil || env.Identity == nil {
		return invites.Deps{}
	}
	id := env.Identity
	return invites.Deps{
		JetStream: id.JetStream(),
		Member: func(ctx context.Context, tenant uint64, email string) (uint64, bool) {
			return identity.MemberByEmail(ctx, id.DB, tenant, email)
		},
		TenantName: func(ctx context.Context, tenant uint64) string { return identity.TenantName(ctx, id.DB, tenant) },
		LeaveTenant: func(ctx context.Context, tenant, user uint64) (bool, error) {
			return leaveTenant(ctx, env, tenant, user)
		},
		UserName: func(ctx context.Context, user uint64) string { return identity.UserName(ctx, id.DB, user) },
		Hosts:    func(ctx context.Context) []string { return guestSettings(ctx, env).Hosts },
		Send: func(ctx context.Context, tenant uint64, connection string, m invites.Mail) error {
			if connection == "" {
				return sendForTenant(ctx, env, tenant, guest.Message{To: m.To, Subject: m.Subject, Body: m.Body})
			}
			return sendTenantMail(ctx, env, tenant, connection, m)
		},
	}
}

// sendTenantMail sends m through one of the tenant's mail.transport@1
// connections, as the tenant's service principal (the connection is the
// one the tenant's administrators set in the Nexus app's settings).
func sendTenantMail(ctx context.Context, env *Env, tenant uint64, connection string, m invites.Mail) error {
	d := env.Connectors().Dispatcher
	if d == nil {
		return errors.New("no connector dispatcher")
	}
	args := foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}
	conns := env.Connections()
	if conns.Projections == nil {
		return errors.New("the tenant's connections cannot be read")
	}
	c, ok, err := connections.Get(ctx, conns.Projections, tenant, connection)
	if err != nil {
		return errors.Join(errors.New("the tenant's invite sender cannot be read now"), err)
	}
	from, err := inviteFrom(c, ok, func(id string) (string, error) {
		_, box, found, err := mailservice.Find(args, env.MailService(), tenant, id)
		if err != nil || !found {
			return "", err
		}
		return box.Address, nil
	})
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(map[string]any{"message": map[string]any{"from": map[string]any{"address": from}, "to": []map[string]any{{"address": m.To}}, "subject": m.Subject, "format": "text", "body": m.Body}})
	args.Meta = args.Meta.WithFeature("nexus-invite-mail")
	if _, e := d.Call(args, connectors.Call{Contract: "mail.transport@1", Operation: "send", Connection: connection, Args: raw}); e != nil {
		return errors.Join(errors.New("the tenant's invite sender failed"), e)
	}
	return nil
}

// errInviteSender says what to do about a setting that names no mail
// connection of the tenant's.
var errInviteSender = errors.New("the invite sender in the Nexus app's settings is not one of the tenant's own mail connections: pick one there, or leave it empty")

// inviteFrom is the address a tenant's connection sends invites as, which
// mail.transport@1 asks for (forge 099-164): the first of its Send as
// addresses, or its mailbox's on Axiom's servers. A person's own
// connection is theirs, so it never sends for the tenant.
func inviteFrom(c connections.Connection, found bool, mailbox func(id string) (string, error)) (string, error) {
	if !found || c.Owner != connections.OwnerTenant {
		return "", errInviteSender
	}
	if list, _ := c.Settings["from"].([]any); len(list) > 0 {
		if a, _ := list[0].(string); strings.TrimSpace(a) != "" {
			return strings.TrimSpace(a), nil
		}
	}
	if id, _ := c.Settings["mailbox"].(string); id != "" {
		a, err := mailbox(id)
		if err != nil {
			return "", errors.Join(errors.New("the invite sender's mailbox cannot be looked up now"), err)
		}
		if a != "" {
			return a, nil
		}
	}
	return "", errors.New("the invite sender " + c.Name + " has no address to send from: add one to the connection's Send as addresses")
}

// tenants is the tenant service the locator gives; nil without one.
func tenants(env *Env) tenantservice.Service {
	loc := env.Services()
	if loc == nil {
		return nil
	}
	return tenantproxy.Use(loc, func() tenantservice.Service { return tenantimpl.CreateService() })
}

// leaveTenant takes a guest who joined by a space out of the tenant (forge
// 68c-2: they left their last space); a member, or a guest added another
// way, stays, and so does one something of another app is still shared with
// (forge 83d-1), who is that thing's guest from then on.
func leaveTenant(ctx context.Context, env *Env, tenant, user uint64) (bool, error) {
	if env.Identity == nil || !identity.SpaceGuest(ctx, env.Identity.DB, tenant, user) {
		return false, nil
	}
	more, err := holdsMore(tenant, user, invites.AppID)
	if err != nil {
		return false, err
	}
	if more {
		return false, identity.KeepShared(ctx, env.Identity.DB, tenant, user)
	}
	return takeOut(ctx, env, tenant, user)
}

// leaveShared takes a guest something was shared with out of the tenant
// (forge 83d-1) once nothing of any app is; others stay.
func leaveShared(ctx context.Context, env *Env, tenant, user uint64) (bool, error) {
	if env.Identity == nil || !identity.SharedGuest(ctx, env.Identity.DB, tenant, user) {
		return false, nil
	}
	if more, err := holdsMore(tenant, user, ""); err != nil || more {
		return false, err
	}
	return takeOut(ctx, env, tenant, user)
}

// holdsMore tells whether a person holds a role of an app, but for one, in
// the tenant.
func holdsMore(tenant, user uint64, but string) (bool, error) {
	pol := authz.Installed()
	if pol == nil {
		return false, nil
	}
	roles, err := pol.Roles()
	if err != nil {
		return false, err
	}
	grants, err := pol.GrantsOf(user)
	if err != nil {
		return false, err
	}
	for _, g := range grants {
		if app := roles[g.RoleID].App; app != "" && app != but && authz.TenantOf(g.Resource) == tenant {
			return true, nil
		}
	}
	return false, nil
}

func takeOut(ctx context.Context, env *Env, tenant, user uint64) (bool, error) {
	svc := tenants(env)
	if svc == nil {
		return false, errors.New("no tenant service")
	}
	resp := svc.RemoveMember(tenantservice.RemoveMemberArgs{ServiceArgs: foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}, TenantID: tenant, UserID: user})
	if resp.Common.Code >= 300 {
		return false, errors.New(resp.Common.Message)
	}
	return true, nil
}

// accessDeps are the Access tab's (forge 68f-1): counts from the
// application database and whether the deployment's sender is set.
func accessDeps(env *Env) invites.AccessDeps {
	if env == nil || env.Identity == nil {
		return invites.AccessDeps{}
	}
	id := env.Identity
	return invites.AccessDeps{
		SpaceGuests: func(ctx context.Context, tenant uint64) int { return identity.SpaceGuestCount(ctx, id.DB, tenant) },
		Members:     func(ctx context.Context, tenant uint64) int { return identity.MemberCount(ctx, id.DB, tenant) },
		GuestEmail: func(ctx context.Context, tenant, user uint64) string {
			return identity.GuestEmail(ctx, id.DB, tenant, user)
		},
		DeploymentMail: func(ctx context.Context) bool {
			return deploymentMail(ctx, env).Connection != "" && env.Connectors().Dispatcher != nil
		},
		Hosts:   func(ctx context.Context) []string { return guestSettings(ctx, env).Hosts },
		IsGuest: func(ctx context.Context, tenant, user uint64) bool { return identity.IsGuest(ctx, id.DB, tenant, user) },
	}
}
