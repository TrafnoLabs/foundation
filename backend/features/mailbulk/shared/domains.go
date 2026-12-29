package shared

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/mailbulk"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// A domain is a tenant's once a TXT record at _axiom.<domain> holds the
// tenant's token, or when Axiom keeps the domain's mail for that tenant,
// which a super administrator said. Until then its records are shown, so
// that they are published together with SES's own.

func proofName(domain string) string { return "_axiom." + domain }

func proofValue(token string) string { return "axiom=" + token }

// published says whether a domain's DNS holds a token. unsure is DNS that
// did not answer, which proves nothing either way.
func (d Deps) published(ctx context.Context, domain, token string) (yes, unsure bool) {
	if token == "" || d.DNS == nil {
		return false, false
	}
	l, err := d.DNS.LookupTXT(ctx, proofName(domain))
	var de *net.DNSError
	if err != nil {
		return false, !errors.As(err, &de) || !de.IsNotFound
	}
	return slices.ContainsFunc(l, func(s string) bool { return strings.TrimSpace(s) == proofValue(token) }), false
}

func taken(domain string) error {
	return connectors.Errorf(connectors.CodeInvalid, "%s is used by another business on this server. If it is yours, ask whoever runs this Axiom", domain)
}

// Status looks at a domain a tenant wants to send from, and does what can
// be done about it: adds it to the account, and gives it to the tenant once
// it is proven to be theirs. Asked again, it goes on from where it was.
func (d Deps) Status(ctx context.Context, tenant uint64, domain string) (mailbulk.Identity, error) {
	none := mailbulk.Identity{Domain: domain, DKIM: "none", Records: []mailbulk.Record{}}
	if err := d.mayUse(ctx, tenant); err != nil {
		return none, err
	}
	x, err := d.open(ctx)
	if err != nil {
		return none, err
	}
	own, err := d.domain(ctx, domain)
	if err != nil {
		return none, err
	}
	kept := false // Axiom keeps the domain, for this tenant
	if d.MailTenant != nil {
		t, ok, err := d.MailTenant(ctx, domain)
		if err != nil {
			return none, err
		}
		if ok && t != tenant {
			return none, taken(domain)
		}
		kept = ok
	}
	mine := own.Tenant == text(tenant)
	a, err := d.changeTenant(ctx, tenant, func(a *Account) bool {
		changed := a.Token == ""
		if changed {
			a.Token = newToken()
		}
		if !mine && !slices.Contains(a.Asked, domain) {
			a.Asked, changed = append(a.Asked, domain), true
		}
		return changed
	})
	if err != nil {
		return none, err
	}
	if len(a.Asked) > maxAsked {
		if err := d.Drop(ctx, tenant, a.Asked[0]); err != nil {
			return none, err
		}
	}
	sc := calling(ctx)
	id, err := x.AddIdentity(sc, domain)
	if err != nil {
		return none, err
	}
	if kept && d.Publish != nil {
		if err := d.Publish(ctx, domain, id.Records); err != nil {
			return none, err
		}
	}
	if !kept {
		id.Records = append([]mailbulk.Record{{Type: "TXT", Name: proofName(domain), Value: proofValue(a.Token), Purpose: "verification"}}, id.Records...)
	}
	if !mine {
		if proven, _ := d.published(ctx, domain, a.Token); !kept && !proven {
			id.Verified = false
			return id, nil
		}
		if own.Tenant != "" {
			former, err := d.account(ctx, "t"+own.Tenant)
			if err != nil {
				return none, err
			}
			if still, unsure := d.published(ctx, domain, former.Token); still || unsure {
				return none, taken(domain)
			}
			if err := x.Dissociate(sc, sesTenant(own.Tenant), domain); err != nil {
				return none, err
			}
		}
		ok, err := d.write(ctx, DomainEntity, domainID(domain), own.Seq, map[string]any{"domain": domain, "tenant": text(tenant), "since": d.now()})
		if err != nil {
			return none, err
		}
		if !ok {
			return none, connectors.Errorf(connectors.CodeUnavailable, "%s is being looked at already: try again", domain)
		}
		log.With("bulkTenant", tenant, "domain", domain).Info(ctx, "tenant %d may send bulk mail from %s", tenant, domain)
	}
	if err := x.Associate(sc, sesTenant(text(tenant)), domain); err != nil {
		return none, err
	}
	if slices.Contains(a.Asked, domain) {
		_, err = d.changeTenant(ctx, tenant, func(a *Account) bool {
			n := len(a.Asked)
			a.Asked = slices.DeleteFunc(a.Asked, func(s string) bool { return s == domain })
			return len(a.Asked) != n
		})
	}
	return id, err
}

// Drop ends a tenant's use of a domain, or its wish to, and takes one
// that was never verified out of the account when nobody else wants it.
func (d Deps) Drop(ctx context.Context, tenant uint64, domain string) error {
	x, err := d.open(ctx)
	if err != nil {
		return err
	}
	own, err := d.domain(ctx, domain)
	if err != nil {
		return err
	}
	if own.Tenant == text(tenant) {
		if err := x.Dissociate(calling(ctx), sesTenant(own.Tenant), domain); err != nil {
			return err
		}
		ok, err := d.write(ctx, DomainEntity, domainID(domain), own.Seq, map[string]any{"tenant": ""})
		if err != nil {
			return err
		}
		if !ok {
			return refuse("bulk_mail_busy", "%s changed meanwhile: try again", domain)
		}
		own.Tenant = ""
	}
	if _, err := d.changeTenant(ctx, tenant, func(a *Account) bool {
		n := len(a.Asked)
		a.Asked = slices.DeleteFunc(a.Asked, func(s string) bool { return s == domain })
		return len(a.Asked) != n
	}); err != nil {
		return err
	}
	if own.Tenant != "" {
		return nil
	}
	res, err := data.Find(rootArgs(ctx), d.Records, data.Query{Entity: Entity, Limit: 1000})
	if err != nil {
		return log.Wrap(err)
	}
	for _, r := range res.Records {
		if strings.Contains(string(r["asked"]), strconv.Quote(domain)) {
			return nil
		}
	}
	// One that is verified stays: it may be the deployment's own, and nobody
	// sends from it without showing it to be theirs
	id, there, err := x.Identity(calling(ctx), domain)
	if err != nil || !there || id.Verified {
		return err
	}
	return x.RemoveIdentity(calling(ctx), domain)
}

// Of are the domains a tenant sends from.
func (d Deps) Of(ctx context.Context, tenant uint64) ([]Domain, error) {
	out := []Domain{}
	res, err := data.Find(rootArgs(ctx), d.Records, data.Query{Entity: DomainEntity, Where: map[string]json.RawMessage{"tenant": json.RawMessage(strconv.Quote(text(tenant)))}, Limit: 200})
	if err != nil {
		return out, log.Wrap(err)
	}
	for _, r := range res.Records {
		o, _, err := decode[Domain](r)
		if err != nil {
			return out, err
		}
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b Domain) int { return strings.Compare(a.Domain, b.Domain) })
	return out, nil
}

// End ends bulk mail of a tenant that was deleted: its domains, what it
// asked for, and what was kept about it (forge 88k-10). It may run again.
func (d Deps) End(ctx context.Context, tenant uint64) error {
	a, err := d.Read(ctx, tenant)
	if err != nil {
		return err
	}
	of, err := d.Of(ctx, tenant)
	if err != nil {
		return err
	}
	names := slices.Clone(a.Asked)
	for _, o := range of {
		names = append(names, o.Domain)
	}
	for _, name := range names {
		if err := d.Drop(ctx, tenant, name); err != nil {
			return err
		}
	}
	if a, err = d.Read(ctx, tenant); err != nil || a.Seq == 0 {
		return err
	}
	raw, _ := json.Marshal(map[string]any{"entity": Entity, "expect": a.Seq})
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: rootArgs(ctx), ID: "bulk-mail-" + strconv.FormatUint(features.NewTSID(), 10), Type: "record.delete", Target: idOf(tenant), Args: raw, Actor: source})
	if res.Common.Code >= 300 && res.Common.Code != http.StatusNotFound {
		return refuse("bulk_mail_refused", "cannot remove %s: %s", idOf(tenant), res.Common.Message)
	}
	return d.Records.Projections.Settle(ctx, features.RootTenantID, data.Projector)
}
