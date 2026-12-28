// Package banktest is the Bank test server (forge 83b-1): a builtin
// connector type, banktest.bank, implementing bank.accounts@1 over a
// pretend bank in memory, scripted through its own contract
// banktest.control@1 (payments posted, changed, settled and dropped, the
// person asked to sign in again, calls failing), so that a budget is built
// and tested without anybody's real bank. Connections naming the same bank
// share it.
//
// A connection signs in with a link as a real one does (connection.signIn),
// on a page that is ours: it goes straight back.
//
// Its state lives in the process that serves the type: give it one adapter
// instance.
package banktest

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The test server's type and control contract.
const (
	TypeID     = "banktest.bank"
	ControlID  = "banktest.control"
	ControlRef = "banktest.control@1"
)

// PageSize is how many lines or changes a read gives at once.
const PageSize = 50

const settings = `{"type":"object","properties":{
  "bank":{"type":"string","title":"Bank","description":"The pretend bank's name; connections naming the same one share its accounts. First Test Bank when left empty"},
  "key":{"type":"secret","title":"Key","description":"Any word: it stands for the key a real service gives"}},"required":["key"]}`

// Type is the test server's connector type.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{bank.ContractRef, ControlRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(settings), Group: bank.Group,
		Link: &connectors.Link{Title: "the test bank", Note: "The test bank signs you in without asking anything."},
		Meta: connectors.Meta{Title: "Bank test server", Description: "A pretend bank in memory: implements bank.accounts@1 (accounts with balances, and lines read from a cursor) over a few made-up accounts, and lets tests post, change, settle and drop payments, ask the person to sign in again or fail calls through banktest.control@1. For tests and trying a budget by hand; no real money is anywhere near it.", Tags: []string{"bank", "budget", "test"}},
	}
}

func obj(props string, required ...string) json.RawMessage {
	r := ""
	if len(required) > 0 {
		b, _ := json.Marshal(required)
		r = `,"required":` + string(b)
	}
	return json.RawMessage(`{"type":"object","properties":{` + props + `}` + r + `}`)
}

// ControlContract is banktest.control@1.
func ControlContract() connectors.Contract {
	ok := obj(`"ok":{"type":"boolean","description":"Always true"}`, "ok")
	id := obj(`"id":{"type":"string","description":"The line's id"}`, "id")
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	invalid := []string{connectors.CodeInvalid, connectors.CodeNotFound}
	return connectors.Contract{
		ID: ControlID, Version: 1,
		Meta: connectors.Meta{Title: "Bank test server control", Description: "Makes the Bank test server act like a real bank: payments and deposits posted, changed, settled for another amount and dropped, the person asked to sign in again, calls failing; and shows its accounts and lines. For tests only.", Tags: []string{"bank", "test"}},
		Operations: []connectors.Operation{
			{
				ID: "post", Title: "Post a line", Description: "Money goes out of an account (an amount below zero) or comes in (above zero).", Effect: connectors.EffectWrite,
				Args: obj(`"account":{"type":"string","description":"The account's id; the first when left out"},
  "amount":{"type":"string","description":"Below zero for a payment, above for a deposit"},
  "description":{"type":"string","description":"What the bank says it is"},
  "merchant":{"type":"string","description":"Who was paid"},
  "category":{"type":"string","description":"What it is taken for"},
  "day":{"type":"string","description":"YYYY-MM-DD; today when left out"},
  "pending":{"type":"boolean","description":"Not settled yet"}`, "amount", "description"),
				Result: id, Examples: []connectors.Example{{Args: raw(`{"amount":"-42.10","description":"CORNER GROCERY 114"}`), Result: raw(`{"id":"t9"}`)}}, Errors: invalid,
			},
			{
				ID: "change", Title: "Change a line", Description: "The bank corrects a line's amount or description.", Effect: connectors.EffectWrite,
				Args: obj(`"id":{"type":"string","description":"The line's id"},
  "amount":{"type":"string","description":"The new amount"},
  "description":{"type":"string","description":"The new description"}`, "id"),
				Result: ok, Examples: []connectors.Example{{Args: raw(`{"id":"t9","amount":"-43.10"}`), Result: raw(`{"ok":true}`)}}, Errors: invalid,
			},
			{
				ID: "settle", Title: "Settle a pending line", Description: "A pending line settles: it goes, and a new line that names it takes its place, for another amount when one is given.", Effect: connectors.EffectWrite,
				Args: obj(`"id":{"type":"string","description":"The pending line's id"},
  "amount":{"type":"string","description":"The settled amount; the same when left out"}`, "id"),
				Result: id, Examples: []connectors.Example{{Args: raw(`{"id":"t9","amount":"-51.00"}`), Result: raw(`{"id":"t10"}`)}}, Errors: invalid,
			},
			{
				ID: "drop", Title: "Drop a line", Description: "A line goes and nothing takes its place.", Effect: connectors.EffectWrite,
				Args:   obj(`"id":{"type":"string","description":"The line's id"}`, "id"),
				Result: ok, Examples: []connectors.Example{{Args: raw(`{"id":"t9"}`), Result: raw(`{"ok":true}`)}}, Errors: invalid,
			},
			{
				ID: "signOut", Title: "Ask to sign in again", Description: "The bank stops letting the service read until the person signs in again, or, with on false, lets it again.", Effect: connectors.EffectWrite,
				Args:   obj(`"on":{"type":"boolean","description":"Whether it asks; true when left out"}`),
				Result: ok, Examples: []connectors.Example{{Args: raw(`{}`), Result: raw(`{"ok":true}`)}},
			},
			{
				ID: "prepare", Title: "Be preparing", Description: "The service says that it still fetches what came before, as it does just after a sign-in, until on is false.", Effect: connectors.EffectWrite,
				Args:   obj(`"on":{"type":"boolean","description":"Whether it is; true when left out"}`),
				Result: ok, Examples: []connectors.Example{{Args: raw(`{}`), Result: raw(`{"ok":true}`)}},
			},
			{
				ID: "say", Title: "Say something", Description: "The service says something its person should know, beside the accounts, while everything is still read: a real one does when one of several banks wants them again. An empty text ends it.", Effect: connectors.EffectWrite,
				Args:   obj(`"text":{"type":"string","description":"What it says"}`),
				Result: ok, Examples: []connectors.Example{{Args: raw(`{"text":"First Test Bank: sign in again."}`), Result: raw(`{"ok":true}`)}},
			},
			{
				ID: "forget", Title: "Forget the cursors", Description: "Every cursor given so far is refused from now on, as a real service does with one that is a year old.", Effect: connectors.EffectWrite,
				Args: obj(``), Result: ok, Examples: []connectors.Example{{Args: raw(`{}`), Result: raw(`{"ok":true}`)}},
			},
			{
				ID: "fail", Title: "Fail the next calls", Description: "Makes the next times calls of a bank.accounts operation fail with the error kind given.", Effect: connectors.EffectWrite,
				Args: obj(`"operation":{"type":"string","description":"The operation, such as transactions.sync"},
  "times":{"type":"integer","minimum":1,"description":"How many calls fail; once when left out"},
  "kind":{"type":"string","enum":["auth","notFound","conflict","invalid","rateLimited","unavailable","notSupported"],"description":"The error code; unavailable when left out"}`, "operation"),
				Result: ok, Examples: []connectors.Example{{Args: raw(`{"operation":"transactions.sync","times":2}`), Result: raw(`{"ok":true}`)}}, Errors: invalid,
			},
			{
				ID: "state", Title: "Show the state", Description: "The bank's accounts and lines, whether it asks its person to sign in again, how many sign-ins it holds and how often it was read.", Effect: connectors.EffectRead,
				Args: obj(``),
				Result: obj(`"bank":{"type":"string","description":"Its name"},
  "accounts":{"type":"array","description":"Its accounts","items":`+bank.AccountSchema+`},
  "lines":{"type":"array","description":"Its lines, oldest first","items":`+bank.LineSchema+`},
  "signedOut":{"type":"boolean","description":"Whether it asks its person to sign in again"},
  "signIns":{"type":"integer","description":"How many sign-ins it holds and was not told to forget"},
  "reads":{"type":"integer","description":"How many times its lines were read"}`, "bank", "accounts", "lines", "signedOut", "signIns", "reads"),
				Examples: []connectors.Example{{Args: raw(`{}`), Result: raw(`{"bank":"First Test Bank","accounts":[],"lines":[],"signedOut":false,"signIns":1,"reads":0}`)}},
			},
		},
	}
}

// Contribute registers the test server's type and control contract.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, TypeID, []connectors.Contract{ControlContract()}, []connectors.Type{Type()})
}

// Server holds every pretend bank in this process.
type Server struct {
	mu    sync.Mutex
	banks map[string]*pretend
	// Now is the clock, for tests.
	Now func() time.Time
}

// New makes an empty test server.
func New() *Server { return &Server{banks: map[string]*pretend{}, Now: time.Now} }

// Default is the test server the builtin adapter serves.
var Default = New()

type fault struct {
	kind  string
	times int
}

// event is one change of the bank's lines, in order.
type event struct {
	op   string // added, changed or removed
	line bank.Line
}

type pretend struct {
	name      string
	accounts  []bank.Account
	lines     []bank.Line
	events    []event
	epoch     int // raised by forget
	n         int
	tokens    map[string]bool
	signedOut bool
	says      []string
	preparing bool
	reads     int
	faults    map[string]*fault
}

func (b *pretend) add(l bank.Line) bank.Line {
	b.n++
	l.ID = "t" + strconv.Itoa(b.n)
	if l.Currency == "" {
		l.Currency = "USD"
	}
	b.lines = append(b.lines, l)
	b.events = append(b.events, event{"added", l})
	return l
}

func (b *pretend) find(id string) int {
	return slices.IndexFunc(b.lines, func(l bank.Line) bool { return l.ID == id })
}

func (b *pretend) remove(i int) {
	b.events = append(b.events, event{"removed", b.lines[i]})
	b.lines = slices.Delete(b.lines, i, i+1)
}

// move changes an account's balance by what a line does to it.
func (b *pretend) move(account, amount string, back bool) {
	i := slices.IndexFunc(b.accounts, func(a bank.Account) bool { return a.ID == account })
	have, err := decimal.Parse(b.accounts[max(i, 0)].Balance)
	by, err2 := decimal.Parse(amount)
	if i < 0 || err != nil || err2 != nil {
		return
	}
	if back {
		by.Neg(by)
	}
	b.accounts[i].Balance = decimal.String(have.Add(have, by), 2)
}

// seed is what every pretend bank starts with: a few weeks of a made-up
// person's money up to today.
func seed(b *pretend, now time.Time) {
	at := now.UTC().Format(time.RFC3339)
	b.accounts = []bank.Account{
		{ID: "a1", Name: "Everyday", Kind: bank.Checking, Digits: "4821", Currency: "USD", Balance: "2310.42", Available: "2280.42", At: at},
		{ID: "a2", Name: "Rainy day", Kind: bank.Savings, Digits: "7730", Currency: "USD", Balance: "5400.00", At: at},
	}
	day := func(ago int) string { return now.AddDate(0, 0, -ago).Format(time.DateOnly) }
	for _, l := range []struct {
		ago                         int
		amount, text, who, category string
		pending                     bool
	}{
		{33, "1480.00", "MAPLE STREET STUDIO PAYROLL", "Maple Street Studio", "Income", false},
		{31, "-1150.00", "ELM COURT APARTMENTS RENT", "Elm Court Apartments", "Rent", false},
		{27, "-86.35", "CORNER GROCERY 114", "Corner Grocery", "Food and drink", false},
		{24, "-61.20", "CITY POWER AND LIGHT", "City Power and Light", "Utilities", false},
		{19, "1406.00", "MAPLE STREET STUDIO PAYROLL", "Maple Street Studio", "Income", false},
		{16, "-93.77", "CORNER GROCERY 114", "Corner Grocery", "Food and drink", false},
		{12, "-15.99", "FILMHOUSE MONTHLY", "Filmhouse", "Entertainment", false},
		{9, "-38.60", "HARBOR FUEL 7", "Harbor Fuel", "Transportation", false},
		{5, "1480.00", "MAPLE STREET STUDIO PAYROLL", "Maple Street Studio", "Income", false},
		{4, "-102.14", "CORNER GROCERY 114", "Corner Grocery", "Food and drink", false},
		{1, "-30.00", "HARBOR FUEL 7", "Harbor Fuel", "Transportation", true},
	} {
		b.add(bank.Line{Account: "a1", Day: day(l.ago), Amount: l.amount, Description: l.text, Merchant: l.who, Category: l.category, Pending: l.pending})
	}
}

func (s *Server) bank(tenant uint64, name string) *pretend {
	if name == "" {
		name = "First Test Bank"
	}
	k := fmt.Sprintf("%d/%s", tenant, name)
	b := s.banks[k]
	if b == nil {
		b = &pretend{name: name, tokens: map[string]bool{}, faults: map[string]*fault{}}
		seed(b, s.Now())
		s.banks[k] = b
	}
	return b
}

type config struct{ Bank, Key, AccessToken string }

func (s *Server) of(ctx adapter.Context, conn adapter.Connection) (*pretend, config) {
	var st config
	_ = json.Unmarshal(conn.Settings, &st)
	return s.bank(ctx.Tenant(), st.Bank), st
}

func errf(code, format string, args ...any) error { return connectors.Errorf(code, format, args...) }

// Impl is the adapter implementation of the test server's type.
func (s *Server) Impl() adapter.Impl {
	return adapter.Impl{Type: TypeID, Link: linker{s}, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		b, st := s.of(ctx, conn)
		return &session{s: s, b: b, token: st.AccessToken}, nil
	}}
}

// linker signs a person in to the pretend bank at once.
type linker struct{ s *Server }

func (l linker) Start(ctx adapter.Context, conn adapter.Connection, back, person string) (string, json.RawMessage, error) {
	l.s.mu.Lock()
	defer l.s.mu.Unlock()
	if _, st := l.s.of(ctx, conn); st.Key == "wrong" {
		return "", nil, errf(connectors.CodeAuth, "the test bank refused the key")
	}
	raw, _ := json.Marshal(map[string]string{"person": person})
	return back, raw, nil
}

func (l linker) Finish(ctx adapter.Context, conn adapter.Connection, session json.RawMessage) (string, string, error) {
	l.s.mu.Lock()
	defer l.s.mu.Unlock()
	b, st := l.s.of(ctx, conn)
	if f := b.fault("finish"); f != nil {
		return "", "", f
	}
	b.signedOut = false
	token := st.AccessToken
	if !b.tokens[token] {
		b.n++
		token = "bank-token-" + strconv.Itoa(b.n)
		b.tokens[token] = true
	}
	return token, b.name, nil
}

func (l linker) Unlink(ctx adapter.Context, conn adapter.Connection) error {
	l.s.mu.Lock()
	defer l.s.mu.Unlock()
	b, st := l.s.of(ctx, conn)
	delete(b.tokens, st.AccessToken)
	return nil
}

// Options are adapter options serving only the test server, for tests.
func (s *Server) Options(name string) adapter.Options {
	return adapter.Options{Name: name, Types: []connectors.Type{Type()}, Contracts: []connectors.Contract{bank.Contract(), ControlContract()}, Impls: []adapter.Impl{s.Impl()}}
}

type session struct {
	s     *Server
	b     *pretend
	token string
}

func (x *session) Close() error { return nil }

func (b *pretend) fault(op string) error {
	f := b.faults[op]
	if f == nil {
		return nil
	}
	if f.times--; f.times <= 0 {
		delete(b.faults, op)
	}
	return errf(f.kind, "the test bank failed %s as asked", op)
}

func (x *session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()
	if ctx.Contract == ControlRef {
		return x.control(op, args)
	}
	if err := x.b.fault(op); err != nil {
		return nil, err
	}
	if !x.b.tokens[x.token] || x.b.signedOut {
		return nil, errf(connectors.CodeAuth, "the test bank asks you to sign in again")
	}
	switch op {
	case "check":
		return json.RawMessage(`{"ok":true}`), nil
	case "accounts.list":
		return json.Marshal(bank.Accounts{Bank: x.b.name, Accounts: x.b.accounts, Notes: x.b.says})
	case "transactions.sync":
		var in struct{ Cursor string }
		_ = json.Unmarshal(args, &in)
		return x.b.sync(in.Cursor)
	}
	return nil, errf(connectors.CodeNotSupported, "the test bank has no operation %s", op)
}

// sync gives a page. A cursor is <epoch>.<kind>.<at>.<end>: kind l walks
// the lines there were at the first read, up to the changes at end, and
// kind e the changes since.
func (b *pretend) sync(cursor string) (json.RawMessage, error) {
	b.reads++
	p := bank.Page{Added: []bank.Line{}, Changed: []bank.Line{}, Removed: []string{}, Preparing: b.preparing}
	kind, at, end := "l", 0, len(b.events)
	if cursor != "" {
		parts := strings.Split(cursor, ".")
		if len(parts) != 4 || parts[0] != strconv.Itoa(b.epoch) {
			return nil, errf(connectors.CodeInvalid, "the test bank does not know that cursor")
		}
		kind = parts[1]
		at, _ = strconv.Atoi(parts[2])
		end, _ = strconv.Atoi(parts[3])
	}
	if kind == "l" {
		to := min(at+PageSize, len(b.lines))
		p.Added = append(p.Added, b.lines[min(at, to):to]...)
		if to < len(b.lines) {
			p.More, p.Cursor = true, fmt.Sprintf("%d.l.%d.%d", b.epoch, to, end)
		} else {
			p.Cursor = fmt.Sprintf("%d.e.%d.0", b.epoch, end)
		}
		return json.Marshal(p)
	}
	to := min(at+PageSize, len(b.events))
	for _, e := range b.events[min(at, to):to] {
		switch e.op {
		case "added":
			p.Added = append(p.Added, e.line)
		case "changed":
			p.Changed = append(p.Changed, e.line)
		case "removed":
			p.Removed = append(p.Removed, e.line.ID)
		}
	}
	p.More, p.Cursor = to < len(b.events), fmt.Sprintf("%d.e.%d.0", b.epoch, to)
	return json.Marshal(p)
}

func (x *session) control(op string, args json.RawMessage) (json.RawMessage, error) {
	ok, b := json.RawMessage(`{"ok":true}`), x.b
	var in struct {
		bank.Line
		Operation, Kind, Text string
		Times                 int
		On                    *bool
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, errf(connectors.CodeInvalid, "the arguments cannot be read")
	}
	on := in.On == nil || *in.On
	i := b.find(in.ID)
	if (op == "change" || op == "settle" || op == "drop") && i < 0 {
		return nil, errf(connectors.CodeNotFound, "the test bank has no line %s", in.ID)
	}
	if in.Amount != "" {
		r, err := decimal.Parse(in.Amount)
		if err != nil {
			return nil, errf(connectors.CodeInvalid, "%s is not an amount", in.Amount)
		}
		in.Amount = decimal.Text(r, 2)
	}
	switch op {
	case "post":
		l := in.Line
		if l.Account == "" {
			l.Account = b.accounts[0].ID
		}
		if l.Day == "" {
			l.Day = x.s.Now().Format(time.DateOnly)
		}
		if l.Amount == "" || l.Description == "" || !slices.ContainsFunc(b.accounts, func(a bank.Account) bool { return a.ID == l.Account }) {
			return nil, errf(connectors.CodeInvalid, "a line needs an amount, a description and an account the bank has")
		}
		l = b.add(l)
		b.move(l.Account, l.Amount, false)
		return json.Marshal(map[string]string{"id": l.ID})
	case "change":
		b.move(b.lines[i].Account, b.lines[i].Amount, true)
		if in.Amount != "" {
			b.lines[i].Amount = in.Amount
		}
		if in.Description != "" {
			b.lines[i].Description = in.Description
		}
		b.move(b.lines[i].Account, b.lines[i].Amount, false)
		b.events = append(b.events, event{"changed", b.lines[i]})
		return ok, nil
	case "settle":
		l := b.lines[i]
		b.move(l.Account, l.Amount, true)
		b.remove(i)
		l.Settles, l.Pending = l.ID, false
		if in.Amount != "" {
			l.Amount = in.Amount
		}
		l = b.add(l)
		b.move(l.Account, l.Amount, false)
		return json.Marshal(map[string]string{"id": l.ID})
	case "drop":
		b.move(b.lines[i].Account, b.lines[i].Amount, true)
		b.remove(i)
		return ok, nil
	case "signOut":
		b.signedOut = on
		return ok, nil
	case "prepare":
		b.preparing = on
		return ok, nil
	case "say":
		b.says = nil
		if in.Text != "" {
			b.says = []string{in.Text}
		}
		return ok, nil
	case "forget":
		b.epoch++
		return ok, nil
	case "fail":
		if in.Operation == "" {
			return nil, errf(connectors.CodeInvalid, "fail needs an operation")
		}
		if in.Kind == "" {
			in.Kind = connectors.CodeUnavailable
		}
		b.faults[in.Operation] = &fault{kind: in.Kind, times: max(in.Times, 1)}
		return ok, nil
	case "state":
		return json.Marshal(map[string]any{"bank": b.name, "accounts": b.accounts, "lines": append([]bank.Line{}, b.lines...),
			"signedOut": b.signedOut, "signIns": len(b.tokens), "reads": b.reads})
	}
	return nil, errf(connectors.CodeNotSupported, "the test server's control has no operation %s", op)
}
