package wiring

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/selling"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/domains"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/mailbulk"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/ses"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/shared"
	"github.com/SgtFlame/foundation/backend/features/mailservice"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
)

// bulkMailBundle is what a tenant's plan has to have for Axiom's bulk mail
// (Tony, 2026-12-27: Freelance Marketing includes it).
const bulkMailBundle = "freelance"

var (
	bulkMail    = &shared.Process{} // one per process
	bulkMailEnv *Env                // the adapter's, set when the feature contributes
)

// Axiom's own bulk mail (forge 62c-3): the mail.shared connection type over
// the deployment's Amazon SES account, with each tenant's domains, monthly
// limit and pause.
func init() {
	Register(Feature{
		Name: "bulkmail",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			if env != nil {
				bulkMailEnv = env
			}
			connectors.ContributeBuiltins(reg, "mailbulk", nil, []connectors.Type{shared.Type()})
			shared.Contribute(reg, env.BulkMail)
			return nil
		},
		Adapter: func(o *adapter.Options) {
			o.Types = append(o.Types, shared.Type())
			o.Impls = append(o.Impls, shared.Impl(func() shared.Deps { return bulkMailEnv.BulkMail() }))
		},
		Routes: func(router gin.IRouter, env *Env) { shared.Register(router, env.BulkMail) },
	})
}

// BulkMail is what Axiom's bulk mail needs.
func (e *Env) BulkMail() shared.Deps {
	d := shared.Deps{Records: e.RecordDeps(), Process: bulkMail, DNS: net.DefaultResolver}
	if e == nil || e.JetStreamFor == nil {
		return d
	}
	d.JetStream = func(ctx context.Context) (jetstream.JetStream, error) {
		return e.JetStreamFor(ctx, foundation.RootTenantID)
	}
	d.Relay = e.bulkMailRelay
	d.Included = func(ctx context.Context, tenant uint64) (bool, error) {
		return AppIncluded(ctx, tenant, bulkMailBundle)
	}
	d.PlansChanged = e.appsChanged
	d.MailTenant = func(ctx context.Context, domain string) (uint64, bool, error) {
		l, err := mailservice.Of(deploymentArgs(ctx), e.MailService(), 0)
		for _, s := range l {
			if s.Domain == domain && (s.Sending || s.Receiving) {
				t, err := strconv.ParseUint(s.Tenant, 10, 64)
				return t, err == nil, err
			}
		}
		return 0, false, err
	}
	d.Publish = func(ctx context.Context, domain string, records []mailbulk.Record) error {
		needs := make([]domains.Need, 0, len(records))
		for _, r := range records {
			needs = append(needs, domains.Need{Name: strings.TrimSuffix(r.Name, "."+domain), Type: r.Type, Values: []string{r.Value}})
		}
		_, err := domains.SetNeeds(deploymentArgs(ctx), e.Domains(), domain, shared.Feature, needs)
		return err
	}
	d.Emit = func(ctx context.Context, tenant uint64, connection string, ev adapter.Event) error {
		js, err := e.JetStreamFor(ctx, tenant)
		if err != nil {
			return err
		}
		return connectors.PublishEvent(ctx, js, tenant, connection, ev.Contract, ev.Name, ev.ID, ev.Payload, ev.At)
	}
	d.Tell = func(ctx context.Context, tenant uint64, title, body, key string) {
		owners, err := selling.Owners(authz.Installed())(ctx, tenant)
		if err != nil || len(owners) == 0 {
			if err != nil {
				logging.In("mailbulk").Error(ctx, err, "cannot say who runs tenant %d", tenant)
			}
			return
		}
		n := notifications.Notification{App: "mail", Kind: "bulkMail", Title: title, Body: body, Key: key}
		for _, o := range owners {
			n.Recipients = append(n.Recipients, strconv.FormatUint(o, 10))
		}
		// It logs what failed itself
		_, _ = notifications.Notify(foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}, e.RecordDeps(), n)
	}
	d.Count = func(args foundation.ServiceArgs, op string, n int64) {
		e.Recorder().Amount(args.CallContext(), shared.Feature, "axiom", op, n)
	}
	if e.Identity == nil {
		return d
	}
	gdb := e.Identity.DB
	d.Person = func(ctx context.Context, u uint64) string { return identity.UserName(ctx, gdb, u) }
	d.Tenants = func(ctx context.Context) ([]shared.Named, error) {
		l, err := identity.StaffTenants(ctx, gdb)
		out := make([]shared.Named, 0, len(l))
		for _, t := range l {
			out = append(out, shared.Named{ID: strconv.FormatUint(t.ID, 10), Name: t.Name})
		}
		return out, err
	}
	if nc := e.servicesConn(); nc != nil {
		d.TenantsChanged = GrantChanges(nc)
	}
	return d
}

// bulkMailRelay is the deployment's Amazon SES connection: the root
// tenant's usable one, the first by name of several.
func (e *Env) bulkMailRelay(ctx context.Context) (shared.Relay, bool, error) {
	d := e.Connections()
	if d.Projections == nil {
		return shared.Relay{}, false, nil
	}
	l, err := connections.All(ctx, d.Projections, foundation.RootTenantID)
	if err != nil {
		return shared.Relay{}, false, err
	}
	for _, c := range l {
		if c.Type == ses.TypeID && c.Owner == connections.OwnerTenant && connections.Usable(c) == "" {
			settings, err := connections.Settings(ctx, d, foundation.RootTenantID, c)
			return shared.Relay{Connection: c.ID, Settings: settings}, err == nil, err
		}
	}
	return shared.Relay{}, false, nil
}

// bulkMailLeft is what is left of a tenant's month on a connection to
// Axiom's bulk mail, so that a campaign waits for the next by itself. One
// that is paused is not held back here: its next batch is refused, which
// says why.
func (e *Env) bulkMailLeft(ctx context.Context, tenant uint64, connection string) (int, time.Time, bool, error) {
	var none time.Time
	if e == nil {
		return 0, none, false, nil
	}
	cd := e.Connections()
	if cd.Projections == nil {
		return 0, none, false, nil
	}
	c, ok, err := connections.Get(ctx, cd.Projections, tenant, connection)
	if err != nil || !ok || c.Type != shared.TypeID {
		return 0, none, false, err
	}
	d := e.BulkMail()
	a, err := d.Read(ctx, tenant)
	if err != nil || a.Paused {
		return 0, none, false, err
	}
	left, more, err := d.Left(ctx, tenant)
	return left, more, true, err
}
