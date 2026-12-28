package budget

import (
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/bank"
)

// keep plays pages into the records a budget has, as its command does:
// every page is given the lines kept of those it names.
type keep struct {
	t       *testing.T
	lines   map[string]map[string]any
	skipped []string
	writes  int
}

func (k *keep) line(id string) KeptLine {
	v := k.lines[id]
	s := func(f string) string { t, _ := v[f].(string); return t }
	pending, _ := v["pending"].(bool)
	return KeptLine{ID: id, OutsideID: s("outsideId"), Account: s("account"), Day: s("day"), Amount: s("amount"), Description: s("description"), Merchant: s("merchant"), Category: s("category"), Pending: pending}
}

func (k *keep) page(p bank.Page) {
	k.t.Helper()
	asked := Asked(p)
	var had []KeptLine
	for id := range k.lines {
		if l := k.line(id); slices.Contains(asked, l.OutsideID) {
			had = append(had, l)
		}
	}
	ws, err := FoldLines("b", p, had, k.skipped)
	if err != nil {
		k.t.Fatal(err)
	}
	k.writes = len(ws)
	for _, w := range ws {
		switch {
		case w.Delete:
			delete(k.lines, w.ID)
		case w.Values != nil:
			if k.lines[w.ID] != nil {
				k.t.Errorf("%s is made a second time", w.ID)
			}
			k.lines[w.ID] = w.Values
		default:
			for f, v := range w.Set {
				k.lines[w.ID][f] = v
			}
		}
	}
}

func line(id, amount string, pending bool, settles string) bank.Line {
	return bank.Line{ID: id, Account: "a", Day: "2027-01-04", Amount: amount, Description: " FUEL   12 ", Pending: pending, Settles: settles}
}

func TestFoldLines(t *testing.T) {
	k := &keep{t: t, lines: map[string]map[string]any{}}
	first := bank.Page{Added: []bank.Line{line("p1", "-40", true, ""), line("g1", "-12.5", false, "")}}
	k.page(first)
	pending := OutsideRecord("b", "p1")
	if len(k.lines) != 2 || k.line(pending).Amount != "-40.00" || k.line(pending).Description != "FUEL 12" || !k.line(pending).Pending {
		t.Fatalf("the first page made %v", k.lines)
	}
	k.lines[pending]["matched"] = "fuel" // what a person said of it

	// It settles for another amount: one line, the same record
	settled := bank.Page{Added: []bank.Line{line("s1", "-43.17", false, "p1")}, Removed: []string{"p1"}}
	k.page(settled)
	if l := k.line(pending); len(k.lines) != 2 || l.Amount != "-43.17" || l.Pending || l.OutsideID != "s1" || k.lines[pending]["matched"] != "fuel" {
		t.Fatalf("after settling: %v", k.lines)
	}
	k.page(settled)
	if k.writes != 0 {
		t.Errorf("the same page again wrote %d", k.writes)
	}
	// Read again from the beginning, when the pending line is long gone
	k.page(bank.Page{Added: []bank.Line{line("g1", "-12.50", false, ""), line("s1", "-43.17", false, "p1")}})
	if k.writes != 0 || len(k.lines) != 2 {
		t.Errorf("read from the beginning, it wrote %d: %v", k.writes, k.lines)
	}

	// One changes, one is dropped, one comes and goes at once
	changed := line("g1", "-13", false, "")
	k.page(bank.Page{Added: []bank.Line{line("p2", "-5", true, ""), line("p3", "-6", true, "")}, Changed: []bank.Line{changed}, Removed: []string{"p3", "nobody"}})
	if len(k.lines) != 3 || k.line(OutsideRecord("b", "g1")).Amount != "-13.00" {
		t.Errorf("after a change: %v", k.lines)
	}
	k.page(bank.Page{Removed: []string{"p2"}})
	if len(k.lines) != 2 {
		t.Errorf("a dropped line stayed: %v", k.lines)
	}

	k.skipped = []string{OutsideRecord("b", "a")}
	k.page(bank.Page{Added: []bank.Line{line("x", "-1", false, "")}})
	if k.writes != 0 {
		t.Error("a line of an account left out was kept")
	}
	for _, bad := range []bank.Line{{Account: "a", Day: "2027-01-04", Amount: "1"}, {ID: "x", Day: "soon", Amount: "1"}, {ID: "x", Day: "2027-01-04", Amount: "much"}, {ID: "x", Day: "2027-01-04"}} {
		if _, err := FoldLines("b", bank.Page{Added: []bank.Line{bad}}, nil, nil); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
}

func TestFoldAccounts(t *testing.T) {
	given := []bank.Account{{ID: "a", Name: "Everyday", Kind: bank.Checking, Digits: "123456789", Balance: "12.5"}, {ID: "s", Name: "Rainy day", Kind: bank.Savings}}
	ws, err := FoldAccounts("b", given, nil)
	if err != nil || len(ws) != 2 || ws[0].Values["digits"] != "6789" || ws[0].Values["balance"] != "12.50" || ws[1].Values["balance"] != nil {
		t.Fatalf("made %+v: %v", ws, err)
	}
	had := []KeptAccount{{ID: ws[0].ID, OutsideID: "a", Name: "Everyday", Kind: bank.Checking, Digits: "6789", Balance: "12.50", Skipped: true}, {ID: ws[1].ID, OutsideID: "s", Name: "Rainy day", Kind: bank.Savings}}
	if ws, err = FoldAccounts("b", given, had); err != nil || len(ws) != 0 {
		t.Fatalf("the same again wrote %+v: %v", ws, err)
	}
	given[0].Balance = "-3"
	if ws, _ = FoldAccounts("b", given[:1], had); len(ws) != 1 || len(ws[0].Set) != 1 || ws[0].Set["balance"] != "-3.00" {
		t.Errorf("a new balance wrote %+v", ws)
	}
}
