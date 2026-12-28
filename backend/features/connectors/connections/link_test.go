package connections_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/bank/banktest"
	"github.com/SgtFlame/foundation/backend/features/bank/plaid"
	"github.com/SgtFlame/foundation/backend/features/bank/plaid/plaidsim"
	"github.com/SgtFlame/foundation/backend/features/bank/simplefin"
	"github.com/SgtFlame/foundation/backend/features/bank/simplefin/simplefinsim"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/keeptest"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// bankSetup serves Plaid against its simulator in a process of its own.
func bankSetup(t *testing.T) (*fixture, *plaidsim.Simulator, oauth.Deps) {
	f := setup(t)
	sim := plaidsim.New()
	t.Cleanup(sim.Close)
	bank.Contribute(f.reg)
	banktest.Contribute(f.reg)
	od := oauth.Deps{Connections: func() connections.Deps { return *f.live }, PublicBase: "http://axiom.test/"}
	f.live.Extensions = f.reg
	f.live.Tokens = oauth.Tokens{Deps: od, Holder: "p1"}
	f.deps = *f.live
	f.serve(adapter.Options{Name: "bank", Types: []connectors.Type{plaid.Type()}, Contracts: []connectors.Contract{bank.Contract()},
		Impls: []adapter.Impl{plaid.Impl(plaid.Options{BaseURL: sim.Server.URL, HTTP: sim.Server.Client()})}})
	f.online(plaid.TypeID)
	return f, sim, od
}

func aBank(name string) map[string]any {
	return map[string]any{"type": plaid.TypeID, "name": name, "settings": map[string]any{"clientId": plaidsim.ClientID, "environment": "sandbox"}, "secrets": map[string]any{"secret": plaidsim.Secret}}
}

func (f *fixture) lines(as features.ServiceArgs, id string) (bank.Page, *connectors.Error) {
	raw, e := f.deps.Dispatcher.Call(as, connectors.Call{Contract: bank.ContractRef, Operation: "transactions.sync", Connection: id, Args: json.RawMessage(`{}`)})
	var p bank.Page
	_ = json.Unmarshal(raw, &p)
	return p, e
}

func state(url string) string { return url[strings.Index(url, "state=")+len("state="):] }

// A person signs a connection in on the page its service makes: only they
// may finish it, once, and what it gives is kept as the connection's
// secret, in no event and shown to nobody (forge 83b-1).
func TestLinkSignIn(t *testing.T) {
	f, sim, od := bankSetup(t)
	c := f.create(aBank("Everyday bank"))
	if _, e := f.lines(args(), c.ID); e == nil || e.Code != connectors.CodeAuth {
		t.Fatalf("read before the sign-in: %v", e)
	}
	if _, err := oauth.Start(user(2), od, c.ID, ""); err == nil {
		t.Fatal("another person started it")
	}
	page, err := oauth.Start(args(), od, c.ID, "/workbench?app=budget")
	if err != nil || !strings.HasPrefix(page, "https://secure.plaid.test/hl/") {
		t.Fatal(page, err)
	}
	back := sim.Finish(page)
	if !strings.HasPrefix(back, "http://axiom.test"+oauth.CallbackPath+"?state=") {
		t.Fatal(back)
	}
	if _, err := oauth.Finish(user(2), od, state(back), "", ""); codeOf(err) != "oauth_state_other" {
		t.Fatalf("another person finished it: %v", err)
	}
	if _, err := oauth.Finish(args(), od, state(back)+"x", "", ""); codeOf(err) != "oauth_state_unknown" {
		t.Fatalf("a made-up state: %v", err)
	}
	done, err := oauth.Finish(args(), od, state(back), "", "")
	if err != nil || done.Account != plaidsim.Bank || done.Return != "/workbench?app=budget" || done.Connection != c.ID {
		t.Fatalf("%+v %v", done, err)
	}
	if _, err := oauth.Finish(args(), od, state(back), "", ""); codeOf(err) != "oauth_state_unknown" {
		t.Fatalf("a spent state: %v", err)
	}
	eventually(t, "the lines read", 3*time.Second, func() bool { p, e := f.lines(args(), c.ID); return e == nil && len(p.Added) > 0 })
	if _, e := f.lines(user(2), c.ID); e == nil {
		t.Fatal("another person read it")
	}
	desc := f.query(args(), "connections.describe", map[string]any{"id": c.ID})
	eventually(t, "the bank shown", 3*time.Second, func() bool { return strings.Contains(desc.json(), plaidsim.Bank) })
	shown := desc.json()
	_ = f.p.History(context.Background(), 1, live.Target{Area: live.AreaDefinitions, Type: connections.TargetType, ID: c.ID}, func(e live.Event) bool {
		raw, _ := json.Marshal(e)
		shown += string(raw)
		return true
	})
	if strings.Contains(shown, "access-sandbox") || strings.Contains(shown, "public-sandbox") || strings.Contains(shown, plaidsim.Secret) || !strings.Contains(shown, `"link":{"leaving"`) {
		t.Fatalf("shown: %s", shown)
	}
	if b := sim.Bodies(); strings.Contains(b, `"client_user_id":"1"`) || strings.Contains(b, "Everyday bank") {
		t.Fatalf("Plaid was told who it is: %s", b)
	}

	// The bank asks for its person again: the same sign-in is renewed
	sim.Fail("ITEM_LOGIN_REQUIRED")
	if _, e := f.lines(args(), c.ID); e == nil || e.Code != connectors.CodeAuth {
		t.Fatalf("signed out: %v", e)
	}
	page, err = oauth.Start(args(), od, c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := oauth.Finish(args(), od, state(sim.Finish(page)), "", ""); err != nil || sim.Items() != 1 {
		t.Fatal(err, sim.Items())
	}
	eventually(t, "the lines read again", 3*time.Second, func() bool { _, e := f.lines(args(), c.ID); return e == nil })

	// Deleting it makes the service forget it, then its secrets go
	f.keep()
	f.ok("connection.delete", c.ID, map[string]any{})
	eventually(t, "the sign-in forgotten", 5*time.Second, func() bool { return sim.Items() == 0 && f.secrets.count() == 0 })
}

// A sign-in that was finished on the service's page and never came back,
// the window having been closed, is taken up by the next start: a service
// may count each one.
func TestLinkTakenUp(t *testing.T) {
	f, sim, od := bankSetup(t)
	c := f.create(aBank("Everyday bank"))
	page, err := oauth.Start(args(), od, c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	back := sim.Finish(page)
	again, err := oauth.Start(args(), od, c.ID, "")
	if err != nil || !strings.HasPrefix(again, "http://axiom.test"+oauth.CallbackPath) {
		t.Fatal(again, err)
	}
	if done, err := oauth.Finish(args(), od, state(again), "", ""); err != nil || done.Connection != c.ID {
		t.Fatal(done, err)
	}
	if _, err := oauth.Finish(args(), od, state(back), "", ""); codeOf(err) != "oauth_state_unknown" {
		t.Fatalf("the first one's state: %v", err)
	}
	eventually(t, "the lines read", 3*time.Second, func() bool { _, e := f.lines(args(), c.ID); return e == nil })
	if sim.Items() != 1 {
		t.Fatalf("%d sign-ins", sim.Items())
	}
	// One that was not finished is simply begun anew
	other := f.create(aBank("Another"))
	one, _ := oauth.Start(args(), od, other.ID, "")
	two, err := oauth.Start(args(), od, other.ID, "")
	if err != nil || one == two || !strings.HasPrefix(two, "https://secure.plaid.test") {
		t.Fatal(one, two, err)
	}
}

// Another bank at the same service takes the keys of the first connection:
// only its owner's, of the same type, never the sign-in (forge 83b-1); and
// both a copy and a sign-in ask for the second step before anything leaves.
func TestSecretsFrom(t *testing.T) {
	f, sim, od := bankSetup(t)
	first := f.create(aBank("Everyday bank"))
	page, _ := oauth.Start(args(), od, first.ID, "")
	if _, err := oauth.Finish(args(), od, state(sim.Finish(page)), "", ""); err != nil {
		t.Fatal(err)
	}
	second := map[string]any{"type": plaid.TypeID, "name": "Other bank", "settings": map[string]any{"clientId": plaidsim.ClientID, "environment": "sandbox"}, "secretsFrom": first.ID}
	give := keeptest.Install(t, 1, nil)
	had := f.secrets.count()
	if res := f.doAs(args(), "connection.create", "", second); res.Common.ErrorCode != identity.NeedsSecondStep || f.secrets.count() != had {
		t.Fatalf("copied without a second step: %+v", res)
	}
	asked := len(sim.Bodies())
	if _, err := oauth.Start(args(), od, first.ID, ""); codeOf(err) != identity.NeedsSecondStep || len(sim.Bodies()) != asked {
		t.Fatalf("a sign-in with no second step: %v", err)
	}
	give()
	c := f.create(second)
	if keys := keysOf(c.Secrets); !slices.Equal(keys, []string{"secret"}) {
		t.Fatalf("copied: %v", keys)
	}
	if page, err := oauth.Start(args(), od, c.ID, ""); err != nil {
		t.Fatal(err)
	} else if _, err := oauth.Finish(args(), od, state(sim.Finish(page)), "", ""); err != nil || sim.Items() != 2 {
		t.Fatal(err, sim.Items())
	}
	if res := f.doAs(user(2), "connection.create", "", second); res.Common.Code < 400 {
		t.Fatal("another person copied its keys")
	}
	second["type"], second["settings"] = banktest.TypeID, map[string]any{}
	if res := f.doAs(args(), "connection.create", "", second); res.Common.Code < 400 {
		t.Fatal("copied into another type")
	}
}

func keysOf(m map[string]string) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// A connection whose service gives its person a code is signed in with it:
// by them alone, after their second step, once; no page is opened, and the
// code and what it gave are in no event and shown to nobody (forge 83b-3).
func TestLinkWithCode(t *testing.T) {
	f := setup(t)
	sim := simplefinsim.New(time.Now().UTC())
	t.Cleanup(sim.Close)
	bank.Contribute(f.reg)
	od := oauth.Deps{Connections: func() connections.Deps { return *f.live }, PublicBase: "http://axiom.test/"}
	f.live.Extensions = f.reg
	f.live.Tokens = oauth.Tokens{Deps: od, Holder: "p1"}
	f.deps = *f.live
	f.serve(adapter.Options{Name: "bank", Types: []connectors.Type{simplefin.Type()}, Contracts: []connectors.Contract{bank.Contract()},
		Impls: []adapter.Impl{simplefin.Impl(simplefin.Options{Host: sim.Host(), HTTP: sim.Server.Client()})}})
	f.online(simplefin.TypeID)
	c := f.create(map[string]any{"type": simplefin.TypeID, "name": "My bank", "settings": map[string]any{}})
	if _, err := oauth.Start(args(), od, c.ID, ""); codeOf(err) != "invalid_args" {
		t.Fatalf("a page of a service that has none: %v", err)
	}
	code := sim.Token()
	if _, err := oauth.Claim(user(2), od, c.ID, code); err == nil {
		t.Fatal("another person brought a code")
	}
	give := keeptest.Install(t, 1, nil)
	if _, err := oauth.Claim(args(), od, c.ID, code); codeOf(err) != identity.NeedsSecondStep {
		t.Fatalf("without a second step: %v", err)
	}
	give()
	if account, err := oauth.Claim(args(), od, c.ID, code); err != nil || account != simplefinsim.Bank {
		t.Fatal(account, err)
	}
	if _, err := oauth.Claim(args(), od, c.ID, code); codeOf(err) != "oauth_exchange_failed" || !strings.Contains(err.Error(), "used before") || strings.Contains(err.Error(), code) {
		t.Fatalf("the same code again: %v", err)
	}
	eventually(t, "the lines read", 3*time.Second, func() bool { p, e := f.lines(args(), c.ID); return e == nil && len(p.Added) > 0 })
	desc := f.query(args(), "connections.describe", map[string]any{"id": c.ID})
	eventually(t, "the bank shown", 3*time.Second, func() bool { return strings.Contains(desc.json(), simplefinsim.Bank) })
	shown := desc.json()
	_ = f.p.History(context.Background(), 1, live.Target{Area: live.AreaDefinitions, Type: connections.TargetType, ID: c.ID}, func(e live.Event) bool {
		raw, _ := json.Marshal(e)
		shown += string(raw)
		return true
	})
	if strings.Contains(shown, simplefinsim.Password) || strings.Contains(shown, code) {
		t.Fatalf("shown: %s", shown)
	}
	// What the service no longer takes is an auth error, and another code
	// mends it on the same connection
	sim.Status(403)
	if _, e := f.lines(args(), c.ID); e == nil || e.Code != connectors.CodeAuth {
		t.Fatalf("taken back: %v", e)
	}
	sim.Status(0)
	if _, err := oauth.Claim(args(), od, c.ID, sim.Token()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the lines read again", 3*time.Second, func() bool { _, e := f.lines(args(), c.ID); return e == nil })
	f.keep()
	f.ok("connection.delete", c.ID, map[string]any{})
	eventually(t, "its key forgotten", 5*time.Second, func() bool { return f.secrets.count() == 0 })
}
