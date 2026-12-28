// Package contracttest is the suite every bank.accounts@1 type passes
// (forge 83b-1): the Bank test server, and Plaid against its simulator.
package contracttest

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/connectors"
)

// Caller calls one bank.accounts operation of the type under test.
type Caller func(op string, args any) (json.RawMessage, error)

// World makes the bank behind the type act. Nil steps are skipped, for a
// real bank.
type World struct {
	// Spend posts a payment of amount (above zero) to the first account and
	// gives its id.
	Spend func(amount, description string, pending bool) string
	// Settle settles a pending payment for amount: a new line that names it.
	Settle func(id, amount string)
	// Change changes a line's amount.
	Change func(id, amount string)
	// Drop takes a line away.
	Drop func(id string)
	// SignedOut makes the bank ask the person to sign in again.
	SignedOut func(bool)
}

// Code is the connector error code of err, "" for another error.
func Code(err error) string {
	var ce *connectors.Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

var (
	amount = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	long   = regexp.MustCompile(`\d{7,}`)
)

// CheckType refuses a type that does more than read, or that gives more of
// an account's number than its last digits: its contracts are
// bank.accounts@1 and, for a test server, its own control.
func CheckType(t *testing.T, typ connectors.Type) {
	t.Helper()
	for _, ref := range typ.Contracts {
		if ref != bank.ContractRef && !strings.HasPrefix(ref, "banktest.") {
			t.Errorf("%s implements %s too: a bank type only reads", typ.ID, ref)
		}
	}
	for _, op := range bank.Contract().Operations {
		if op.Effect != connectors.EffectRead {
			t.Errorf("%s does more than read", op.ID)
		}
		if s := strings.ToLower(string(op.Result)); strings.Contains(s, `"number"`) || strings.Contains(s, "routing") || strings.Contains(s, "iban") {
			t.Errorf("%s gives an account's number", op.ID)
		}
	}
}

// Run runs the suite: the accounts read sanely, with no whole number; a
// read from the beginning and a read from its cursor agree; and, in a
// world that acts, a payment is given once, a change changes it, one that
// settles names the pending line it takes the place of, one that is
// dropped goes, an unknown cursor is refused, and a bank that wants its
// person again is an auth error with nothing lost.
func Run(t *testing.T, call Caller, w World) {
	t.Helper()
	get := func(op string, args, into any) {
		t.Helper()
		raw, err := call(op, args)
		if err != nil {
			t.Fatalf("%s %v: %v", op, args, err)
		}
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatalf("%s: the result does not read: %v", op, err)
		}
	}
	var ok struct{ OK bool }
	if get("check", map[string]any{}, &ok); !ok.OK {
		t.Fatal("check: not ok")
	}
	var as bank.Accounts
	get("accounts.list", map[string]any{}, &as)
	if as.Bank == "" || len(as.Accounts) == 0 {
		t.Fatalf("no bank or no accounts: %d", len(as.Accounts))
	}
	var ids []string
	for _, a := range as.Accounts {
		ids = append(ids, a.ID)
		if a.ID == "" || a.Name == "" || len(a.Digits) > 4 || long.MatchString(a.Name) || (a.Balance != "" && !amount.MatchString(a.Balance)) {
			t.Errorf("an account that does not read, or shows its number: %+v", a)
		}
	}

	// lines are kept as a reader keeps them
	lines := map[string]bank.Line{}
	read := func(cursor string) string {
		t.Helper()
		for range 200 {
			var p bank.Page
			args := map[string]any{}
			if cursor != "" {
				args["cursor"] = cursor
			}
			get("transactions.sync", args, &p)
			for _, l := range append(slices.Clone(p.Added), p.Changed...) {
				if _, err := time.Parse(time.DateOnly, l.Day); err != nil || !amount.MatchString(l.Amount) || l.Description == "" || !slices.Contains(ids, l.Account) {
					t.Errorf("a line that does not read: %+v", l)
				}
				if l.Settles != "" {
					delete(lines, l.Settles)
				}
				lines[l.ID] = l
			}
			for _, id := range p.Removed {
				delete(lines, id)
			}
			if p.Cursor == "" && !p.Preparing {
				t.Fatal("no cursor to ask with next")
			}
			cursor = p.Cursor
			if !p.More {
				return cursor
			}
		}
		t.Fatal("two hundred pages and no end")
		return ""
	}
	cursor := read("")
	before := len(lines)
	if cursor = read(cursor); len(lines) != before {
		t.Fatalf("read again: %d lines, not %d", len(lines), before)
	}
	if w.Spend == nil {
		return
	}

	named := func(description string) []bank.Line {
		var out []bank.Line
		for _, l := range lines {
			if strings.Contains(l.Description, description) {
				out = append(out, l)
			}
		}
		return out
	}
	want := func(when, description, amount string, pending bool) {
		t.Helper()
		ls := named(description)
		if len(ls) != 1 || ls[0].Amount != amount || ls[0].Pending != pending {
			t.Fatalf("%s: %+v", when, ls)
		}
	}
	id := w.Spend("12.50", "CONTRACT COFFEE", false)
	cursor = read(cursor)
	want("a payment", "CONTRACT COFFEE", "-12.50", false)
	w.Change(id, "13.75")
	cursor = read(cursor)
	want("a changed payment", "CONTRACT COFFEE", "-13.75", false)

	id = w.Spend("40.00", "CONTRACT FUEL", true)
	cursor = read(cursor)
	want("a pending payment", "CONTRACT FUEL", "-40.00", true)
	w.Settle(id, "52.18")
	cursor = read(cursor)
	want("settled for another amount", "CONTRACT FUEL", "-52.18", false)
	if l := named("CONTRACT FUEL")[0]; l.Settles != id {
		t.Fatalf("the settled line names %q, not the pending one %q", l.Settles, id)
	}
	id = w.Spend("9.00", "CONTRACT DROPPED", true)
	cursor = read(cursor)
	w.Drop(id)
	cursor = read(cursor)
	if ls := named("CONTRACT DROPPED"); len(ls) != 0 {
		t.Fatalf("a dropped payment stays: %+v", ls)
	}

	kept := len(lines)
	if _, err := call("transactions.sync", map[string]any{"cursor": "not-a-cursor"}); Code(err) != connectors.CodeInvalid {
		t.Fatalf("an unknown cursor: %v", err)
	}
	lines = map[string]bank.Line{}
	read("")
	if len(lines) != kept {
		t.Fatalf("from the beginning again: %d lines, not %d", len(lines), kept)
	}

	w.SignedOut(true)
	for _, op := range []string{"check", "accounts.list", "transactions.sync"} {
		if _, err := call(op, map[string]any{}); Code(err) != connectors.CodeAuth {
			t.Fatalf("%s while the bank wants its person: %v", op, err)
		}
	}
	w.SignedOut(false)
	w.Spend("1.00", "CONTRACT AFTER", false)
	read(cursor)
	want("after signing in again", "CONTRACT AFTER", "-1.00", false)
}
