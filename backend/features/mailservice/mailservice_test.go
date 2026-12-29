package mailservice_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/domains"
	"github.com/SgtFlame/foundation/backend/features/domains/domainstest"
	"github.com/SgtFlame/foundation/backend/features/mailhosting"
	"github.com/SgtFlame/foundation/backend/features/mailhosting/hosttest"
	"github.com/SgtFlame/foundation/backend/features/mailservice"
	"github.com/nats-io/nats.go/jetstream"
)

const domain, id = "example.test", "example_test"

type hosting struct{ s adapter.Session }

func (hosting) List(features.ServiceArgs) ([]connections.View, error) {
	return []connections.View{{ID: "host"}}, nil
}

func (h hosting) Call(_ features.ServiceArgs, _, op string, in json.RawMessage) (json.RawMessage, error) {
	return h.s.Call(adapter.Context{Context: context.Background(), Contract: mailhosting.ContractRef}, op, in)
}

type fixture struct {
	*domainstest.Fixture
	d       mailservice.Deps
	host    adapter.Session
	counted []string
}

func newFixture(t *testing.T) *fixture {
	base := domainstest.New(t)
	host, err := hosttest.New().Impl().Open(adapter.Context{Context: context.Background()}, adapter.Connection{ID: "host", Type: hosttest.TypeID})
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{Fixture: base, host: host}
	f.d = mailservice.Deps{Records: base.Domains.Records, Domains: base.Domains, Hosting: hosting{host}, Now: func() time.Time { return f.At },
		Tenant:    func(_ context.Context, t uint64) string { return map[uint64]string{1: "Default", 5: "Northwind"}[t] },
		Member:    func(_ context.Context, t, u uint64) bool { return t == 5 && u == 50 },
		OwnDomain: func(context.Context) string { return "own.test" },
		JetStream: func(context.Context) (jetstream.JetStream, error) { return base.Server.JS(), nil },
		Count: func(a features.ServiceArgs, op string, n int64) {
			f.counted = append(f.counted, op)
			if a.Principal.TenantID != 5 || n != 1 {
				t.Errorf("counted %d %s for %d", n, op, a.Principal.TenantID)
			}
		}}
	if _, err := domains.Add(domainstest.Super(), f.Domains, domain, ""); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) refuse(check string, pass bool) {
	raw, _ := json.Marshal(map[string]any{"check": check, "pass": pass})
	if _, err := f.host.Call(adapter.Context{Context: context.Background(), Contract: hosttest.ControlRef}, "refuse", raw); err != nil {
		f.Fatal(err)
	}
}

func (f *fixture) held() (senders []string, sends bool) {
	raw, err := f.host.Call(adapter.Context{Context: context.Background(), Contract: hosttest.ControlRef}, "show", json.RawMessage(`{"domain":"`+domain+`"}`))
	var r struct {
		Senders []string
		Sends   bool
	}
	if err != nil || json.Unmarshal(raw, &r) != nil {
		f.Fatal(string(raw), err)
	}
	return r.Senders, r.Sends
}

// pass is one check of the domain, then one of its mail.
func (f *fixture) pass() mailservice.Service {
	f.Helper()
	if _, err := domains.Check(domainstest.Root(), f.Domains, id); err != nil {
		f.Fatal(err)
	}
	s, err := mailservice.Check(domainstest.Root(), f.d, id)
	if err != nil {
		f.Fatal(err)
	}
	return s
}

// admin is a mail administrator of a tenant.
func admin(tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 9, TenantID: tenant}}
}

func (f *fixture) ready() {
	f.Helper()
	f.Control("delegate", map[string]any{"zone": domain})
	if _, err := mailservice.Enable(domainstest.Super(), f.d, domain, 5, mailservice.Limits{}); err != nil {
		f.Fatal(err)
	}
	for range 5 {
		if f.pass().State == mailservice.Ready {
			return
		}
	}
	f.Fatal("it never became ready")
}

func refused(t *testing.T, err error, words string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), words) {
		t.Fatalf("got %v, not a refusal with %q", err, words)
	}
}

// From turned on to sending: its records are written, the domain is
// waited for, its checks end, and only then a mailbox may send.
func TestPreparing(t *testing.T) {
	f := newFixture(t)
	_, err := mailservice.Enable(domainstest.Super(), f.d, "other.test", 5, mailservice.Limits{})
	refused(t, err, "does not look after other.test")
	_, err = mailservice.Enable(domainstest.Super(), f.d, domain, 6, mailservice.Limits{})
	refused(t, err, "no tenant 6")
	s, err := mailservice.Enable(domainstest.Super(), f.d, domain, 5, mailservice.Limits{})
	if err != nil || s.State != mailservice.New || s.MailboxLimit != 10 || s.HourlyLimit != 30 || s.TenantName != "Northwind" {
		t.Fatal(s, err)
	}
	_, m, err := mailservice.Create(admin(5), f.d, mailservice.NewMailbox{Domain: domain, Name: "Maya", Title: "Maya", Person: "50", Aliases: []string{"m.chen"}})
	if err != nil || m.Address != "maya@example.test" {
		t.Fatal(m, err)
	}
	f.pass()
	if s = f.pass(); s.State != mailservice.Preparing || !strings.Contains(s.Note, "name servers") {
		t.Fatal(s.State, s.Note)
	}
	z := f.Zone(domain)
	if len(z["@ TXT"]) != 2 || len(z["s1._domainkey CNAME"]) != 1 || !slices.Equal(z["_dmarc TXT"], []string{"v=DMARC1; p=none"}) {
		t.Fatal(z)
	}
	if _, _, err = mailservice.Sender(admin(5), f.d, 5, m.ID, m.Address); !errors.Is(err, mailservice.ErrNotReady) {
		t.Fatal(err)
	}
	// A check that fails is told and asked again
	f.refuse("spf", false)
	f.Control("delegate", map[string]any{"zone": domain})
	f.pass()
	f.pass()
	if s = f.pass(); s.State != mailservice.Preparing || !strings.Contains(s.Note, "spf the record was not found") {
		t.Fatal(s.State, s.Note, s.Checks)
	}
	f.refuse("spf", true)
	if s = f.pass(); s.State != mailservice.Ready {
		t.Fatal(s.State, s.Note, s.Checks)
	}
	if senders, sends := f.held(); !sends || !slices.Equal(senders, []string{"maya", "m.chen"}) {
		t.Fatal(senders, sends)
	}
	if _, _, err := mailservice.Sender(admin(5), f.d, 5, m.ID, "M.Chen@example.test"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.counted, []string{"mailboxes"}) {
		t.Fatal(f.counted)
	}
	// A DMARC record somebody made is theirs: ours is not asked for
	if f.pass(); len(f.counted) != 1 {
		t.Fatal("a day was counted twice")
	}
}

func TestTheirDMARC(t *testing.T) {
	f := newFixture(t)
	if _, err := domains.Check(domainstest.Root(), f.Domains, id); err != nil {
		t.Fatal(err)
	}
	f.Control("put", map[string]any{"zone": domain, "name": "_dmarc", "type": "TXT", "values": []string{"v=DMARC1; p=reject"}})
	f.ready()
	f.pass()
	f.pass()
	dom, err := domains.Get(domainstest.Super(), f.Domains, domain)
	if err != nil || dom.Attention != 0 {
		t.Fatal(dom.Records, err)
	}
	if z := f.Zone(domain); !slices.Equal(z["_dmarc TXT"], []string{"v=DMARC1; p=reject"}) {
		t.Fatal(z)
	}
}

// Who may send as what: every way that must be refused is, at once.
func TestSender(t *testing.T) {
	f := newFixture(t)
	f.ready()
	_, m, err := mailservice.Create(admin(5), f.d, mailservice.NewMailbox{Domain: domain, Name: "sales"})
	if err != nil {
		t.Fatal(err)
	}
	f.pass()
	send := func(tenant uint64, box, from string) error {
		_, _, err := mailservice.Sender(admin(tenant), f.d, tenant, box, from)
		return err
	}
	if err := send(5, m.ID, m.Address); err != nil {
		t.Fatal(err)
	}
	refused(t, send(1, m.ID, m.Address), "no longer there")
	refused(t, send(5, m.ID, "ceo@example.test"), "not an address of")
	off, on := false, true
	if _, err := mailservice.ChangeMailbox(admin(5), f.d, m.Address, mailservice.Edit{On: &off}); err != nil {
		t.Fatal(err)
	}
	refused(t, send(5, m.ID, m.Address), "turned off")
	if _, err := mailservice.ChangeMailbox(admin(5), f.d, m.Address, mailservice.Edit{On: &on}); err != nil {
		t.Fatal(err)
	}
	if _, err := mailservice.Change(domainstest.Super(), f.d, domain, mailservice.Limits{Sending: &off}); err != nil {
		t.Fatal(err)
	}
	refused(t, send(5, m.ID, m.Address), "turned off")
	if _, err := mailservice.Change(domainstest.Super(), f.d, domain, mailservice.Limits{Sending: &on}); err != nil {
		t.Fatal(err)
	}
	// Nothing leaves Axiom's servers in a free trial (forge 88k-5b)
	trial.Set(map[uint64]trial.Limits{5: {}})
	t.Cleanup(func() { trial.Set(nil) })
	refused(t, send(5, m.ID, m.Address), "when the free trial ends")
	trial.Set(nil)
	// An address made anew is a new mailbox: the old connection stays out
	if _, err := mailservice.RemoveMailbox(admin(5), f.d, m.Address); err != nil {
		t.Fatal(err)
	}
	_, again, err := mailservice.Create(admin(5), f.d, mailservice.NewMailbox{Domain: domain, Name: "sales"})
	if err != nil {
		t.Fatal(err)
	}
	refused(t, send(5, m.ID, m.Address), "no longer there")
	if err := send(5, again.ID, m.Address); err != nil {
		t.Fatal(err)
	}
}

func TestMailboxes(t *testing.T) {
	f := newFixture(t)
	f.ready()
	one := 2
	if _, err := mailservice.Change(domainstest.Super(), f.d, domain, mailservice.Limits{Mailboxes: &one}); err != nil {
		t.Fatal(err)
	}
	create := func(tenant uint64, n mailservice.NewMailbox) error {
		n.Domain = domain
		_, _, err := mailservice.Create(admin(tenant), f.d, n)
		return err
	}
	refused(t, create(1, mailservice.NewMailbox{Name: "a"}), "does not use Axiom's mail servers")
	refused(t, create(5, mailservice.NewMailbox{Name: "a b"}), "cannot stand before")
	refused(t, create(5, mailservice.NewMailbox{Name: "Postmaster"}), "is kept for")
	refused(t, create(5, mailservice.NewMailbox{Name: "a", Person: "51"}), "member of this tenant")
	if err := create(5, mailservice.NewMailbox{Name: "a", Aliases: []string{"b"}}); err != nil {
		t.Fatal(err)
	}
	refused(t, create(5, mailservice.NewMailbox{Name: "b"}), "is taken by")
	// Two administrators making the last one at once: one gets it
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, n := range []string{"c", "d"} {
		wg.Go(func() { errs[i] = create(5, mailservice.NewMailbox{Name: n}) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatal(errs)
	}
	refused(t, errors.Join(errs...), "may have 2 mailboxes")
	refused(t, mailservice.Remove(domainstest.Super(), f.d, domain), "still has 2 mailboxes")
	v, err := mailservice.Look(admin(5), f.d)
	if err != nil || len(v.Mailboxes) != 2 || !v.Manager || len(v.Mine) != 0 || v.Domains[0].Mailboxes != 2 {
		t.Fatal(v, err)
	}
	if v, _ := mailservice.Look(admin(1), f.d); len(v.Domains)+len(v.Mailboxes) != 0 {
		t.Fatal("another tenant sees them", v)
	}
	for _, m := range v.Mailboxes {
		if _, err := mailservice.RemoveMailbox(admin(5), f.d, m.Address); err != nil {
			t.Fatal(err)
		}
	}
	f.pass()
	if senders, _ := f.held(); len(senders) != 0 {
		t.Fatal(senders)
	}
	refused(t, domains.Remove(domainstest.Super(), f.Domains, domain), "used by mail")
	if err := mailservice.Remove(domainstest.Super(), f.d, domain); err != nil {
		t.Fatal(err)
	}
	if _, err := domains.Check(domainstest.Root(), f.Domains, id); err != nil {
		t.Fatal(err)
	}
	if _, sends := f.held(); sends || len(f.Zone(domain)["s1._domainkey CNAME"]) != 0 {
		t.Fatal("it is still sent for", f.Zone(domain))
	}
}

// Two super administrators giving one domain to two tenants: one wins and
// the other is told whose it is.
func TestOneTenant(t *testing.T) {
	f := newFixture(t)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, tenant := range []uint64{1, 5} {
		wg.Go(func() {
			_, errs[i] = mailservice.Enable(domainstest.Super(), f.d, domain, tenant, mailservice.Limits{})
		})
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatal(errs)
	}
	refused(t, errors.Join(errs...), "is used by")
}

// Two processes sending for one tenant stay within its hour, and the
// deployment's own mail goes out all the same.
func TestShares(t *testing.T) {
	f := newFixture(t)
	f.At = time.Date(2026, 12, 24, 12, 0, 30, 0, time.UTC)
	set := mailservice.Settings{Hourly: 30, PerMinute: 100, Reserve: 5}
	f.d.Settings = func(context.Context) mailservice.Settings { return set }
	s, other := mailservice.Service{ID: "a", Domain: "a.test", HourlyLimit: 10}, mailservice.Service{ID: "b", Domain: "b.test", HourlyLimit: 100}
	ctx := context.Background()
	var wg sync.WaitGroup
	var mu sync.Mutex
	went, waits := 0, []time.Duration{}
	for range 16 {
		wg.Go(func() {
			_, err := mailservice.Take(ctx, f.d, s, 1)
			mu.Lock()
			defer mu.Unlock()
			var b *mailservice.Busy
			switch {
			case err == nil:
				went++
			case errors.As(err, &b):
				waits = append(waits, b.After)
			default:
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if went != 10 || len(waits) != 6 || waits[0] < 59*time.Minute || waits[0] > time.Hour {
		t.Fatal(went, waits)
	}
	if err := mailservice.CountOwn(ctx, f.d); err != nil {
		t.Fatal(err)
	}
	// Another tenant has what is left but the reserve: 30 - 5 - 11
	n := 0
	var back func()
	for {
		b, err := mailservice.Take(ctx, f.d, other, 1)
		if err != nil {
			refused(t, err, "sent what it may")
			break
		}
		back, n = b, n+1
	}
	if n != 14 {
		t.Fatal(n)
	}
	back() // one that did not go is given back
	if _, err := mailservice.Take(ctx, f.d, other, 1); err != nil {
		t.Fatal(err)
	}
	if err := mailservice.CountOwn(ctx, f.d); err != nil {
		t.Fatal("a code had to wait:", err)
	}
	if mine, all, err := mailservice.Sent(ctx, f.d, "a"); mine != 10 || all != 26 || err != nil {
		t.Fatal(mine, all, err)
	}
	_, err := mailservice.Take(ctx, f.d, s, 11)
	refused(t, err, "to fewer")
	f.At = f.At.Add(59 * time.Minute)
	var b *mailservice.Busy
	if _, err := mailservice.Take(ctx, f.d, s, 2); !errors.As(err, &b) || b.After > 2*time.Minute {
		t.Fatal(err, b)
	}
	f.At = f.At.Add(time.Minute)
	if _, err := mailservice.Take(ctx, f.d, s, 1); err != nil {
		t.Fatal("an hour later:", err)
	}
}

// Forge 7r-4: what may wait leaves a third of the hour for ordinary mail.
func TestALetterLeavesRoom(t *testing.T) {
	f := newFixture(t)
	f.At = time.Date(2026, 12, 24, 12, 0, 30, 0, time.UTC)
	f.d.Settings = func(context.Context) mailservice.Settings {
		return mailservice.Settings{Hourly: 100, PerMinute: 100, Reserve: 5}
	}
	s, ctx := mailservice.Service{ID: "a", Domain: "a.test", HourlyLimit: 30}, context.Background()
	for i := range 20 {
		if _, err := mailservice.TakeLater(ctx, f.d, s, 1); err != nil {
			t.Fatal(i, err)
		}
	}
	var b *mailservice.Busy
	if _, err := mailservice.TakeLater(ctx, f.d, s, 1); !errors.As(err, &b) || b.After < 59*time.Minute {
		t.Fatal("the 21st of the letter:", err)
	}
	for i := range 10 {
		if _, err := mailservice.Take(ctx, f.d, s, 1); err != nil {
			t.Fatal("ordinary mail had to wait:", i, err)
		}
	}
	f.At = f.At.Add(time.Hour)
	if _, err := mailservice.TakeLater(ctx, f.d, s, 24); err != nil {
		t.Fatal("a copy larger than the share, in an empty hour:", err)
	}
}

// How many people one message goes to, as the composer and a letter are told
// (forge 7r-5): a message to that many is taken, one more is refused.
func TestMostPeopleAMessage(t *testing.T) {
	f := newFixture(t)
	f.d.Settings = func(context.Context) mailservice.Settings { return mailservice.DefaultSettings }
	for _, c := range []struct{ hourly, most, later int }{{30, 24, 20}, {200, 24, 24}, {3, 3, 2}, {1, 1, 1}} {
		s := mailservice.Service{ID: fmt.Sprint("s", c.hourly), Domain: "a.test", HourlyLimit: c.hourly}
		if most, later := mailservice.Most(context.Background(), f.d, s); most != c.most || later != c.later {
			t.Errorf("%d an hour: %d, %d", c.hourly, most, later)
		}
		var b *mailservice.Busy
		if _, err := mailservice.Take(context.Background(), f.d, s, c.most+1); err == nil || errors.As(err, &b) {
			t.Errorf("%d an hour: one more than fits: %v", c.hourly, err)
		}
	}
}
