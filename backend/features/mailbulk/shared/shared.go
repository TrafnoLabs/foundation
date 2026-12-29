// Package shared is Axiom's own bulk mail (forge 62c-3,
// documentation/BulkMail.md › Axiom's bulk mail): the deployment holds one
// Amazon SES account, as a mail.ses connection of the root tenant, and
// tenants whose plan has it send marketing mail through that account
// without having one of their own.
//
// Each tenant is kept apart from the others: it sends only from a domain it
// showed to be its own, as a tenant of the account with a reputation of its
// own, up to a monthly limit, and is paused by itself when too much of its
// mail bounces or is complained about. A super administrator sets one limit
// for everyone, or one tenant's own.
//
// What a tenant may do is its infraBulkMail record in the root tenant, and a
// domain's owner the domain's infraBulkDomain; what is sent is one key per
// tenant beside them, changed by compare-and-set, since it changes with
// every batch. Nothing here runs by itself: a domain is looked at when
// somebody asks for it, and a tenant's mail is judged as its events arrive.
package shared

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/mailbulk"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/dnscheck"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/ses"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/nats-io/nats.go/jetstream"
)

var log = logging.In("mailbulk").Tags("shared")

const (
	source = "mailbulk.shared"
	// Entity is the record of what a tenant may send, and DomainEntity of
	// whose a domain is, both of the infrastructure app.
	Entity       = "infraBulkMail"
	DomainEntity = "infraBulkDomain"
	// Action is what looking after it needs, on app.
	Action = "bulkMail.manage"
	// Feature is what its use is counted under.
	Feature = "bulk-mail"
	// DefaultMonthly is everyone's limit until a super administrator says
	// another.
	DefaultMonthly = 10_000

	everyone = "everyone"
	maxAsked = 10
)

// The values of an account's access.
const (
	ByPlan = "plan"
	Always = "yes"
	Never  = "no"
)

// Who pauses a tenant but a person.
const (
	ByAxiom  = "axiom"
	ByAmazon = "amazon"
)

// Named is a tenant by name.
type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Account is an infraBulkMail record.
type Account struct {
	Seq        uint64     `json:"-"`
	Tenant     string     `json:"tenant"`
	TenantName string     `json:"tenantName"`
	Access     string     `json:"access"`
	Monthly    *int64     `json:"monthly"`
	Token      string     `json:"token"`
	Asked      []string   `json:"asked"`
	Paused     bool       `json:"paused"`
	PausedBy   string     `json:"pausedBy"`
	PausedWhy  string     `json:"pausedWhy"`
	PausedAt   *time.Time `json:"pausedAt"`
}

func (a Account) values() map[string]any {
	return map[string]any{"tenant": a.Tenant, "tenantName": a.TenantName, "access": a.Access, "monthly": a.Monthly, "token": a.Token, "asked": append([]string{}, a.Asked...),
		"paused": a.Paused, "pausedBy": a.PausedBy, "pausedWhy": a.PausedWhy, "pausedAt": a.PausedAt}
}

// Domain is an infraBulkDomain record.
type Domain struct {
	Seq    uint64    `json:"-"`
	Domain string    `json:"domain"`
	Tenant string    `json:"tenant"`
	Since  time.Time `json:"since"`
}

// Relay is the deployment's mail.ses connection with its secrets in place:
// never for a client, a log or a tool.
type Relay struct {
	Connection string
	Settings   json.RawMessage
}

// Deps are what Axiom's bulk mail needs.
type Deps struct {
	Records data.Deps
	// JetStream is the root tenant's, where what is sent is counted.
	JetStream func(ctx context.Context) (jetstream.JetStream, error)
	// Relay is the deployment's account, false where there is none, and SES
	// its options, for tests.
	Relay func(ctx context.Context) (Relay, bool, error)
	SES   ses.Options
	// Included says whether a tenant's plan has bulk mail, and PlansChanged
	// when that may have changed.
	Included     func(ctx context.Context, tenant uint64) (bool, error)
	PlansChanged func(ctx context.Context) (<-chan struct{}, error)
	// MailTenant is whose a domain is that Axiom keeps mail for, and Publish
	// writes records in the DNS of such a domain.
	MailTenant func(ctx context.Context, domain string) (uint64, bool, error)
	Publish    func(ctx context.Context, domain string, records []mailbulk.Record) error
	// DNS reads what a tenant published.
	DNS dnscheck.Resolver
	// Emit puts an event on a tenant's connection.
	Emit func(ctx context.Context, tenant uint64, connection string, e adapter.Event) error
	// Tell notifies who runs a tenant, once for a key.
	Tell func(ctx context.Context, tenant uint64, title, body, key string)
	// Count records use, so that it can be seen and billed.
	Count func(args features.ServiceArgs, op string, n int64)
	// Tenants are every tenant by name, and TenantsChanged tells when they
	// may have changed.
	Tenants        func(ctx context.Context) ([]Named, error)
	TenantsChanged func(ctx context.Context) (<-chan struct{}, error)
	// Person is how a user is named to others.
	Person func(ctx context.Context, user uint64) string
	// Process is what this process keeps.
	Process *Process
	Now     func() time.Time
}

// Process is what one process keeps between calls: its session with SES,
// and one watch of what is counted for all its queries.
type Process struct {
	Watch keywatch.Watch

	mu         sync.Mutex
	settings   string
	session    *ses.Session
	production bool
	askedAt    time.Time
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC()
	}
	return time.Now().UTC()
}

// ContributeAccess declares who looks after Axiom's bulk mail.
func ContributeAccess(reg *extensions.Registry) {
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "bulkMail", Source: source, Order: 99}, Title: "Axiom's bulk mail", Parent: "app",
		Actions: []authz.Action{
			{Name: "manage", Title: "Say who sends marketing mail through Axiom's own account, how much, and pause them", Class: authz.ClassAdmin, On: authz.OnApp},
		},
	})
}

// May says whether the caller looks after Axiom's bulk mail.
func May(args features.ServiceArgs) error {
	return authz.Check(args.Context(), args.Principal, Action, "app").Err(Action, "app")
}

func refuse(code, format string, a ...any) error {
	return log.Code(code).Errorf(format, a...)
}

func rootArgs(ctx context.Context) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(features.RootTenantID)}
}

func text(tenant uint64) string { return strconv.FormatUint(tenant, 10) }

func idOf(tenant uint64) string { return "t" + text(tenant) }

func domainID(domain string) string { return strings.ReplaceAll(domain, ".", "_") }

func exempt(tenant uint64) bool {
	return tenant == features.RootTenantID || tenant == features.GlobalTenantID
}

// Here says whether this deployment can have bulk mail of its own: it has
// the Infrastructure tenant.
func (d Deps) Here(ctx context.Context) bool {
	if d.Records.Projections == nil || d.JetStream == nil {
		return false
	}
	_, ps := data.Entity(rootArgs(ctx), d.Records.Projections, Entity)
	return ps == nil
}

func read[T any](ctx context.Context, d Deps, entity, id string) (out T, seq uint64, err error) {
	r, _, err := data.Get(rootArgs(ctx), d.Records, entity, id)
	if err != nil || r == nil {
		return out, 0, log.Wrap(err)
	}
	return decode[T](r)
}

func decode[T any](r data.Record) (out T, seq uint64, err error) {
	raw, err := json.Marshal(r)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, r.Seq(), log.Wrap(err)
}

func (d Deps) account(ctx context.Context, id string) (Account, error) {
	a, seq, err := read[Account](ctx, d, Entity, id)
	if a.Seq = seq; a.Access == "" {
		a.Access = ByPlan
	}
	return a, err
}

// Read is what a tenant may do, before anything was said about it too.
func (d Deps) Read(ctx context.Context, tenant uint64) (Account, error) {
	a, err := d.account(ctx, idOf(tenant))
	a.Tenant = text(tenant)
	return a, err
}

func (d Deps) domain(ctx context.Context, domain string) (Domain, error) {
	o, seq, err := read[Domain](ctx, d, DomainEntity, domainID(domain))
	o.Seq = seq
	return o, err
}

// write commits a record as it was read, false when somebody else changed
// it meanwhile.
func (d Deps) write(ctx context.Context, entity, id string, seq uint64, values map[string]any) (bool, error) {
	typ, with := "record.create", map[string]any{"entity": entity, "values": values}
	if seq != 0 {
		typ, with = "record.update", map[string]any{"entity": entity, "set": values, "expect": seq}
	}
	raw, _ := json.Marshal(with)
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: rootArgs(ctx), ID: "bulk-mail-" + strconv.FormatUint(features.NewTSID(), 10), Type: typ, Target: id, Args: raw, Actor: source})
	if res.Common.Code < 300 {
		_, _ = d.Records.Projections.WaitFor(ctx, features.RootTenantID, "records.record", entity+"."+id, res.Seq, 5*time.Second)
		return true, nil
	}
	_ = d.Records.Projections.Settle(ctx, features.RootTenantID, "records.record")
	if seq != 0 && res.Common.Code != http.StatusConflict && !slices.ContainsFunc(res.Problems, func(p live.Problem) bool { return p.Code == "record_changed" }) {
		return false, refuse("bulk_mail_refused", "cannot write %s: %s", id, res.Common.Message)
	}
	return false, nil
}

// change writes what set makes of an account as it is now, again while
// somebody else changes it meanwhile. set says whether it changed it.
func (d Deps) change(ctx context.Context, id, tenant, name string, set func(*Account) bool) (Account, error) {
	for range 12 {
		a, err := d.account(ctx, id)
		if err != nil {
			return a, err
		}
		if a.Tenant = tenant; name != "" {
			a.TenantName = name
		}
		if !set(&a) {
			return a, nil
		}
		ok, err := d.write(ctx, Entity, id, a.Seq, a.values())
		if err != nil {
			return a, err
		}
		if ok {
			return d.account(ctx, id)
		}
	}
	return Account{}, refuse("bulk_mail_busy", "it kept changing: try again")
}

func (d Deps) changeTenant(ctx context.Context, tenant uint64, set func(*Account) bool) (Account, error) {
	name := ""
	if d.Tenants != nil {
		l, err := d.Tenants(ctx)
		if err != nil {
			return Account{}, log.Wrap(err)
		}
		if i := slices.IndexFunc(l, func(t Named) bool { return t.ID == text(tenant) }); i >= 0 {
			name = l[i].Name
		}
	}
	return d.change(ctx, idOf(tenant), text(tenant), name, set)
}

// Everyone is the monthly limit of whoever has none of their own.
func (d Deps) Everyone(ctx context.Context) (int64, error) {
	a, err := d.account(ctx, everyone)
	if err != nil || a.Monthly == nil {
		return DefaultMonthly, err
	}
	return *a.Monthly, nil
}

func (d Deps) monthly(ctx context.Context, a Account) (int64, error) {
	if a.Monthly != nil {
		return *a.Monthly, nil
	}
	return d.Everyone(ctx)
}

// allowed says whether a tenant may use Axiom's bulk mail at all.
func (d Deps) allowed(ctx context.Context, tenant uint64, a Account) (bool, error) {
	switch {
	case exempt(tenant), a.Access == Never, trial.In(tenant):
		return false, nil
	case a.Access == Always || d.Included == nil:
		return true, nil
	}
	return d.Included(ctx, tenant)
}

// sesTenant is a tenant's name in the SES account.
func sesTenant(tenant string) string { return "axiom-" + tenant }

// open gives this process's session with the deployment's account, opened
// again when its settings change.
func (d Deps) open(ctx context.Context) (*ses.Session, error) {
	r, ok, err := Relay{}, false, error(nil)
	if d.Relay != nil {
		r, ok, err = d.Relay(ctx)
	}
	if err != nil {
		return nil, log.Wrap(err)
	}
	if !ok {
		return nil, refuse("no_bulk_mail", "Axiom's bulk mail is not set up on this server")
	}
	d.Process.mu.Lock()
	defer d.Process.mu.Unlock()
	if d.Process.session != nil && d.Process.settings == string(r.Settings) {
		return d.Process.session, nil
	}
	x, err := ses.Open(adapter.Connection{ID: r.Connection, Type: ses.TypeID, Tenant: features.RootTenantID, Settings: r.Settings}, d.SES)
	if err != nil {
		return nil, err
	}
	d.Process.session, d.Process.settings, d.Process.askedAt = x, string(r.Settings), time.Time{}
	return x, nil
}

// approved says whether Amazon lets the account write to anybody, which it
// asks at most every five minutes, or every half a minute until it does.
func (d Deps) approved(ctx context.Context) (bool, error) {
	x, err := d.open(ctx)
	if err != nil {
		return false, err
	}
	p := d.Process
	p.mu.Lock()
	yes, age := p.production, d.now().Sub(p.askedAt)
	p.mu.Unlock()
	if yes && age < 5*time.Minute || age < 30*time.Second {
		return yes, nil
	}
	if yes, err = x.Account(calling(ctx)); err != nil {
		return false, err
	}
	p.mu.Lock()
	p.production, p.askedAt = yes, d.now()
	p.mu.Unlock()
	return yes, nil
}

// calling is what SES is called with outside a connector call.
func calling(ctx context.Context) adapter.Context {
	return adapter.Context{Context: ctx, Args: rootArgs(ctx), Log: log}
}

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
