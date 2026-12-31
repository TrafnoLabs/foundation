package connections_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/connectors/connectorstest"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth/oauthtest"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/samber/oops"
)

// registrations is the connectors.oauth section as configured.
type registrations struct{}

func (registrations) Resolved(features.ServiceArgs, string) (json.RawMessage, error) {
	reg := oauth.Registration{ClientID: oauthtest.ClientID, ClientSecret: oauthtest.ClientSecret, App: "axiom-test"}
	return json.Marshal(map[string]oauth.Registration{oauthtest.ProviderID: reg, oauthtest.ExchangeID: reg, oauthtest.UntickID: reg})
}

func codeOf(err error) string {
	if o, ok := oops.AsOops(err); ok {
		s, _ := o.Code().(string)
		return s
	}
	return ""
}

func oauthSetup(t *testing.T) (*fixture, *oauthtest.Server, oauth.Deps) {
	f := setup(t)
	prov := oauthtest.New(t)
	connectors.ContributeOAuthProvider(f.reg, "test", prov.Provider())
	connectors.ContributeOAuthProvider(f.reg, "test", prov.ExchangeProvider())
	connectors.ContributeOAuthProvider(f.reg, "test", prov.UntickProvider())
	connectors.ContributeBuiltins(f.reg, "test", nil, []connectors.Type{oauthtest.Type(connectorstest.ContractRef), oauthtest.ChoosingType(connectorstest.ContractRef), oauthtest.ExchangeType(connectorstest.ContractRef), oauthtest.UntickType(connectorstest.ContractRef)})
	oauth.ContributeSettings(f.reg)
	od := oauth.Deps{Connections: func() connections.Deps { return *f.live }, PublicBase: "http://axiom.test/"}
	f.live.Config, f.live.Extensions = registrations{}, f.reg
	f.live.Tokens = oauth.Tokens{Deps: od, Holder: "p1"}
	f.deps = *f.live
	return f, prov, od
}

// signIn runs a whole sign-in as user 1.
func signIn(t *testing.T, prov *oauthtest.Server, od oauth.Deps, id string) oauth.Done {
	t.Helper()
	u, err := oauth.Start(args(), od, id, "")
	if err != nil {
		t.Fatal(err)
	}
	_, q, err := prov.Consent(u)
	if err != nil {
		t.Fatal(err)
	}
	done, err := oauth.Finish(args(), od, q.Get("state"), q.Get("code"), "")
	if err != nil {
		t.Fatal(err)
	}
	return done
}

// An OAuth sign-in keeps its tokens as the connection's secret, shown only
// as set; its state is single use and the starter's alone; a refused PKCE
// verifier fails it; cx.resolve gives the access token, never the refresh
// token (forge 26a-1).
func TestOAuthSignIn(t *testing.T) {
	f, prov, od := oauthSetup(t)
	c := f.create(map[string]any{"type": "test.oauth", "name": "Ann's", "settings": map[string]any{"label": "a"}})
	u, err := oauth.Start(args(), od, c.ID, "/workbench?app=mail")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(u, "access_type=offline") || !strings.Contains(u, "scope=read") {
		t.Fatalf("authorize URL: %s", u)
	}
	redirect, q, err := prov.Consent(u)
	if err != nil {
		t.Fatal(err)
	}
	if redirect != "http://axiom.test"+oauth.CallbackPath {
		t.Fatalf("redirect: %s", redirect)
	}
	if _, err := oauth.Finish(user(2), od, q.Get("state"), q.Get("code"), ""); codeOf(err) != "oauth_state_other" {
		t.Fatalf("another person finished it: %v", err)
	}
	done, err := oauth.Finish(args(), od, q.Get("state"), q.Get("code"), "")
	if err != nil {
		t.Fatal(err)
	}
	if done.Account != "ann@example.com" || done.Return != "/workbench?app=mail" {
		t.Fatalf("done: %+v", done)
	}
	if _, err := oauth.Finish(args(), od, q.Get("state"), q.Get("code"), ""); codeOf(err) != "oauth_state_unknown" {
		t.Fatalf("a spent state: %v", err)
	}
	if _, err := oauth.Finish(args(), od, "0123456789abcdef", "x", ""); codeOf(err) != "oauth_state_unknown" {
		t.Fatalf("an unknown state: %v", err)
	}
	desc := f.query(args(), "connections.describe", map[string]any{"id": c.ID})
	eventually(t, "the account shown", 3*time.Second, func() bool { return strings.Contains(desc.json(), `"account":"ann@example.com"`) })
	if j := desc.json(); !strings.Contains(j, `"oauth":{"set":true}`) || !strings.Contains(j, `"title":"Test provider"`) || !strings.Contains(j, `"appPage":"https://example.com/apps/axiom-test/add"`) || strings.Contains(j, "at-") || strings.Contains(j, "rt-") {
		t.Fatalf("describe: %s", j)
	}
	conn, err := adapter.ResolveOverBus(context.Background(), f.srv.Conn(), 1, "test.oauth", c.ID)
	if err != nil {
		t.Fatal(err)
	}
	var s map[string]any
	_ = json.Unmarshal(conn.Settings, &s)
	if tok, _ := s["accessToken"].(string); !strings.HasPrefix(tok, "at-") || s["expiresAt"] == nil || s["oauth"] != nil || strings.Contains(string(conn.Settings), "rt-") {
		t.Fatalf("resolved settings: %s", conn.Settings)
	}
	// Where the person adds what the app may reach (forge 393e)
	if s["appPage"] != "https://example.com/apps/axiom-test/add" {
		t.Fatalf("the app's page: %s", conn.Settings)
	}
	// A refused verifier: the challenge the provider holds is another's
	u, _ = oauth.Start(args(), od, c.ID, "")
	_, q, _ = prov.Consent(strings.Replace(u, "code_challenge=", "code_challenge=x", 1))
	if _, err := oauth.Finish(args(), od, q.Get("state"), q.Get("code"), ""); codeOf(err) != "oauth_exchange_failed" {
		t.Fatalf("a refused verifier: %v", err)
	}
	// The person refusing on the provider's page
	u, _ = oauth.Start(args(), od, c.ID, "")
	_, q, _ = prov.Consent(u)
	if _, err := oauth.Finish(args(), od, q.Get("state"), "", "access_denied"); codeOf(err) != "oauth_denied" {
		t.Fatalf("refused: %v", err)
	}
	// Someone who may not manage it cannot start one
	if _, err := oauth.Start(user(2), od, c.ID, ""); err == nil {
		t.Fatal("another person started a sign-in on Ann's connection")
	}
}

// A sign-in whose person left a box unticked is refused at once, naming what
// was left out, and keeps nothing: the sign-in there was stays. One that says
// nothing of its scopes, or gives them all, is kept.
func TestOAuthUnticked(t *testing.T) {
	f, prov, od := oauthSetup(t)
	c := f.create(map[string]any{"type": "test.oauthUntick", "name": "Ann's", "settings": map[string]any{}})
	try := func(grants string) error {
		prov.Grants = grants
		u, err := oauth.Start(args(), od, c.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		_, q, _ := prov.Consent(u)
		done, err := oauth.Finish(args(), od, q.Get("state"), q.Get("code"), "")
		if done.Connection != c.ID {
			t.Fatalf("the form is not told which connection: %+v", done)
		}
		return err
	}
	err := try("openid read")
	if codeOf(err) != "oauth_scope_missing" || !strings.Contains(err.Error(), "Changes the test service") || strings.Contains(err.Error(), "Reads the test service") {
		t.Fatalf("a box left out: %v", err)
	}
	if cur, _, _ := connections.Get(context.Background(), f.p, 1, c.ID); cur.Account != "" || len(cur.Secrets) != 0 {
		t.Fatalf("it was kept: %+v", cur)
	}
	if err := try("write openid read"); err != nil {
		t.Fatalf("every box ticked: %v", err)
	}
	before, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
	if err := try("read"); codeOf(err) != "oauth_scope_missing" {
		t.Fatalf("a box left out the second time: %v", err)
	}
	if after, _, _ := connections.Get(context.Background(), f.p, 1, c.ID); after.Account == "" || after.Secrets["oauth"] != before.Secrets["oauth"] {
		t.Fatalf("the sign-in there was is gone: %+v", after)
	}
}

// A type whose connections choose their sign-in: one that chose none
// signs in with its password and cannot start OAuth; one that chose the
// provider asks for its choice's scopes, and describe names the provider
// only then (forge 26a-2).
func TestOAuthChoice(t *testing.T) {
	f, prov, od := oauthSetup(t)
	pw := f.create(map[string]any{"type": "test.oauthChoice", "name": "Password", "settings": map[string]any{"signIn": ""}})
	if _, err := oauth.Start(args(), od, pw.ID, ""); codeOf(err) != "oauth_not_chosen" {
		t.Fatalf("a password connection started OAuth: %v", err)
	}
	if j := f.query(args(), "connections.describe", map[string]any{"id": pw.ID}).json(); strings.Contains(j, `"title":"Test provider"`) {
		t.Fatalf("describe names a provider the connection did not choose: %s", j)
	}
	c := f.create(map[string]any{"type": "test.oauthChoice", "name": "OAuth", "settings": map[string]any{"signIn": "test"}})
	u, err := oauth.Start(args(), od, c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(u, "scope=write") {
		t.Fatalf("authorize URL: %s", u)
	}
	if done := signIn(t, prov, od, c.ID); done.Account != "ann@example.com" {
		t.Fatalf("done: %+v", done)
	}
	desc := f.query(args(), "connections.describe", map[string]any{"id": c.ID})
	eventually(t, "the provider shown", 3*time.Second, func() bool { return strings.Contains(desc.json(), `"title":"Test provider"`) })
}

// Two processes resolving an expiring token refresh it once and both get
// the new one; a refused refresh token marks the connection to sign in
// again, and a new sign-in clears it.
func TestOAuthRefresh(t *testing.T) {
	f, prov, od := oauthSetup(t)
	c := f.create(map[string]any{"type": "test.oauth", "name": "Ann's", "settings": map[string]any{}})
	prov.ExpiresIn = time.Minute // within RefreshBefore: stale at once
	signIn(t, prov, od, c.ID)
	prov.ExpiresIn, prov.Delay = time.Hour, 200*time.Millisecond
	cur, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
	var wg sync.WaitGroup
	got := make([]string, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d := *f.live
			d.Tokens = oauth.Tokens{Deps: od, Holder: []string{"p1", "p2"}[i]}
			raw, err := connections.Settings(context.Background(), d, 1, cur)
			var s map[string]any
			_ = json.Unmarshal(raw, &s)
			got[i], _ = s["accessToken"].(string)
			errs[i] = err
		}()
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || got[0] == "" || got[0] != got[1] {
		t.Fatalf("tokens %v, errors %v", got, errs)
	}
	if n := prov.Refreshes.Load(); n != 1 {
		t.Fatalf("refreshes: %d", n)
	}
	// Access withdrawn at the provider
	prov.Delay, prov.ExpiresIn = 0, time.Minute
	signIn(t, prov, od, c.ID)
	prov.Invalidate()
	prov.Refused = "bad_refresh_token" // the provider's own word for it (forge 393e)
	cur, _, _ = connections.Get(context.Background(), f.p, 1, c.ID)
	_, err := connections.Settings(context.Background(), *f.live, 1, cur)
	if e, ok := err.(*connectors.Error); !ok || e.Code != connectors.CodeAuth {
		t.Fatalf("an invalid grant: %v", err)
	}
	eventually(t, "the connection marked", 3*time.Second, func() bool {
		now, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
		return now.Status == connections.StatusError && now.LastError == connections.SignInAgain
	})
	prov.ExpiresIn = time.Hour
	signIn(t, prov, od, c.ID)
	now, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
	if now.Status != connections.StatusOK {
		t.Fatalf("after signing in again: %s %s", now.Status, now.LastError)
	}
}

// A provider without refresh tokens: the sign-in keeps a long-lived token
// traded for the one the code gave, and a token near its end is traded
// again (forge 66d-2).
func TestOAuthExchange(t *testing.T) {
	f, prov, od := oauthSetup(t)
	c := f.create(map[string]any{"type": "test.oauthExchange", "name": "Page", "settings": map[string]any{}})
	if done := signIn(t, prov, od, c.ID); done.Account != "ann@example.com" {
		t.Fatalf("done: %+v", done)
	}
	if n := prov.Exchanges.Load(); n != 1 {
		t.Fatalf("exchanges after sign-in: %d", n)
	}
	token := func() string {
		cur, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
		raw, err := connections.Settings(context.Background(), *f.live, 1, cur)
		if err != nil {
			t.Fatal(err)
		}
		var s map[string]any
		_ = json.Unmarshal(raw, &s)
		tok, _ := s["accessToken"].(string)
		return tok
	}
	if tok := token(); !strings.HasPrefix(tok, "long-") || prov.Exchanges.Load() != 1 {
		t.Fatalf("a fresh long-lived token %q was traded again (%d)", tok, prov.Exchanges.Load())
	}
	// A token within a week of its end is traded again
	prov.LongLife = 3 * 24 * time.Hour
	signIn(t, prov, od, c.ID)
	prov.LongLife = 0
	before := prov.Exchanges.Load()
	first := token()
	if prov.Exchanges.Load() != before+1 || !strings.HasPrefix(first, "long-") {
		t.Fatalf("a token near its end was not traded: %d exchanges, %q", prov.Exchanges.Load()-before, first)
	}
	if again := token(); again != first || prov.Exchanges.Load() != before+1 {
		t.Fatalf("the traded token was traded again: %q then %q", first, again)
	}
}

// A deleted OAuth connection's refresh token is revoked at its provider
// (forge 26a-1's leftover).
func TestDeletedConnectionRevokesItsSignIn(t *testing.T) {
	f, prov, od := oauthSetup(t)
	f.keep()
	c := f.create(map[string]any{"type": "test.oauth", "name": "Ann's", "settings": map[string]any{"label": "a"}})
	signIn(t, prov, od, c.ID)
	now, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
	tok, _, ok, err := connections.ReadTokens(context.Background(), f.deps, 1, now)
	if err != nil || !ok || tok.RefreshToken == "" {
		t.Fatalf("tokens: %+v %v %v", tok, ok, err)
	}
	f.ok("connection.delete", c.ID, map[string]any{})
	eventually(t, "the refresh token revoked", 10*time.Second, func() bool { return slices.Contains(prov.RevokedTokens(), tok.RefreshToken) })
}

// A hand-off sign-in (forge 66d-4a): started for a tenant connection on
// someone's behalf with a nonce, finished without a session only by the
// browser holding that nonce, its tokens kept as the tenant's service
// principal; a personal connection cannot be handed off.
func TestOAuthHandoff(t *testing.T) {
	f, prov, od := oauthSetup(t)
	ctx := context.Background()
	c := f.create(map[string]any{"type": "test.oauth", "name": "Client page", "owner": "tenant", "settings": map[string]any{"label": "a"}})
	mine := f.create(map[string]any{"type": "test.oauth", "name": "Mine", "settings": map[string]any{"label": "b"}})
	if _, err := oauth.StartHandoff(ctx, od, 1, mine.ID, "/r/x", "nonce-0123456789abcdef"); codeOf(err) != "oauth_handoff_owner" {
		t.Fatalf("a personal connection handed off: %v", err)
	}
	if _, err := oauth.StartHandoff(ctx, od, 1, c.ID, "/r/x", "short"); codeOf(err) != "invalid_args" {
		t.Fatalf("a short nonce: %v", err)
	}
	nonce := "nonce-0123456789abcdef"
	u, err := oauth.StartHandoff(ctx, od, 1, c.ID, "/r/tok", nonce)
	if err != nil {
		t.Fatal(err)
	}
	_, q, err := prov.Consent(u)
	if err != nil {
		t.Fatal(err)
	}
	key := q.Get("state")
	if tn, ok := oauth.HandoffTenant(key); !ok || tn != 1 {
		t.Fatalf("state %s names tenant %d", key, tn)
	}
	if _, err := oauth.Finish(args(), od, key, q.Get("code"), ""); codeOf(err) != "oauth_state_other" {
		t.Fatalf("a person finished a hand-off: %v", err)
	}
	if _, err := oauth.FinishHandoff(ctx, od, key, q.Get("code"), "", "another-browser-nonce"); codeOf(err) != "oauth_state_other" {
		t.Fatalf("another browser finished it: %v", err)
	}
	// The wrong browser spent nothing: the state is still there
	done, err := oauth.FinishHandoff(ctx, od, key, q.Get("code"), "", nonce)
	if err != nil {
		t.Fatal(err)
	}
	if done.Connection != c.ID || done.Account != "ann@example.com" || done.Return != "/r/tok" {
		t.Fatalf("done: %+v", done)
	}
	if _, err := oauth.FinishHandoff(ctx, od, key, q.Get("code"), "", nonce); codeOf(err) != "oauth_state_unknown" {
		t.Fatalf("a spent hand-off: %v", err)
	}
	got, ok, err := connections.Get(ctx, f.live.Projections, 1, c.ID)
	if err != nil || !ok || got.Secrets[connections.OAuthSecret] == "" || got.Account != "ann@example.com" {
		t.Fatalf("the connection after the hand-off: %+v %v", got, err)
	}
	// A person's state is never taken for a hand-off
	u, _ = oauth.Start(args(), od, c.ID, "")
	_, q, _ = prov.Consent(u)
	if _, err := oauth.FinishHandoff(ctx, od, q.Get("state"), q.Get("code"), "", nonce); codeOf(err) != "oauth_state_unknown" {
		t.Fatalf("a person's state finished as a hand-off: %v", err)
	}
}

// The page that says how to register with a provider is read where one signs
// in; a provider without one, or a server without the page, gives none
// (forge 099-102).
func TestSignInGuide(t *testing.T) {
	f := setup(t)
	f.live.Extensions = f.reg
	f.deps = *f.live
	guided := connectors.OAuthProvider{ID: "guided", Title: "Guided", Guide: "administration/guided"}
	connectors.ContributeOAuthProvider(f.reg, "test", guided)
	connectors.ContributeOAuthProvider(f.reg, "test", connectors.OAuthProvider{ID: "plain", Title: "Plain"})
	read := func(provider string) string {
		return f.query(args(), "connectors.signInGuide", map[string]any{"provider": provider}).json()
	}
	if j := read("guided"); j != `{"guide":null}` {
		t.Fatalf("a guide with nothing to read it: %s", j)
	}
	connectors.GuideReaders.Register(f.reg, connectors.SignInGuides{Descriptor: extensions.Descriptor{ID: "test"},
		Read: func(_ features.ServiceArgs, page string) (connectors.SignInGuide, bool) {
			return connectors.SignInGuide{Title: "Sign in", Text: page}, page == "administration/guided"
		}})
	if j := read("guided"); j != `{"guide":{"text":"administration/guided","title":"Sign in"}}` {
		t.Fatalf("the guide: %s", j)
	}
	if j := read("plain") + read("nobody"); j != `{"guide":null}{"guide":null}` {
		t.Fatalf("no guide: %s", j)
	}
}
