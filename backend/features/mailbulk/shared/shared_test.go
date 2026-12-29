package shared_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/domains/domainstest"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/mailbulk"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/contracttest"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/ses/sessim"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/shared"
	"github.com/nats-io/nats.go/jetstream"
)

const good, gone, angry = "success@simulator.amazonses.com", "bounce@simulator.amazonses.com", "complaint@simulator.amazonses.com"

// zone is what is published in DNS.
type zone struct {
	mu   sync.Mutex
	txt  map[string][]string
	down bool
}

func (z *zone) put(name, value string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.txt == nil {
		z.txt = map[string][]string{}
	}
	z.txt[name] = []string{value}
	if value == "" {
		delete(z.txt, name)
	}
}

func (z *zone) LookupTXT(_ context.Context, name string) ([]string, error) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.down {
		return nil, &net.DNSError{Name: name, IsTimeout: true}
	}
	if l := z.txt[name]; l != nil {
		return l, nil
	}
	return nil, &net.DNSError{Name: name, IsNotFound: true}
}

func (z *zone) LookupCNAME(_ context.Context, name string) (string, error) {
	return "", &net.DNSError{Name: name, IsNotFound: true}
}

type got struct {
	tenant     uint64
	connection string
	name       string
}

type fixture struct {
	*domainstest.Fixture
	d    shared.Deps
	sim  *sessim.Simulator
	dns  *zone
	plan map[uint64]bool
	kept map[string]uint64 // domains Axiom keeps mail for
	open map[uint64]adapter.Session

	mu        sync.Mutex
	events    []got
	told      []string
	published []string
}

func newFixture(t *testing.T) *fixture {
	base := domainstest.New(t, func(reg *extensions.Registry) { shared.ContributeAccess(reg) })
	sim := sessim.New()
	t.Cleanup(sim.Close)
	f := &fixture{Fixture: base, sim: sim, dns: &zone{}, plan: map[uint64]bool{5: true, 6: true}, kept: map[string]uint64{}, open: map[uint64]adapter.Session{}}
	f.d = shared.Deps{Records: base.Domains.Records, Process: &shared.Process{}, SES: sim.Options(), DNS: f.dns, Now: func() time.Time { return f.At },
		JetStream: func(context.Context) (jetstream.JetStream, error) { return base.Server.JS(), nil },
		Relay: func(context.Context) (shared.Relay, bool, error) {
			return shared.Relay{Connection: "relay", Settings: json.RawMessage(sim.Settings())}, true, nil
		},
		Included:   func(_ context.Context, t uint64) (bool, error) { return f.plan[t], nil },
		MailTenant: func(_ context.Context, d string) (uint64, bool, error) { t, ok := f.kept[d]; return t, ok, nil },
		Publish: func(_ context.Context, d string, r []mailbulk.Record) error {
			f.published = append(f.published, fmt.Sprintf("%s %d", d, len(r)))
			return nil
		},
		Emit: func(_ context.Context, t uint64, c string, e adapter.Event) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.events = append(f.events, got{t, c, e.Name})
			return nil
		},
		Tell: func(_ context.Context, t uint64, title, _, _ string) {
			f.told = append(f.told, fmt.Sprintf("%d %s", t, title))
		},
		Tenants: func(context.Context) ([]shared.Named, error) {
			return []shared.Named{{ID: "3", Name: "Infrastructure"}, {ID: "5", Name: "Northwind"}, {ID: "6", Name: "Contoso"}, {ID: "7", Name: "Free"}}, nil
		},
	}
	f.At = time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	return f
}

// call calls a tenant's connection as the connector bus does.
func (f *fixture) call(tenant uint64, op string, args any) (json.RawMessage, error) {
	f.Helper()
	f.mu.Lock()
	s := f.open[tenant]
	if s == nil {
		s, _ = shared.Impl(func() shared.Deps { return f.d }).Open(adapter.Context{}, adapter.Connection{ID: fmt.Sprintf("conn%d", tenant), Type: shared.TypeID, Tenant: tenant})
		f.open[tenant] = s
	}
	f.mu.Unlock()
	raw, _ := json.Marshal(args)
	return s.Call(adapter.Context{Context: context.Background()}, op, raw)
}

func (f *fixture) status(tenant uint64, domain string) mailbulk.Identity {
	f.Helper()
	raw, err := f.call(tenant, "identity.status", map[string]any{"domain": domain})
	if err != nil {
		f.Fatal(err)
	}
	var id mailbulk.Identity
	_ = json.Unmarshal(raw, &id)
	return id
}

// own has a tenant show a domain to be its own.
func (f *fixture) own(tenant uint64, domain string) {
	f.Helper()
	id := f.status(tenant, domain)
	f.dns.put(id.Records[0].Name, id.Records[0].Value)
	f.sim.Verify(domain)
	if !f.status(tenant, domain).Verified {
		f.Fatalf("%s is not tenant %d's", domain, tenant)
	}
}

var batches int

func (f *fixture) send(tenant uint64, from string, to ...string) ([]mailbulk.Result, error) {
	f.Helper()
	batches++
	in := mailbulk.Send{Key: fmt.Sprintf("b%d", batches), From: from, Subject: "News", Text: "Hello"}
	for i, a := range to {
		in.Recipients = append(in.Recipients, mailbulk.Recipient{Key: fmt.Sprintf("b%d-%d", batches, i), To: a, Headers: map[string]string{"List-Unsubscribe": "<https://axiom.test/u>"}})
	}
	raw, err := f.call(tenant, "send", in)
	var out struct{ Results []mailbulk.Result }
	_ = json.Unmarshal(raw, &out)
	return out.Results, err
}

func (f *fixture) sent(tenant uint64, from string, to ...string) map[string]int {
	f.Helper()
	res, err := f.send(tenant, from, to...)
	if err != nil {
		f.Fatal(err)
	}
	n := map[string]int{}
	for _, r := range res {
		n[r.Status]++
		if r.MessageID == "" {
			continue
		}
		for range 2 { // SNS may tell twice
			for _, note := range f.sim.Notifications(r.MessageID) {
				if err := shared.Receive(context.Background(), f.d, note.Body); err != nil {
					f.Fatal(err)
				}
			}
		}
	}
	return n
}

func many(n int, to string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = to
	}
	return out
}

func refused(t *testing.T, err error, with string) {
	t.Helper()
	var ce *connectors.Error
	if !errors.As(err, &ce) || ce.Code != connectors.CodeInvalid || !strings.Contains(ce.Message, with) {
		t.Fatalf("want a refusal saying %q, got %v", with, err)
	}
}

func (f *fixture) look(tenant uint64) shared.View {
	f.Helper()
	v, err := shared.Look(features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 50, TenantID: tenant}}, f.d)
	if err != nil {
		f.Fatal(err)
	}
	return v
}

func (f *fixture) set(tenant uint64, c shared.Change) {
	f.Helper()
	if err := shared.Set(domainstest.Super(), f.d, tenant, c); err != nil {
		f.Fatal(err)
	}
}

func num(n int64) *int64 { return &n }

// It is a mail.bulk type like the others.
func TestContract(t *testing.T) {
	f := newFixture(t)
	f.own(5, "maya.test")
	contracttest.Run(t, func(op string, args any) (json.RawMessage, error) { return f.call(5, op, args) }, contracttest.Options{
		Domain: "maya.test", Unverified: "pending.test", To: good, Bounce: gone,
		Events: func(id string) ([]string, error) {
			return strings.Split(strings.ReplaceAll(strings.Join(f.sim.Events(id), " "), "Bounce", "bounced"), " "), nil
		},
	})
}

// A domain is whose DNS says so, and only one tenant's at a time.
func TestDomains(t *testing.T) {
	f := newFixture(t)
	id := f.status(5, "maya.test")
	if id.Verified || len(id.Records) != 4 || id.Records[0].Type != "TXT" || id.Records[0].Name != "_axiom.maya.test" {
		t.Fatalf("%+v", id)
	}
	// SES knows the domain, but nothing says it is this tenant's
	f.sim.Verify("maya.test")
	if f.status(5, "maya.test").Verified {
		t.Fatal("given without proof")
	}
	_, err := f.send(5, "news@maya.test", good)
	refused(t, err, "not ready to send from")
	f.own(5, "maya.test")
	if n := f.sent(5, "news@maya.test", good, good); n[mailbulk.Accepted] != 2 {
		t.Fatalf("%v", n)
	}
	if got := f.events; len(got) == 0 || got[0] != (got0(5)) {
		t.Fatalf("%v", got)
	}

	// Another tenant cannot send from it, nor take it with a proof of its
	// own while the owner's stands or DNS does not answer
	_, err = f.send(6, "news@maya.test", good)
	refused(t, err, "not ready to send from")
	theirs, ours := f.status(6, "maya.test").Records[0], id.Records[0]
	f.dns.mu.Lock()
	f.dns.txt[ours.Name] = []string{ours.Value, theirs.Value}
	f.dns.mu.Unlock()
	_, err = f.call(6, "identity.status", map[string]any{"domain": "maya.test"})
	refused(t, err, "another business")
	f.dns.down = true
	if f.status(6, "maya.test").Verified {
		t.Fatal("given while DNS does not answer")
	}
	f.dns.down = false
	// The domain was sold: only the new owner's proof is there
	f.dns.put(theirs.Name, theirs.Value)
	if !f.status(6, "maya.test").Verified {
		t.Fatal("the new owner does not get it")
	}
	if n := f.sent(6, "news@maya.test", good); n[mailbulk.Accepted] != 1 {
		t.Fatalf("%v", n)
	}
	_, err = f.send(5, "news@maya.test", good)
	refused(t, err, "not ready to send from")

	// One whose mail Axiom keeps needs no proof, and its records are written
	f.kept["shop.test"] = 5
	id = f.status(5, "shop.test")
	if len(id.Records) != 3 || len(f.published) != 1 || f.published[0] != "shop.test 3" {
		t.Fatalf("%+v %v", id, f.published)
	}
	_, err = f.call(6, "identity.status", map[string]any{"domain": "shop.test"})
	refused(t, err, "another business")

	if err := f.d.Drop(context.Background(), 6, "maya.test"); err != nil {
		t.Fatal(err)
	}
	if own, _ := f.d.Of(context.Background(), 6); len(own) != 0 {
		t.Fatalf("%v", own)
	}
	// Wishes are few, and one given up leaves the account
	for i := range 11 {
		f.status(6, fmt.Sprintf("d%d.test", i))
	}
	a, _ := f.d.Read(context.Background(), 6)
	if len(a.Asked) != 10 {
		t.Fatalf("%v", a.Asked)
	}
}

func got0(tenant uint64) got { return got{tenant, fmt.Sprintf("conn%d", tenant), "delivered"} }

// One limit for everyone, and one tenant's own in its place, held to by
// itself however much is sent at once, until the next month.
func TestLimit(t *testing.T) {
	f := newFixture(t)
	f.own(5, "maya.test")
	f.own(6, "contoso.test")
	if v := f.look(5); !v.Allowed || !v.Ready || v.Monthly != shared.DefaultMonthly || v.Left != shared.DefaultMonthly {
		t.Fatalf("%+v", v)
	}
	f.set(0, shared.Change{Monthly: num(3)})
	f.set(6, shared.Change{Monthly: num(20)})
	if n := f.sent(5, "news@maya.test", many(5, good)...); n[mailbulk.Accepted] != 3 || n[mailbulk.Deferred] != 2 {
		t.Fatalf("%v", n)
	}
	if v := f.look(5); v.Monthly != 3 || v.Used != 3 || v.Left != 0 || !v.ResetsAt.Equal(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("%+v", v)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			in := mailbulk.Send{Key: fmt.Sprintf("w%d", i), From: "news@contoso.test", Subject: "s", Text: "t"}
			for j := range 5 {
				in.Recipients = append(in.Recipients, mailbulk.Recipient{Key: fmt.Sprintf("w%d-%d", i, j), To: good, Headers: map[string]string{"list-unsubscribe": "<x>"}})
			}
			raw, err := f.call(6, "send", in)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			total += strings.Count(string(raw), `"accepted"`)
			mu.Unlock()
		}()
	}
	wg.Wait()
	if total != 20 {
		t.Fatalf("sent %d of 20", total)
	}
	// What was not taken does not count
	f.set(6, shared.Change{Monthly: num(22)})
	if n := f.sent(6, "news@contoso.test", "nobody", good); n[mailbulk.Rejected] != 1 || n[mailbulk.Accepted] != 1 {
		t.Fatalf("%v", n)
	}
	if v := f.look(6); v.Used != 21 {
		t.Fatalf("%+v", v)
	}
	f.set(6, shared.Change{AsEveryone: true})
	if v := f.look(6); v.Monthly != 3 || v.Left != 0 {
		t.Fatalf("%+v", v)
	}
	if n, more, err := f.d.Left(context.Background(), 5); err != nil || n != 0 || more.Month() != time.February {
		t.Fatal(n, more, err)
	}
	f.At = time.Date(2027, 2, 1, 0, 0, 1, 0, time.UTC)
	if n := f.sent(5, "news@maya.test", many(3, good)...); n[mailbulk.Accepted] != 3 {
		t.Fatalf("the next month: %v", n)
	}
	if err := shared.Set(features.ServiceArgs{Ctx: context.Background(), Principal: features.AnonymousPrincipal()}, f.d, 5, shared.Change{Monthly: num(9)}); err == nil {
		t.Fatal("anybody may change it")
	}
}

// Who may use it, and what mail it is not for.
func TestAccess(t *testing.T) {
	f := newFixture(t)
	_, err := f.call(7, "identity.status", map[string]any{"domain": "free.test"})
	refused(t, err, "your plan")
	if v := f.look(7); v.Allowed {
		t.Fatalf("%+v", v)
	}
	f.set(7, shared.Change{Access: shared.Always})
	f.own(7, "free.test")
	trial.Set(map[uint64]trial.Limits{7: {}}) // none in a free trial, whatever was given (forge 88k-5b)
	t.Cleanup(func() { trial.Set(nil) })
	_, err = f.send(7, "a@free.test", good)
	refused(t, err, "when the free trial ends")
	if f.look(7).Allowed {
		t.Error("shown as allowed in a trial")
	}
	trial.Set(nil)
	f.set(5, shared.Change{Access: shared.Never})
	_, err = f.call(5, "check", map[string]any{})
	refused(t, err, "your plan")

	_, err = f.call(7, "send", mailbulk.Send{Key: "k", From: "a@free.test", Subject: "s", Text: "t", Recipients: []mailbulk.Recipient{{Key: "1", To: good}, {Key: "2", To: good}}})
	refused(t, err, "unsubscribe")
	f.sim.Sandbox(true)
	f.At = f.At.Add(time.Hour)
	_, err = f.send(7, "a@free.test", good, good)
	refused(t, err, "not approved")
	if _, err := f.send(7, "a@free.test", good); err != nil {
		t.Fatalf("a test in the sandbox: %v", err)
	}
}

// Too many bounces or complaints pause one tenant and nobody else, once,
// whoever counted them, and only a person resumes it.
func TestPause(t *testing.T) {
	f := newFixture(t)
	f.own(5, "maya.test")
	f.own(6, "contoso.test")
	f.sent(5, "news@maya.test", append(many(4, gone), many(20, good)...)...)
	if v := f.look(5); v.Paused {
		t.Fatalf("four bounces pause: %+v", v)
	}
	f.sent(5, "news@maya.test", gone)
	if v := f.look(5); !v.Paused || !strings.Contains(v.PausedWhy, "5 of the last 25") {
		t.Fatalf("%+v", v)
	}
	if len(f.told) != 2 || !strings.HasPrefix(f.told[0], "5 ") || !strings.HasPrefix(f.told[1], "3 Northwind") {
		t.Fatalf("%v", f.told)
	}
	_, err := f.send(5, "news@maya.test", good)
	refused(t, err, "is paused, because too many addresses")
	if n := f.sent(6, "news@contoso.test", good); n[mailbulk.Accepted] != 1 {
		t.Fatalf("the other tenant: %v", n)
	}
	if err := shared.Resume(domainstest.Super(), f.d, 5); err != nil {
		t.Fatal(err)
	}
	if n := f.sent(5, "news@maya.test", good, gone); n[mailbulk.Accepted] != 2 || f.look(5).Paused || f.look(5).Used != 27 {
		t.Fatalf("resumed: %v %+v", n, f.look(5))
	}
	f.sent(6, "news@contoso.test", angry, angry, angry)
	if v := f.look(6); !v.Paused || !strings.Contains(v.PausedWhy, "spam") {
		t.Fatalf("%+v", v)
	}

	// Amazon stops one itself
	f.sim.Stop("axiom-5")
	_, err = f.send(5, "news@maya.test", good)
	refused(t, err, "Amazon")
	if v := f.look(5); !v.Paused || v.Used != 27 {
		t.Fatalf("%+v", v)
	}
	if err := shared.Resume(domainstest.Super(), f.d, 5); err != nil {
		t.Fatal(err)
	}
	if n := f.sent(5, "news@maya.test", good); n[mailbulk.Accepted] != 1 {
		t.Fatalf("%v", n)
	}
	if err := shared.Pause(domainstest.Super(), f.d, 5, "the invoice is open"); err != nil {
		t.Fatal(err)
	}
	_, err = f.send(5, "news@maya.test", good)
	refused(t, err, "the invoice is open")

	// A notice nobody signed counts for nothing
	if err := shared.Receive(context.Background(), f.d, []byte(`{"Type":"Notification","Message":"{}"}`)); err == nil {
		t.Fatal("an unsigned notice was taken in")
	}
}
