package simplefin_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/bank/contracttest"
	"github.com/SgtFlame/foundation/backend/features/bank/simplefin"
	"github.com/SgtFlame/foundation/backend/features/bank/simplefin/simplefinsim"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
)

// world is the simulator, a clock, and the type reading it.
type world struct {
	*simplefinsim.Simulator
	t     *testing.T
	today time.Time
	im    adapter.Impl
	sess  adapter.Session
	lines map[string]bank.Line
	at    string // the cursor
}

func ctx() adapter.Context {
	return adapter.Context{Context: context.Background(), Contract: bank.ContractRef, Args: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: 1}}}
}

func start(t *testing.T) *world {
	w := &world{t: t, today: time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC), lines: map[string]bank.Line{}}
	w.Simulator = simplefinsim.New(w.today)
	t.Cleanup(w.Close)
	w.im = simplefin.Impl(simplefin.Options{Host: w.Host(), HTTP: w.Server.Client(), Now: func() time.Time { return w.today }})
	return w
}

func (w *world) open() *world {
	w.t.Helper()
	token, name, err := w.im.Claim(ctx(), adapter.Connection{}, w.Token())
	if err != nil || name != simplefinsim.Bank {
		w.t.Fatal(name, err)
	}
	raw, _ := json.Marshal(map[string]string{"accessToken": token})
	if w.sess, err = w.im.Open(ctx(), adapter.Connection{ID: "c1", Settings: raw}); err != nil {
		w.t.Fatal(err)
	}
	return w
}

func (w *world) call(op string, args any) (json.RawMessage, error) {
	raw, _ := json.Marshal(args)
	return w.sess.Call(ctx(), op, raw)
}

func (w *world) accounts() (as bank.Accounts) {
	w.t.Helper()
	raw, err := w.call("accounts.list", nil)
	if err != nil {
		w.t.Fatal(err)
	}
	_ = json.Unmarshal(raw, &as)
	return as
}

// read reads to the end, holding what is given as a reader does, and gives
// the pages.
func (w *world) read() (pages []bank.Page) {
	w.t.Helper()
	for {
		raw, err := w.call("transactions.sync", map[string]any{"cursor": w.at})
		if err != nil {
			w.t.Fatal(err)
		}
		var p bank.Page
		_ = json.Unmarshal(raw, &p)
		for _, l := range append(p.Added, p.Changed...) {
			w.lines[l.ID] = l
		}
		for _, id := range p.Removed {
			delete(w.lines, id)
		}
		w.at, pages = p.Cursor, append(pages, p)
		if !p.More {
			return pages
		}
	}
}

func (w *world) nothing(what string) {
	w.t.Helper()
	for _, p := range w.read() {
		if len(p.Added)+len(p.Changed)+len(p.Removed) > 0 {
			w.t.Fatalf("%s: %+v", what, p)
		}
	}
}

func TestContractSuite(t *testing.T) {
	w := start(t).open()
	id := func(id string) string { return "ACT-1/" + id }
	of := func(id string) string { return strings.TrimPrefix(id, "ACT-1/") }
	contracttest.CheckType(t, simplefin.Type())
	contracttest.Run(t, w.call, contracttest.World{
		Spend: func(amount, description string, pending bool) string {
			l := simplefinsim.Line{Account: "ACT-1", Amount: "-" + amount, Description: description, Posted: w.today.Add(-time.Hour), Pending: pending}
			return id(w.Add(l))
		},
		Settle: func(line, amount string) {
			w.Set(of(line), func(l *simplefinsim.Line) {
				l.Amount, l.Pending, l.ID = "-"+amount, false, l.ID+"-settled"
			})
		},
		Change: func(line, amount string) {
			w.Set(of(line), func(l *simplefinsim.Line) { l.Amount = "-" + amount })
		},
		Drop:      func(line string) { w.Drop(of(line)) },
		SignedOut: func(on bool) { w.Status(map[bool]int{true: 403}[on]) },
	})
}

func TestMetadata(t *testing.T) {
	if p := connectors.CheckType(simplefin.Type(), func(ref string) (connectors.Contract, bool) { return bank.Contract(), ref == bank.ContractRef }); len(p) > 0 {
		t.Fatal(p)
	}
}

// TestSetupToken: it works once and the second time says what to do, only
// the Bridge is ever asked, and what it gives is in no error.
func TestSetupToken(t *testing.T) {
	w := start(t)
	code := w.Token()
	access, _, err := w.im.Claim(ctx(), adapter.Connection{}, "  "+code[:20]+"\n"+code[20:]+" ") // as it comes out of a mail
	if err != nil || !strings.Contains(access, simplefinsim.Password) {
		t.Fatal(err)
	}
	if _, _, err := w.im.Claim(ctx(), adapter.Connection{}, code); contracttest.Code(err) != connectors.CodeInvalid || !strings.Contains(err.Error(), "used before") || !strings.Contains(err.Error(), "somebody else") {
		t.Fatalf("used twice: %v", err)
	}
	// Reading fails right after: the token is spent, so what it gave is kept
	w.Status(500)
	if access, name, err := w.im.Claim(ctx(), adapter.Connection{}, w.Token()); err != nil || access == "" || name != "SimpleFIN" {
		t.Fatal(name, err)
	}
	w.Status(0)
	real := simplefin.Impl(simplefin.Options{HTTP: w.Server.Client()})
	for _, at := range []string{"nothing", "http://bridge.simplefin.org/x", "https://simplefin.org.evil.test/x", "https://evilsimplefin.org/x", "https://127.0.0.1/x", "https://bridge.simplefin.org:8443/x", w.Server.URL + "/simplefin/claim/CODE9", "file:///etc/passwd"} {
		if _, _, err := real.Claim(ctx(), adapter.Connection{}, base64.StdEncoding.EncodeToString([]byte(at))); contracttest.Code(err) != connectors.CodeInvalid || !strings.Contains(err.Error(), "not a setup token") {
			t.Errorf("%s: %v", at, err)
		}
	}
	if _, err := real.Open(ctx(), adapter.Connection{Settings: json.RawMessage(`{"accessToken":"` + access + `"}`)}); contracttest.Code(err) != connectors.CodeAuth || strings.Contains(err.Error(), simplefinsim.Password) {
		t.Fatalf("another host's address: %v", err)
	}
	w.open()
	w.Server.CloseClientConnections()
	w.Server.Close()
	for _, op := range []string{"check", "transactions.sync"} {
		_, err := w.call(op, map[string]any{})
		if contracttest.Code(err) != connectors.CodeUnavailable || strings.Contains(err.Error(), "user-") || strings.Contains(err.Error(), simplefinsim.Password) || strings.Contains(err.Error(), "/simplefin") {
			t.Fatalf("the address in an error: %v", err)
		}
	}
}

func TestAccounts(t *testing.T) {
	w := start(t).open()
	w.Two()
	as := w.accounts()
	at := w.today.Format(time.RFC3339)
	want := []bank.Account{
		{ID: "ACT-1", Name: simplefinsim.Bank + ": Everyday Checking", Kind: bank.Checking, Digits: "4821", Currency: "USD", Balance: "1250.40", Available: "1200.00", At: at},
		{ID: "ACT-2", Name: simplefinsim.Bank + ": Online Savings", Kind: bank.Savings, Currency: "USD", Balance: "9000.00", At: at},
		{ID: "ACT-3", Name: simplefinsim.Other + ": Rewards Visa", Kind: bank.CreditCard, Digits: "2222", Currency: "USD", Balance: "-410.25", At: at},
	}
	if !slices.Equal(as.Accounts, want) || as.Bank != simplefinsim.Bank+", "+simplefinsim.Other || len(as.Notes) > 0 {
		t.Fatalf("%+v", as)
	}
	for status, code := range map[int]string{402: connectors.CodeUnavailable, 403: connectors.CodeAuth, 429: connectors.CodeRateLimited, 500: connectors.CodeUnavailable} {
		w.Status(status)
		if _, err := w.call("check", nil); contracttest.Code(err) != code || status == 402 && !strings.Contains(err.Error(), "payment") {
			t.Errorf("%d: %v", status, err)
		}
	}
	w.Status(0)
	w.Says(map[string]any{"code": "gen.auth", "msg": "No"})
	if _, err := w.call("check", nil); contracttest.Code(err) != connectors.CodeAuth {
		t.Fatal(err)
	}
}

// TestFirstRead goes a year back, 90 days at a time, gives each line once,
// and a read a day after asks once.
func TestFirstRead(t *testing.T) {
	w := start(t).open()
	before := len(w.Requests())
	pages := w.read()
	if len(w.lines) != 13 || len(pages) != simplefin.Windows || len(w.Requests())-before != simplefin.Windows {
		t.Fatalf("%d lines in %d pages of %d requests", len(w.lines), len(pages), len(w.Requests())-before)
	}
	n := 0
	for _, p := range pages {
		n += len(p.Added)
	}
	if n != 13 {
		t.Fatalf("%d given", n)
	}
	w.today = w.today.AddDate(0, 0, 1)
	w.Clock(w.today)
	before = len(w.Requests())
	w.nothing("the next day")
	if n := len(w.Requests()) - before; n != 1 {
		t.Fatalf("%d requests", n)
	}
	// Months later the days in between are read back over, and what is too
	// old to be asked for is not taken for gone
	w.today = w.today.AddDate(0, 0, 150)
	w.Clock(w.today)
	w.Add(simplefinsim.Line{Account: "ACT-1", Amount: "-7", Description: "IN BETWEEN", Posted: w.today.AddDate(0, 0, -120)})
	w.read()
	if len(w.lines) != 14 {
		t.Fatalf("%d lines", len(w.lines))
	}
	w.nothing("and again")
}

// TestManyLines: more than a page holds comes in pages from one request.
func TestManyLines(t *testing.T) {
	w := start(t).open()
	w.read()
	for i := range 450 {
		w.Add(simplefinsim.Line{Account: "ACT-2", Amount: fmt.Sprintf("-%d", i+1), Description: "MANY", Posted: w.today.Add(-time.Duration(i) * time.Hour)})
	}
	before := len(w.Requests())
	pages := w.read()
	if len(pages) != 3 || len(pages[0].Added) != simplefin.PageSize || len(w.lines) != 463 || len(w.Requests())-before != 1 {
		t.Fatalf("%d lines in %d pages of %d requests", len(w.lines), len(pages), len(w.Requests())-before)
	}
	if n := len(w.at); n > 12<<10 {
		t.Errorf("a cursor of %d bytes", n)
	}
	w.nothing("again")
	for i := range 100 {
		w.Drop(fmt.Sprintf("TRN-%d", 15+i))
	}
	if w.read(); len(w.lines) != 363 {
		t.Fatalf("%d lines", len(w.lines))
	}
}

// TestPending: one that keeps its id settles where it stands, one that
// gets another names the one before, and only one said alike does.
func TestPending(t *testing.T) {
	w := start(t).open()
	w.read()
	p := func(amount, what string) string {
		return w.Add(simplefinsim.Line{Account: "ACT-1", Amount: amount, Description: what, Pending: true})
	}
	same, pump, tip := p("-10", "SAME ID"), p("-1.00", "FUEL 0042"), p("-20", "DINER")
	w.read()
	if l := w.lines["ACT-1/"+same]; !l.Pending || l.Day != "2027-01-20" {
		t.Fatalf("%+v", l)
	}
	w.today = w.today.AddDate(0, 0, 2)
	w.Clock(w.today)
	w.nothing("still pending: its day stays the one it was first seen on")
	w.Set(same, func(l *simplefinsim.Line) { l.Pending, l.Posted = false, w.today.Add(-time.Hour) })
	w.Drop(pump)
	w.Drop(tip)
	fuel := w.Add(simplefinsim.Line{Account: "ACT-1", Amount: "-52.18", Description: "FUEL 0042 AUSTIN", Posted: w.today.Add(-time.Hour)})
	other := w.Add(simplefinsim.Line{Account: "ACT-1", Amount: "-20", Description: "BOOKSHOP", Posted: w.today.Add(-time.Hour)})
	pages := w.read()
	if l := w.lines["ACT-1/"+same]; l.Pending || l.Day != "2027-01-22" || len(pages[0].Changed) != 1 {
		t.Fatalf("%+v %+v", l, pages)
	}
	if l := w.lines["ACT-1/"+fuel]; l.Settles != "ACT-1/"+pump {
		t.Fatalf("%+v", l)
	}
	if l := w.lines["ACT-1/"+other]; l.Settles != "" || w.lines["ACT-1/"+tip].ID != "" {
		t.Fatalf("%+v", l)
	}
	w.nothing("settled")
}

// TestOneBankInTrouble: a bank that wants its person again is said in
// words, while the other is read and nothing of the first is lost.
func TestOneBankInTrouble(t *testing.T) {
	w := start(t).open()
	w.Two()
	w.read()
	had := len(w.lines)
	w.Says(map[string]any{"code": "con.auth", "msg": "Reauthentication\x00 needed.\n Key " + simplefinsim.Password, "conn_id": "CON-1"}, map[string]any{"code": "gen.api", "msg": "for the developer"})
	w.Silent("ACT-1", true)
	card := w.Add(simplefinsim.Line{Account: "ACT-3", Amount: "-5", Description: "ON THE CARD", Posted: w.today.Add(-time.Hour)})
	as := w.accounts()
	if want := simplefinsim.Bank + ": Reauthentication needed. Key …. Sign in to this bank again at SimpleFIN: nothing needs to be changed here."; !slices.Equal(as.Notes, []string{want}) {
		t.Fatalf("%q", as.Notes)
	}
	w.read()
	if len(w.lines) != had+1 || w.lines["ACT-3/"+card].Amount != "-5.00" {
		t.Fatalf("%d lines, not %d", len(w.lines), had+1)
	}
	w.Says()
	w.nothing("an account that is silent without a word")
	w.Silent("ACT-1", false)
	w.nothing("back again")
}
