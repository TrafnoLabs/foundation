// Package mailservice is mail on Axiom's own servers, per domain and
// tenant (forge 23k-3, documentation/MailService.md): an infraMailService
// record of the root tenant says which tenant may use a domain Axiom looks
// after (domains), within which limits, and holds the tenant's mailboxes.
// A super administrator turns it on through the mailService.* tools; the
// tenant's mail administrators make mailboxes through the mailbox.* tools;
// a keyed job prepares the domain at the service that sends
// (mail.hosting@1); and every message asks Sender whether it may go.
//
// One record holds everything about a domain, so its limits, whose address
// is whose and whether it is on are settled by that record's expected
// sequence, and what is turned off is off for the next message.
package mailservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/domains"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/mailfront/wire"
	"github.com/SgtFlame/foundation/backend/features/mailhosting"
	"github.com/SgtFlame/foundation/backend/features/mailstore"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/samber/oops"
)

var log = logging.In("mail").Tags("service")

const (
	source = "mailservice"
	// Entity is the services' record type, of the infrastructure app.
	Entity = "infraMailService"
	// Action is what turning mail on for a tenant needs, on app.
	Action = "mailService.assign"
	// Group is the connector group mail connections are in: whoever may
	// manage the tenant's may manage its mailboxes.
	Group = "mail"
	// By is who needs the records mail needs, for domains.SetNeeds.
	By = "mail"
)

// The states of a service.
const (
	New       = "new"
	Preparing = "preparing"
	Ready     = "ready"
	Problem   = "problem"
	Off       = "off"
)

// Mailbox is one of a tenant's mailboxes.
type Mailbox struct {
	// ID is made with the mailbox and never used again: a connection names
	// it, so an address made anew is not the old one's.
	ID      string   `json:"id"`
	Address string   `json:"address"`
	Aliases []string `json:"aliases,omitempty"`
	Name    string   `json:"name"`
	// Person is the user it is for; empty for a shared one.
	Person string    `json:"person,omitempty"`
	On     bool      `json:"on"`
	MadeAt time.Time `json:"madeAt"`
}

// Has says whether an address is the mailbox's own or an alias.
func (m Mailbox) Has(address string) bool {
	return m.Address == address || slices.Contains(m.Aliases, address)
}

// Service is an infraMailService record.
type Service struct {
	ID           string              `json:"_id"`
	Seq          uint64              `json:"-"`
	Domain       string              `json:"domain"`
	Tenant       string              `json:"tenant"`
	TenantName   string              `json:"tenantName"`
	Connection   string              `json:"connection"`
	Sending      bool                `json:"sending"`
	Receiving    bool                `json:"receiving"`
	MailboxLimit int                 `json:"mailboxLimit"`
	StorageMB    int                 `json:"storageMB"`
	HourlyLimit  int                 `json:"hourlyLimit"`
	State        string              `json:"state"`
	Note         string              `json:"note"`
	Checks       []mailhosting.Check `json:"checks"`
	Mailboxes    []Mailbox           `json:"mailboxes"`
	Registered   []string            `json:"registered"`
	Refused      map[string]string   `json:"refused"`
	CheckedAt    *time.Time          `json:"checkedAt"`
	NextAt       *time.Time          `json:"nextAt"`
	CountedOn    string              `json:"countedOn"`
	// CatchAll is the mailbox (its id) that gets mail for addresses that do
	// not exist; empty when it is refused.
	CatchAll string `json:"catchAll"`
	// Passwords are the mailboxes' device passwords, by mailbox id: only
	// their hashes, and not shown with the service.
	Passwords map[string][]Password `json:"passwords,omitempty"`
	CreatedAt time.Time             `json:"_createdAt"`
}

// Defaults and limits of the deployment, the mail.service section.
type Settings struct {
	// Hourly and PerMinute are what the sending service lets the whole
	// deployment send; Reserve of the hour is kept for sign-in codes,
	// invitations and alerts.
	Hourly    int `json:"hourly"`
	PerMinute int `json:"perMinute"`
	Reserve   int `json:"reserve"`
	// Of a service turned on without saying otherwise.
	Mailboxes    int `json:"mailboxes"`
	StorageMB    int `json:"storageMB"`
	TenantHourly int `json:"tenantHourly"`
	// Host is the mail server's name, such as mail.example.com: every
	// domain's MX record and everybody's phone names it. Address is its
	// IPv4 address. Without Host no mail is received.
	Host    string `json:"host"`
	Address string `json:"address"`
}

// DefaultSettings are a new Azure subscription's limits.
var DefaultSettings = Settings{Hourly: 100, PerMinute: 30, Reserve: 20, Mailboxes: 10, StorageMB: 1024, TenantHourly: 30}

// Deps are what the mail service needs.
type Deps struct {
	Records data.Deps
	Domains domains.Deps
	// Hosting reaches the service that sends, through the root tenant's
	// connections.
	Hosting domains.Zones
	// Settings are the deployment's (the defaults when nil).
	Settings func(ctx context.Context) Settings
	// Tenant names a tenant, empty when there is none.
	Tenant func(ctx context.Context, tenant uint64) string
	// Person is how a user is named to others.
	Person func(ctx context.Context, user uint64) string
	// Tenants are every tenant by name, and TenantsChanged tells when they
	// may have changed.
	Tenants        func(ctx context.Context) ([]Named, error)
	TenantsChanged func(ctx context.Context) (<-chan struct{}, error)
	// Member says whether a user is a member of the tenant.
	Member func(ctx context.Context, tenant, user uint64) bool
	// OwnDomain is the domain the deployment's own mail is sent from, whose
	// sending is never stopped nor its records removed.
	OwnDomain func(ctx context.Context) string
	// JetStream keeps the shares of the hour.
	JetStream func(ctx context.Context) (jetstream.JetStream, error)
	// Drilled says whether bringing a backup back was ever tried and worked:
	// mail cannot be made again, so none is received before.
	Drilled func(ctx context.Context) bool
	// Submit sends a message a person's mail program handed over, from a
	// mailbox of a tenant, as that mailbox may (nil: none is taken).
	Submit func(ctx context.Context, tenant uint64, mailbox string, e wire.Envelope, raw []byte) error
	// Store keeps the mailboxes, and IMAP is a session with one of them
	// that needs no password (Forge's imapstore).
	Store *mailstore.Store
	IMAP  func(ctx context.Context, tenant uint64, account string) (net.Conn, error)
	// Count writes a usage record: op, how much, as the tenant's.
	Count func(args features.ServiceArgs, op string, quantity int64)
	Now   func() time.Time
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC()
	}
	return time.Now().UTC()
}

func (d Deps) settings(ctx context.Context) Settings {
	if d.Settings == nil {
		return DefaultSettings
	}
	return d.Settings(ctx)
}

// ContributeAccess declares the mail service resource type.
func ContributeAccess(reg *extensions.Registry) {
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "mailService", Source: source, Order: 97}, Title: "Mail service", Parent: "app",
		Actions: []authz.Action{
			{Name: "assign", Title: "Let a tenant use Axiom's mail servers for a domain, and say how much", Class: authz.ClassAdmin, On: authz.OnApp},
		},
	})
}

// May says whether the caller may turn mail on for tenants.
func May(args features.ServiceArgs) error {
	return authz.Check(args.Context(), args.Principal, Action, "app").Err(Action, "app")
}

// MayManage says whether the caller may make mailboxes in their tenant:
// who may manage its mail connections may.
func MayManage(args features.ServiceArgs) error {
	res := connections.Parent(args.Principal.TenantID, "tenant", Group)
	return authz.Check(args.Context(), args.Principal, "connection.manage", res).Err("connection.manage", res)
}

// root is the root tenant's service principal, which the records are read
// and written as once the caller was checked.
func root(args features.ServiceArgs) features.ServiceArgs {
	return features.ServiceArgs{Ctx: args.Context(), Principal: features.ServicePrincipal(features.RootTenantID), Meta: args.Meta}
}

func refuse(code, format string, a ...any) error { return log.Code(code).Errorf(format, a...) }

// here says whether this server keeps mail services: it has the
// Infrastructure tenant.
func (d Deps) here(args features.ServiceArgs) bool {
	if d.Records.Projections == nil {
		return false
	}
	_, ps := data.Entity(root(args), d.Records.Projections, Entity)
	return ps == nil
}

func (d Deps) read(args features.ServiceArgs, id string) (Service, bool, error) {
	if !d.here(args) {
		return Service{}, false, refuse("no_mail_service", "mail services are kept in the Infrastructure tenant, which this server does not have (serve --control-plane)")
	}
	r, _, err := data.Get(root(args), d.Records, Entity, id)
	if err != nil {
		return Service{}, false, log.Wrap(err)
	}
	if r == nil {
		return Service{}, false, nil
	}
	s, err := of(r)
	return s, err == nil, err
}

func of(r data.Record) (Service, error) {
	raw, err := json.Marshal(r)
	if err != nil {
		return Service{}, log.Wrap(err)
	}
	var out Service
	if err := json.Unmarshal(raw, &out); err != nil {
		return Service{}, log.Wrap(err)
	}
	out.Seq = r.Seq()
	return out, nil
}

// Of are a tenant's services by domain; every tenant's for 0.
func Of(args features.ServiceArgs, d Deps, tenant uint64) ([]Service, error) {
	if !d.here(args) {
		return nil, nil
	}
	q := data.Query{Entity: Entity, Limit: 1000, Sort: []data.Sort{{Field: "_id"}}}
	if tenant != 0 {
		q.Where = map[string]json.RawMessage{"tenant": json.RawMessage(strconv.Quote(strconv.FormatUint(tenant, 10)))}
	}
	res, err := data.Find(root(args), d.Records, q)
	if err != nil {
		return nil, log.Wrap(err)
	}
	out := []Service{}
	for _, r := range res.Records {
		s, err := of(r)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (d Deps) command(args features.ServiceArgs, typ, id string, a map[string]any) bus.Result {
	a["entity"] = Entity
	raw, _ := json.Marshal(a)
	return d.Records.Bus.Execute(bus.Request{ServiceArgs: root(args), ID: "mail-service-" + strconv.FormatUint(features.NewTSID(), 10), Type: typ, Target: id, Args: raw, Actor: source})
}

func problemOf(res bus.Result, code string) bool {
	return res.Common.ErrorCode == code || slices.ContainsFunc(res.Problems, func(p live.Problem) bool { return p.Code == code })
}

func said(res bus.Result) string {
	if len(res.Problems) > 0 {
		return res.Problems[0].Message
	}
	return res.Common.Message
}

// change writes what set makes of a service as it is now, again while
// somebody else changes it meanwhile; one that is gone is left so.
func (d Deps) change(args features.ServiceArgs, id string, set func(Service) (map[string]any, error)) (Service, error) {
	for range 12 {
		cur, ok, err := d.read(args, id)
		if err != nil || !ok {
			return cur, err
		}
		s, err := set(cur)
		if err != nil || len(s) == 0 {
			return cur, err
		}
		res := d.command(args, "record.update", id, map[string]any{"expect": cur.Seq, "set": s})
		if res.Common.Code < 300 {
			_, _ = d.Records.Projections.WaitFor(args.Context(), features.RootTenantID, "records.record", Entity+"."+id, res.Seq, 5*time.Second)
			out, _, err := d.read(args, id)
			return out, err
		}
		if !problemOf(res, "record_changed") && res.Common.Code != http.StatusConflict {
			return cur, refuse("mail_service_refused", "cannot change the mail of %s: %s", cur.Domain, said(res))
		}
		_ = d.Records.Projections.Settle(args.Context(), features.RootTenantID, "records.record")
	}
	return Service{}, refuse("mail_service_busy", "the mail service kept changing: try again")
}

// Get reads a domain's service.
func Get(args features.ServiceArgs, d Deps, domain string) (Service, error) {
	s, ok, err := d.read(args, domains.IDOf(clean(domain)))
	if err == nil && !ok {
		err = refuse("mail_service_not_found", "mail is not turned on for %s", domain)
	}
	return s, err
}

func clean(s string) string { return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".") }

// Limits are what turning a service on or changing it may say; nil leaves
// what there is.
type Limits struct {
	Sending     *bool `json:"sending,omitempty"`
	Receiving   *bool `json:"receiving,omitempty"`
	Mailboxes   *int  `json:"mailboxes,omitempty"`
	StorageMB   *int  `json:"storageMB,omitempty"`
	HourlyLimit *int  `json:"hourlyLimit,omitempty"`
	// Force turns receiving on though no backup was ever brought back.
	Force bool `json:"force,omitempty"`
}

func (d Deps) values(ctx context.Context, l Limits) (map[string]any, error) {
	out := map[string]any{}
	if l.Receiving != nil {
		if *l.Receiving {
			if err := d.mayReceive(ctx, l.Force); err != nil {
				return nil, err
			}
		}
		out["receiving"] = *l.Receiving
	}
	if l.Sending != nil {
		out["sending"] = *l.Sending
	}
	for _, f := range []struct {
		field, what string
		v           *int
		most        int
	}{{"mailboxLimit", "mailboxes", l.Mailboxes, 90}, {"storageMB", "storage", l.StorageMB, 100 * 1024}, {"hourlyLimit", "messages an hour", l.HourlyLimit, 100000}} {
		if f.v == nil {
			continue
		}
		if *f.v < 0 || *f.v > f.most {
			return nil, refuse("bad_limit", "%s is from 0 to %d", f.what, f.most)
		}
		out[f.field] = *f.v
	}
	return out, nil
}

// Enable lets a tenant use Axiom's mail servers for a domain Axiom looks
// after. Of two tenants asked for at once, one gets it and the other is
// refused.
func Enable(args features.ServiceArgs, d Deps, domain string, tenant uint64, l Limits) (Service, error) {
	if err := May(args); err != nil {
		return Service{}, err
	}
	dom, err := domains.Get(args, d.Domains, domain)
	if err != nil {
		return Service{}, err
	}
	name := ""
	if d.Tenant != nil {
		name = d.Tenant(args.Context(), tenant)
	}
	if name == "" || tenant == features.GlobalTenantID {
		return Service{}, refuse("tenant_not_found", "there is no tenant %d", tenant)
	}
	values, err := d.values(args.Context(), l)
	if err != nil {
		return Service{}, err
	}
	if _, ok := values["sending"]; !ok {
		values["sending"] = true
	}
	id, st := dom.ID, strconv.FormatUint(tenant, 10)
	if _, ok, err := d.read(args, id); err != nil {
		return Service{}, err
	} else if !ok {
		conn, err := d.connection(args)
		if err != nil {
			return Service{}, err
		}
		def := d.settings(args.Context())
		first := map[string]any{"domain": dom.Name, "tenant": st, "tenantName": name, "connection": conn, "receiving": false, "state": New, "nextAt": d.now(),
			"mailboxLimit": def.Mailboxes, "storageMB": def.StorageMB, "hourlyLimit": def.TenantHourly, "mailboxes": []Mailbox{}, "registered": []string{}}
		for k, v := range values {
			first[k] = v
		}
		res := d.command(args, "record.create", id, map[string]any{"values": first})
		if res.Common.Code < 300 {
			_, _ = d.Records.Projections.WaitFor(args.Context(), features.RootTenantID, "records.record", Entity+"."+id, res.Seq, 5*time.Second)
			log.Info(args.Context(), "mail on Axiom's servers is on for %s and tenant %d", dom.Name, tenant)
			if err := d.ask(args, id); err != nil {
				return Service{}, err
			}
			s, _, err := d.read(args, id)
			return s, err
		}
		// Somebody else may have turned it on at the same moment
		_ = d.Records.Projections.Settle(args.Context(), features.RootTenantID, "records.record")
		if _, ok, err := d.read(args, id); err != nil || !ok {
			return Service{}, refuse("mail_service_refused", "cannot turn mail on for %s: %s", dom.Name, said(res))
		}
	}
	return d.edit(args, id, func(cur Service) (map[string]any, error) {
		if cur.Tenant != st {
			return nil, refuse("domain_taken", "%s is used by %s: remove its mail service there first", cur.Domain, or(cur.TenantName, "another tenant"))
		}
		return values, nil
	})
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

// Change changes a service's limits, or turns its sending off and on. Off
// holds for the very next message.
func Change(args features.ServiceArgs, d Deps, domain string, l Limits) (Service, error) {
	if err := May(args); err != nil {
		return Service{}, err
	}
	cur, err := Get(args, d, domain)
	if err != nil {
		return cur, err
	}
	values, err := d.values(args.Context(), l)
	if err != nil {
		return cur, err
	}
	return d.edit(args, cur.ID, func(Service) (map[string]any, error) { return values, nil })
}

// edit changes a service and asks for a check at once.
func (d Deps) edit(args features.ServiceArgs, id string, set func(Service) (map[string]any, error)) (Service, error) {
	changed := false
	out, err := d.change(args, id, func(cur Service) (map[string]any, error) {
		s, err := set(cur)
		if changed = err == nil && len(s) > 0; changed {
			s["nextAt"] = d.now()
		}
		return s, err
	})
	if err != nil || !changed {
		return out, err
	}
	if out.ID == "" {
		return out, refuse("mail_service_not_found", "the mail service was removed meanwhile")
	}
	return out, d.ask(args, id)
}

// Remove ends a tenant's use of a domain, once it has no mailboxes: the
// service sends for it no more and the records mail needed leave its zone,
// but for the domain the deployment itself sends from.
func Remove(args features.ServiceArgs, d Deps, domain string) error {
	if err := May(args); err != nil {
		return err
	}
	cur, err := Get(args, d, domain)
	if err != nil {
		return err
	}
	if n := len(cur.Mailboxes); n > 0 {
		return refuse("mailboxes_left", "%s still has %d mailboxes: they are removed first, by the tenant's mail administrator. To stop its mail now, turn sending off", cur.Domain, n)
	}
	return d.end(args, cur)
}

// End ends mail for every domain of a tenant that was deleted, with the
// mailboxes there still are (forge 88k-10). It may run again.
func End(args features.ServiceArgs, d Deps, tenant uint64) error {
	all, err := Of(args, d, tenant)
	for _, s := range all {
		if e := d.end(args, s); e != nil {
			err = errors.Join(err, e)
		}
	}
	return err
}

func (d Deps) end(args features.ServiceArgs, cur Service) error {
	if d.OwnDomain == nil || clean(d.OwnDomain(args.Context())) != cur.Domain {
		if _, err := d.hosting(args, cur, "domain.stop", nil); err != nil && codeOf(err) != "notFound" {
			return refuse("mail_service_refused", "the sending service does not stop sending for %s: %s", cur.Domain, err.Error())
		}
		if _, err := domains.SetNeeds(root(args), d.Domains, cur.Domain, By, nil); err != nil {
			return err
		}
	}
	if _, err := domains.SetNeeds(root(args), d.Domains, cur.Domain, ByReceiving, nil); err != nil {
		return err
	}
	res := d.command(args, "record.delete", cur.ID, map[string]any{"expect": cur.Seq})
	if res.Common.Code >= 300 && !problemOf(res, "record_not_found") {
		return refuse("mail_service_refused", "cannot remove the mail service of %s: %s", cur.Domain, said(res))
	}
	log.Info(args.Context(), "mail on Axiom's servers is no longer on for %s", cur.Domain)
	return nil
}

// CheckSoon asks for a check now.
func CheckSoon(args features.ServiceArgs, d Deps, domain string) (Service, error) {
	if err := May(args); err != nil {
		return Service{}, err
	}
	cur, err := Get(args, d, domain)
	if err != nil {
		return cur, err
	}
	return cur, d.ask(args, cur.ID)
}

// Reserved are the parts of an address no mailbox may have: the
// deployment's own senders, and those every domain keeps for whoever runs
// its mail.
var Reserved = []string{"donotreply", "no-reply", "noreply", "alerts", "postmaster", "abuse", "hostmaster", "mailer-daemon"}

// NewMailbox is a mailbox to make: Name is the part before the @.
type NewMailbox struct {
	Domain  string   `json:"domain"`
	Name    string   `json:"name"`
	Title   string   `json:"title"`
	Person  string   `json:"person"`
	Aliases []string `json:"aliases"`
}

// mine is the caller's tenant's service of a domain.
func (d Deps) mine(args features.ServiceArgs, domain string) (Service, error) {
	s, ok, err := d.read(args, domains.IDOf(clean(domain)))
	if err != nil {
		return s, err
	}
	if !ok || s.Tenant != strconv.FormatUint(args.Principal.TenantID, 10) {
		return Service{}, refuse("mail_service_not_found", "%s does not use Axiom's mail servers in this tenant", domain)
	}
	return s, nil
}

// addresses checks parts before the @ and makes them addresses.
func addresses(domain string, names []string) ([]string, error) {
	out := []string{}
	for _, n := range names {
		n = strings.TrimSuffix(clean(n), "@"+domain)
		if n == "" {
			continue
		}
		if !mailhosting.Local.MatchString(n) || strings.Contains(n, "..") {
			return nil, refuse("bad_address", "%q cannot stand before the @: letters, digits, dots, - and _", n)
		}
		if slices.Contains(Reserved, n) {
			return nil, refuse("address_reserved", "%s@%s is kept for whoever runs the mail server", n, domain)
		}
		if a := n + "@" + domain; !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out, nil
}

// free refuses an address another mailbox has.
func free(s Service, but string, list []string) error {
	for _, a := range list {
		for _, m := range s.Mailboxes {
			if m.ID != but && m.Has(a) {
				return refuse("address_taken", "%s is taken by %s", a, or(m.Name, m.Address))
			}
		}
	}
	return nil
}

const mostAliases = 10

// Create makes a mailbox in the caller's tenant, as one of its mail
// administrators. With no person it is a shared one.
func Create(args features.ServiceArgs, d Deps, n NewMailbox) (Service, Mailbox, error) {
	fail := func(err error) (Service, Mailbox, error) { return Service{}, Mailbox{}, err }
	if err := MayManage(args); err != nil {
		return fail(err)
	}
	s, err := d.mine(args, n.Domain)
	if err != nil {
		return fail(err)
	}
	own, err := addresses(s.Domain, []string{n.Name})
	if err != nil {
		return fail(err)
	}
	if len(own) == 0 {
		return fail(refuse("bad_address", "say what stands before the @"))
	}
	also, err := addresses(s.Domain, n.Aliases)
	if err != nil {
		return fail(err)
	}
	also = slices.DeleteFunc(also, func(a string) bool { return a == own[0] })
	if len(also) > mostAliases {
		return fail(refuse("too_many_aliases", "a mailbox has at most %d other addresses", mostAliases))
	}
	if n.Person != "" {
		u, err := strconv.ParseUint(n.Person, 10, 64)
		if err != nil || d.Member != nil && !d.Member(args.Context(), args.Principal.TenantID, u) {
			return fail(refuse("not_a_member", "a mailbox is for a member of this tenant, or shared"))
		}
	}
	m := Mailbox{ID: strconv.FormatUint(features.NewTSID(), 10), Address: own[0], Aliases: also, Name: or(strings.TrimSpace(n.Title), n.Name), Person: n.Person, On: true, MadeAt: d.now()}
	s, err = d.edit(args, s.ID, func(cur Service) (map[string]any, error) {
		if err := free(cur, "", append([]string{m.Address}, m.Aliases...)); err != nil {
			return nil, err
		}
		if len(cur.Mailboxes) >= cur.MailboxLimit {
			return nil, refuse("mailbox_limit", "%s may have %d mailboxes, and has them: ask whoever runs this Axiom for more", cur.Domain, cur.MailboxLimit)
		}
		return map[string]any{"mailboxes": append(slices.Clone(cur.Mailboxes), m)}, nil
	})
	return s, m, err
}

// Edit says what of a mailbox to change; nil leaves what there is.
type Edit struct {
	Title   *string   `json:"title,omitempty"`
	Aliases *[]string `json:"aliases,omitempty"`
	On      *bool     `json:"on,omitempty"`
}

func at(s Service, address string) (int, error) {
	address = clean(address)
	i := slices.IndexFunc(s.Mailboxes, func(m Mailbox) bool { return m.Address == address })
	if i < 0 {
		return i, refuse("mailbox_not_found", "there is no mailbox %s", address)
	}
	return i, nil
}

func domainOf(address string) string {
	_, dom, _ := strings.Cut(clean(address), "@")
	return dom
}

// ChangeMailbox changes a mailbox's name, its other addresses, or turns it
// off and on. Whose it is never changes: who gets an address next gets a
// new mailbox.
func ChangeMailbox(args features.ServiceArgs, d Deps, address string, e Edit) (Service, error) {
	if err := MayManage(args); err != nil {
		return Service{}, err
	}
	s, err := d.mine(args, domainOf(address))
	if err != nil {
		return s, err
	}
	return d.edit(args, s.ID, func(cur Service) (map[string]any, error) {
		i, err := at(cur, address)
		if err != nil {
			return nil, err
		}
		list := slices.Clone(cur.Mailboxes)
		if e.Title != nil && strings.TrimSpace(*e.Title) != "" {
			list[i].Name = strings.TrimSpace(*e.Title)
		}
		if e.On != nil {
			list[i].On = *e.On
		}
		if e.Aliases != nil {
			also, err := addresses(cur.Domain, *e.Aliases)
			if err != nil {
				return nil, err
			}
			also = slices.DeleteFunc(also, func(a string) bool { return a == list[i].Address })
			if len(also) > mostAliases {
				return nil, refuse("too_many_aliases", "a mailbox has at most %d other addresses", mostAliases)
			}
			if err := free(cur, list[i].ID, also); err != nil {
				return nil, err
			}
			list[i].Aliases = also
		}
		return map[string]any{"mailboxes": list}, nil
	})
}

// RemoveMailbox removes a mailbox: its addresses send no more and are free
// for others, its passwords open nothing, and its mail is removed after
// keepRemoved.
func RemoveMailbox(args features.ServiceArgs, d Deps, address string) (Service, error) {
	if err := MayManage(args); err != nil {
		return Service{}, err
	}
	s, err := d.mine(args, domainOf(address))
	if err != nil {
		return s, err
	}
	return d.edit(args, s.ID, func(cur Service) (map[string]any, error) {
		i, err := at(cur, address)
		if err != nil {
			return nil, err
		}
		m := cur.Mailboxes[i]
		if err := d.noteRemoved(args.Context(), cur, m); err != nil {
			return nil, err
		}
		set := map[string]any{"mailboxes": slices.Delete(slices.Clone(cur.Mailboxes), i, i+1)}
		if len(cur.Passwords[m.ID]) > 0 {
			left := maps.Clone(cur.Passwords)
			delete(left, m.ID)
			set["passwords"] = left
		}
		if cur.CatchAll == m.ID {
			set["catchAll"] = ""
		}
		return set, nil
	})
}

// Find is a tenant's mailbox by its id, with the service it is in.
func Find(args features.ServiceArgs, d Deps, tenant uint64, id string) (Service, Mailbox, bool, error) {
	all, err := Of(args, d, tenant)
	if err != nil {
		return Service{}, Mailbox{}, false, err
	}
	for _, s := range all {
		for _, m := range s.Mailboxes {
			if m.ID == id {
				return s, m, true, nil
			}
		}
	}
	return Service{}, Mailbox{}, false, nil
}

// Sender says whether a tenant's mailbox may send now, as one of its
// addresses. It reads the record itself each time, so a service or a
// mailbox turned off sends nothing more.
func Sender(args features.ServiceArgs, d Deps, tenant uint64, id, from string) (Service, Mailbox, error) {
	s, m, ok, err := Find(args, d, tenant, id)
	switch {
	case err != nil:
		return s, m, err
	case !ok:
		return s, m, refuse("mailbox_not_found", "this mailbox is no longer there: ask your mail administrator")
	case tenancy.Closed(tenant):
		return s, m, refuse("sending_off", "sending from %s has stopped: its tenant is closed", s.Domain)
	case trial.In(tenant):
		return s, m, trial.Mail(tenant)
	case !m.On:
		return s, m, refuse("mailbox_off", "%s is turned off: ask your mail administrator", m.Address)
	case !s.Sending:
		return s, m, refuse("sending_off", "sending from %s is turned off: ask whoever runs this Axiom", s.Domain)
	case !m.Has(clean(from)):
		return s, m, refuse("not_its_address", "%s is not an address of the mailbox %s", from, m.Address)
	case !slices.Contains(s.Registered, strings.TrimSuffix(clean(from), "@"+s.Domain)):
		return s, m, fmt.Errorf("%s %w: %s", m.Address, ErrNotReady, strings.TrimSuffix(or(or(s.Refused[strings.TrimSuffix(clean(from), "@"+s.Domain)], s.Note), "its domain is still being prepared, which takes some minutes"), "."))
	}
	return s, m, nil
}

// Refused says whether err is Sender's or Take's no, which asking again
// does not change, rather than a lookup that failed.
func Refused(err error) bool {
	o, ok := oops.AsOops(err)
	return ok && slices.Contains([]string{"mailbox_not_found", "mailbox_off", "sending_off", "not_its_address", "too_many_recipients", "trial_mail"}, fmt.Sprint(o.Code()))
}

// Hosted are the domains mail on Axiom's servers is on for in the caller's
// tenant.
func Hosted(args features.ServiceArgs, d Deps) []string {
	out := []string{}
	if args.Principal.TenantID == 0 || !d.here(args) {
		return out
	}
	all, _ := Of(args, d, args.Principal.TenantID)
	for _, s := range all {
		out = append(out, s.Domain)
	}
	return out
}

// ErrNotReady is a mailbox that will send once its domain is prepared.
var ErrNotReady = refuse("not_ready", "cannot send yet")

// Shown is a mailbox as its tenant sees it.
type Shown struct {
	Mailbox
	Domain string `json:"domain"`
	// State is ready, waiting, off or problem; Note says why.
	State string `json:"state"`
	Note  string `json:"note,omitempty"`
	// PersonName is how the person it is for is named.
	PersonName string `json:"personName,omitempty"`
	// Passwords are its device passwords, never what they are.
	Passwords []Password `json:"passwords,omitempty"`
}

func stateOf(s Service, m Mailbox) Shown {
	out := Shown{Mailbox: m, Domain: s.Domain, State: Ready}
	if out.Aliases == nil {
		out.Aliases = []string{}
	}
	missing, why := []string{}, ""
	for _, a := range append([]string{m.Address}, m.Aliases...) {
		l := strings.TrimSuffix(a, "@"+s.Domain)
		if !slices.Contains(s.Registered, l) {
			missing = append(missing, a)
			why = or(why, s.Refused[l])
		}
	}
	switch {
	case !m.On:
		out.State, out.Note = Off, "Turned off."
	case !s.Sending && s.Receiving:
		out.Note = "It receives; sending from " + s.Domain + " is turned off."
	case !s.Sending:
		out.State, out.Note = Off, "Sending from "+s.Domain+" is turned off."
	case len(missing) > 0 && why != "":
		out.State, out.Note = Problem, strings.Join(missing, ", ")+" cannot send yet: "+why
	case len(missing) > 0 && s.State == Problem:
		out.State, out.Note = Problem, s.Note
	case len(missing) > 0:
		out.State, out.Note = "waiting", or(s.Note, "Being prepared; a few minutes.")
	}
	return out
}
