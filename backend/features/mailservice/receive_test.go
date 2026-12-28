package mailservice_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/domains"
	"github.com/SgtFlame/foundation/backend/features/domains/domainstest"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/keeptest"
	"github.com/SgtFlame/foundation/backend/features/mailfront/wire"
	"github.com/SgtFlame/foundation/backend/features/mailservice"
	"github.com/SgtFlame/foundation/backend/features/mailstore"
	"github.com/nats-io/nats.go/jetstream"
)

// person is the member a mailbox is for.
func person(user uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: 5}}
}

type receiving struct {
	*fixture
	front *mailservice.Front
	st    mailservice.Settings
}

func newReceiving(t *testing.T) *receiving {
	f := newFixture(t)
	r := &receiving{fixture: f, st: mailservice.DefaultSettings}
	r.st.Host, r.st.Address = "mx.own.test", "192.0.2.7"
	f.d.Settings = func(context.Context) mailservice.Settings { return r.st }
	f.d.Drilled = func(context.Context) bool { return true }
	f.d.Store = mailstore.New(func(context.Context, uint64) (jetstream.JetStream, error) { return f.Server.JS(), nil })
	f.d.Tenants = func(context.Context) ([]mailservice.Named, error) { return []mailservice.Named{{ID: "5"}}, nil }
	r.front = &mailservice.Front{Deps: func() mailservice.Deps { return f.d }}
	return r
}

// on turns receiving on and makes two mailboxes: maya@ (hello@) for user
// 50, and the shared team@.
func (r *receiving) on() {
	r.Helper()
	r.Control("delegate", map[string]any{"zone": domain})
	yes := true
	if _, err := mailservice.Enable(domainstest.Super(), r.d, domain, 5, mailservice.Limits{Receiving: &yes}); err != nil {
		r.Fatal(err)
	}
	for _, n := range []mailservice.NewMailbox{{Domain: domain, Name: "maya", Person: "50", Aliases: []string{"hello"}}, {Domain: domain, Name: "team"}} {
		if _, _, err := mailservice.Create(admin(5), r.d, n); err != nil {
			r.Fatal(err)
		}
	}
}

func (r *receiving) mail(address, folder string) []mailstore.Message {
	r.Helper()
	s, err := mailservice.Get(domainstest.Super(), r.d, domain)
	if err != nil {
		r.Fatal(err)
	}
	i := slices.IndexFunc(s.Mailboxes, func(m mailservice.Mailbox) bool { return m.Address == address })
	a, err := r.d.Store.Account(context.Background(), 5, s.Mailboxes[i].ID)
	if err != nil {
		r.Fatal(err)
	}
	out, err := a.Messages(context.Background(), folder)
	if err != nil {
		r.Fatal(err)
	}
	return out
}

func code(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || wire.Code(err) != want {
		t.Fatalf("got %v, not %s", err, want)
	}
}

// Receiving waits for a server and a restored backup, writes the MX record
// and the server's address, never takes over one made by hand, and removes
// its own when it is turned off.
func TestReceivingRecords(t *testing.T) {
	r := newReceiving(t)
	yes, no := true, false
	r.Control("delegate", map[string]any{"zone": domain})
	if _, err := domains.Add(domainstest.Super(), r.Domains, "own.test", ""); err != nil {
		t.Fatal(err)
	}
	enable := func(l mailservice.Limits) error {
		_, err := mailservice.Enable(domainstest.Super(), r.d, domain, 5, l)
		return err
	}
	drilled := false
	r.d.Drilled = func(context.Context) bool { return drilled }
	refused(t, enable(mailservice.Limits{Receiving: &yes}), "restore drill")
	r.st.Host = ""
	refused(t, enable(mailservice.Limits{Receiving: &yes, Force: true}), "no mail server")
	r.st.Host = "mx.own.test"
	if err := enable(mailservice.Limits{Receiving: &yes, Sending: &no, Force: true}); err != nil {
		t.Fatal(err)
	}
	s := r.pass()
	for range 4 {
		s = r.pass()
	}
	wants := func(name string) string {
		d, err := domains.Get(domainstest.Root(), r.Domains, name)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, w := range d.Wants {
			out = append(out, w.By+" "+w.Name+" "+w.Type+" "+strings.Join(w.Values, ","))
		}
		return strings.Join(out, "; ")
	}
	if s.State != mailservice.Ready || wants(domain) != "mail-in @ MX 10 mx.own.test" || wants("own.test") != "mail-host mx A 192.0.2.7" {
		t.Fatalf("%s %q: %s / %s", s.State, s.Note, wants(domain), wants("own.test"))
	}
	if _, err := mailservice.Change(domainstest.Super(), r.d, domain, mailservice.Limits{Receiving: &no}); err != nil {
		t.Fatal(err)
	}
	if s = r.pass(); s.State != mailservice.Off || wants(domain) != "" {
		t.Fatalf("%s: %s", s.State, wants(domain))
	}
}

// A message goes to the mailbox its address is of, once; other addresses
// are refused before it is sent, and a full mailbox asks to wait.
func TestDeliver(t *testing.T) {
	r, ctx := newReceiving(t), context.Background()
	r.on()
	for _, a := range []string{"maya@" + domain, "Hello@" + strings.ToUpper(domain), "maya+shop@" + domain, "team@" + domain, "postmaster@" + domain} {
		if err := r.front.Recipient(ctx, a); err != nil {
			t.Errorf("%s: %v", a, err)
		}
	}
	for _, a := range []string{"nobody@" + domain, "maya@elsewhere.test", "maya@sub." + domain, "maya", "", "@" + domain, "maya@" + domain + "@elsewhere.test", "maya%elsewhere.test@" + domain} {
		if err := r.front.Recipient(ctx, a); wire.Code(err) != wire.Unknown || err == nil {
			t.Errorf("%q: %v", a, err)
		}
	}
	raw := []byte("Subject: Hi\r\n\r\nHello\r\n")
	give := func(key string, junk bool, to ...string) error {
		return r.front.Deliver(ctx, wire.Envelope{From: "bo@elsewhere.test", To: to, Key: key, Junk: junk}, raw)
	}
	for range 2 { // sent again: stored once, for each mailbox once
		if err := give("k1", false, "maya@"+domain, "hello@"+domain, "team@"+domain, "nobody@"+domain); err != nil {
			t.Fatal(err)
		}
	}
	if err := give("k2", true, "maya@"+domain); err != nil {
		t.Fatal(err)
	}
	if a, b, c := r.mail("maya@"+domain, "INBOX"), r.mail("team@"+domain, "INBOX"), r.mail("maya@"+domain, "Junk"); len(a) != 1 || len(b) != 1 || len(c) != 1 {
		t.Fatal(len(a), len(b), len(c))
	}
	code(t, give("k3", false, "nobody@"+domain), wire.Unknown)
	if _, err := mailservice.SetUnknown(admin(5), r.d, domain, "team@"+domain); err != nil {
		t.Fatal(err)
	}
	if err := give("k3", false, "nobody@"+domain); err != nil || len(r.mail("team@"+domain, "INBOX")) != 2 {
		t.Fatal(err)
	}
	if v, err := mailservice.Look(admin(5), r.d); err != nil || v.Domains[0].Unknown != "team@"+domain || v.Host != "mx.own.test" {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err := mailservice.SetUnknown(admin(5), r.d, domain, ""); err != nil {
		t.Fatal(err)
	}
	code(t, r.front.Recipient(ctx, "nobody@"+domain), wire.Unknown)

	one, no := 1, false
	if _, err := mailservice.Change(domainstest.Super(), r.d, domain, mailservice.Limits{StorageMB: &one}); err != nil {
		t.Fatal(err)
	}
	raw = bytes.Repeat([]byte("x"), 1<<20)
	if err := give("k4", false, "maya@"+domain); err != nil {
		t.Fatal(err)
	}
	code(t, r.front.Recipient(ctx, "maya@"+domain), wire.Full)
	if err := r.front.Room(ctx, 5, "123"); err != nil {
		t.Fatal(err)
	}
	if _, err := mailservice.Change(domainstest.Super(), r.d, domain, mailservice.Limits{Receiving: &no}); err != nil {
		t.Fatal(err)
	}
	code(t, r.front.Recipient(ctx, "team@"+domain), wire.Unknown)
}

// A device password is made by the mailbox's person, shown once, opens that
// mailbox alone, and stops at once when it is removed, the mailbox is
// turned off or the person leaves; wrong ones lock for a while.
func TestPasswords(t *testing.T) {
	mailservice.SetRecheck(t, 50*time.Millisecond)
	r, ctx := newReceiving(t), context.Background()
	r.on()
	members := map[uint64]bool{50: true}
	r.d.Member = func(_ context.Context, t, u uint64) bool { return t == 5 && members[u] }
	maya, team := "maya@"+domain, "team@"+domain
	_, _, err := mailservice.AddPassword(admin(5), r.d, maya, "Phone")
	refused(t, err, "only the person")
	_, _, err = mailservice.AddPassword(person(50), r.d, "nobody@"+domain, "Phone")
	refused(t, err, "no mailbox")
	give := keeptest.Install(t, 50, nil) // forge 88l-4
	if _, _, err := mailservice.AddPassword(person(50), r.d, maya, "Phone"); !identity.NeedsStep(err) {
		t.Fatalf("a password with no second step: %v", err)
	}
	give()
	p, text, err := mailservice.AddPassword(person(50), r.d, maya, "Phone")
	identity.InstallSecretRule(nil)
	if err != nil || len(text) != 29 || p.Hash != "" {
		t.Fatal(p, text, err)
	}
	if _, _, err := mailservice.AddPassword(admin(5), r.d, team, "Desk"); err != nil {
		t.Fatal(err)
	}
	open := func(name, password, ip string) (net.Conn, error) {
		h, err := r.front.Open(ctx, wire.Opening{Kind: wire.POP3, Name: name, Password: password, IP: ip})
		if err != nil {
			return nil, err
		}
		a, b := net.Pipe()
		go func() { h(ctx, b); _ = b.Close() }()
		_ = a.SetDeadline(time.Now().Add(5 * time.Second))
		return a, nil
	}
	works := func() net.Conn {
		t.Helper()
		c, err := open("Hello@"+domain, strings.ToUpper(strings.ReplaceAll(text, "-", " ")), "192.0.2.1")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write([]byte("STAT\r\n")); err != nil {
			t.Fatal(err)
		}
		if line, err := bufio.NewReader(c).ReadString('\n'); err != nil || line != "+OK 0 0\r\n" {
			t.Fatal(line, err)
		}
		return c
	}
	ends := func(c net.Conn) {
		t.Helper()
		if _, err := c.Read(make([]byte, 1)); err == nil {
			t.Fatal("the session went on")
		}
		_, err := open(maya, text, "192.0.2.1")
		code(t, err, wire.Denied)
	}
	c := works()
	v, err := mailservice.Look(person(50), r.d)
	if err != nil || len(v.Mine) != 1 || len(v.Mine[0].Passwords) != 1 || v.Mine[0].Passwords[0].UsedAt == nil {
		t.Fatalf("%+v %v", v, err)
	}
	if raw, _ := json.Marshal(v); strings.Contains(string(raw), "hash") {
		t.Fatalf("a hash is shown: %s", raw)
	}
	members[50] = false
	ends(c)
	members[50] = true
	c = works()
	off, on := false, true
	if _, err := mailservice.ChangeMailbox(admin(5), r.d, maya, mailservice.Edit{On: &off}); err != nil {
		t.Fatal(err)
	}
	ends(c)
	if _, err := mailservice.ChangeMailbox(admin(5), r.d, maya, mailservice.Edit{On: &on}); err != nil {
		t.Fatal(err)
	}
	c = works()
	refused(t, mailservice.RemovePassword(person(51), r.d, team, p.ID), "")
	if err := mailservice.RemovePassword(admin(5), r.d, maya, p.ID); err != nil {
		t.Fatal(err)
	}
	ends(c)

	_, text, err = mailservice.AddPassword(person(50), r.d, maya, "Phone")
	if err != nil {
		t.Fatal(err)
	}
	_, err = open(team, text, "192.0.2.1")
	code(t, err, wire.Denied)
	for range 10 {
		_, err = open(maya, "wrong", "192.0.2.9")
		code(t, err, wire.Denied)
	}
	_, err = open(maya, text, "192.0.2.9")
	code(t, err, wire.Locked)
	_ = works().Close() // from elsewhere it goes on

	_, err = r.front.Open(ctx, wire.Opening{Kind: wire.IMAP, Name: maya, Password: text})
	code(t, err, wire.Refused) // no IMAP server here
}

// A removed mailbox's mail is cleared after thirty days, and not before.
func TestClearOut(t *testing.T) {
	r, ctx := newReceiving(t), context.Background()
	r.on()
	give := func(to string) {
		t.Helper()
		if err := r.front.Deliver(ctx, wire.Envelope{To: []string{to}}, []byte("Subject: "+to+"\r\n\r\n")); err != nil {
			t.Fatal(err)
		}
	}
	give("maya@" + domain)
	give("team@" + domain)
	s, _ := mailservice.Get(domainstest.Super(), r.d, domain)
	a, err := r.d.Store.Account(ctx, 5, s.Mailboxes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	left := func() int { m, _ := a.Messages(ctx, "INBOX"); return len(m) }
	if _, err := mailservice.RemoveMailbox(admin(5), r.d, "maya@"+domain); err != nil {
		t.Fatal(err)
	}
	r.At = r.At.Add(29 * 24 * time.Hour)
	for range 2 {
		if err := mailservice.ClearDaily(ctx, r.d); err != nil || left() != 1 {
			t.Fatal(err, left())
		}
	}
	r.At = r.At.Add(2 * 24 * time.Hour)
	if err := mailservice.ClearDaily(ctx, r.d); err != nil || left() != 0 || len(r.mail("team@"+domain, "INBOX")) != 1 {
		t.Fatal(err, left())
	}
}
