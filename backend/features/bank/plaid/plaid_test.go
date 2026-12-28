package plaid_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/bank/contracttest"
	"github.com/SgtFlame/foundation/backend/features/bank/plaid"
	"github.com/SgtFlame/foundation/backend/features/bank/plaid/plaidsim"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
)

func ctx() adapter.Context {
	return adapter.Context{Context: context.Background(), Contract: bank.ContractRef, Args: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: 1}}}
}

const back = "https://axiom.test/callback?state=l1"

func impl(s *plaidsim.Simulator) adapter.Impl {
	return plaid.Impl(plaid.Options{BaseURL: s.Server.URL, HTTP: s.Server.Client()})
}

func conn(s *plaidsim.Simulator, token string) adapter.Connection {
	return adapter.Connection{ID: "c1", Type: plaid.TypeID, Tenant: 1, Settings: s.Settings(token)}
}

func signIn(t *testing.T, s *plaidsim.Simulator, token string) string {
	t.Helper()
	im := impl(s)
	url, session, err := im.Link.Start(ctx(), conn(s, token), back, "someone")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := im.Link.Finish(ctx(), conn(s, token), session); contracttest.Code(err) != connectors.CodeNotFound {
		t.Fatalf("before the person finished: %v", err)
	}
	if got := s.Finish(url); got != back {
		t.Fatal(got)
	}
	got, name, err := im.Link.Finish(ctx(), conn(s, token), session)
	if err != nil || name != plaidsim.Bank || got == "" {
		t.Fatal(name, err)
	}
	return got
}

func open(t *testing.T, s *plaidsim.Simulator, token string) contracttest.Caller {
	t.Helper()
	sess, err := impl(s).Open(ctx(), conn(s, token))
	if err != nil {
		t.Fatal(err)
	}
	return func(op string, args any) (json.RawMessage, error) {
		raw, _ := json.Marshal(args)
		return sess.Call(ctx(), op, raw)
	}
}

func TestContractSuite(t *testing.T) {
	s := plaidsim.New()
	defer s.Close()
	contracttest.CheckType(t, plaid.Type())
	contracttest.Run(t, open(t, s, signIn(t, s, "")), contracttest.World{Spend: s.Spend, Settle: s.Settle, Change: s.Change, Drop: s.Drop,
		SignedOut: func(on bool) {
			s.Fail(map[bool]string{true: "ITEM_LOGIN_REQUIRED"}[on])
		}})
}

func TestMetadata(t *testing.T) {
	if p := connectors.CheckType(plaid.Type(), func(ref string) (connectors.Contract, bool) { return bank.Contract(), ref == bank.ContractRef }); len(p) > 0 {
		t.Fatal(p)
	}
}

// TestSigningIn: signing in again renews the same sign-in, one that Plaid
// no longer has is made anew, removing it leaves nothing, and only
// transactions are ever asked for.
func TestSigningIn(t *testing.T) {
	s := plaidsim.New()
	defer s.Close()
	im := impl(s)
	if _, err := im.Open(ctx(), conn(s, "")); contracttest.Code(err) != connectors.CodeAuth {
		t.Fatalf("read before signing in: %v", err)
	}
	token := signIn(t, s, "")
	s.Fail("ITEM_LOGIN_REQUIRED")
	if again := signIn(t, s, token); again != token || s.Items() != 1 {
		t.Fatalf("signed in again: another sign-in, %d in all", s.Items())
	}
	for range 2 { // twice does no harm
		if err := im.Link.Unlink(ctx(), conn(s, token)); err != nil || s.Items() != 0 {
			t.Fatal(err, s.Items())
		}
	}
	if fresh := signIn(t, s, token); fresh == token || s.Items() != 1 {
		t.Fatal("a sign-in that is gone was not made anew")
	}
	if b := s.Bodies(); strings.Contains(b, plaidsim.Secret) || strings.Contains(b, `"auth"`) || !strings.Contains(b, `"days_requested":730`) {
		t.Fatal(b)
	}
	bad := conn(s, "")
	bad.Settings = json.RawMessage(`{"clientId":"x","secret":"y"}`)
	if _, _, err := im.Link.Start(ctx(), bad, back, "p"); contracttest.Code(err) != connectors.CodeAuth || !strings.Contains(err.Error(), "client ID") {
		t.Fatal(err)
	}
}

func TestMapping(t *testing.T) {
	s := plaidsim.New()
	defer s.Close()
	call := open(t, s, signIn(t, s, ""))
	raw, err := call("accounts.list", nil)
	if err != nil {
		t.Fatal(err)
	}
	var as bank.Accounts
	_ = json.Unmarshal(raw, &as)
	want := []bank.Account{
		{ID: "acc1", Name: "Plaid Checking …3344", Kind: bank.Checking, Digits: "0000", Currency: "USD", Balance: "110.10", Available: "100.00"},
		{ID: "acc2", Name: "Plaid Saving", Kind: bank.Savings, Digits: "1111", Currency: "USD", Balance: "210.00"},
		{ID: "acc3", Name: "Plaid Credit Card", Kind: bank.CreditCard, Digits: "3333", Currency: "USD", Balance: "-410.25"},
	}
	for i, w := range want {
		if as.Bank != plaidsim.Bank || as.Accounts[i] != w {
			t.Errorf("%+v\nnot %+v", as.Accounts[i], w)
		}
	}
	// Lines change under a run of pages: it begins again from where the run
	// began, and the reader ends with every line once.
	seen := map[string]bank.Line{}
	cursor, pages := "", 0
	for {
		raw, err := call("transactions.sync", map[string]any{"cursor": cursor})
		if err != nil {
			t.Fatal(err)
		}
		var p bank.Page
		_ = json.Unmarshal(raw, &p)
		for _, l := range p.Added {
			seen[l.ID] = l
		}
		if pages++; pages == 2 {
			s.Mutate()
		}
		if cursor = p.Cursor; !p.More {
			break
		}
	}
	if len(seen) != 15 || pages != 5 { // three, and the first two again
		t.Fatalf("%d lines in %d pages", len(seen), pages)
	}
	if l := seen["tx1"]; l.Amount != "-3.50" || l.Category != "Food and drink" || l.Merchant != "Someone" {
		t.Errorf("%+v", l)
	}
	if l := seen["tx15"]; l.Amount != "1500.00" || l.Category != "Income" || l.Merchant != "" {
		t.Errorf("%+v", l)
	}
	for code, want := range map[string]string{"ITEM_LOGIN_REQUIRED": connectors.CodeAuth, "PRODUCT_NOT_READY": connectors.CodeUnavailable} {
		s.Fail(code)
		_, err := call("transactions.sync", nil)
		if contracttest.Code(err) != want || strings.Contains(err.Error(), "it-123") {
			t.Errorf("%s: %v", code, err)
		}
	}
	s.Fail("")
	s.Throttle(true)
	if _, err := call("accounts.list", nil); contracttest.Code(err) != connectors.CodeRateLimited {
		t.Fatal(err)
	}
}
