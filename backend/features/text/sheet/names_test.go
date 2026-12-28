package sheet

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func load(t *testing.T, name string) ([]byte, *File) {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return raw, f
}

// The browser tells the same workbook alike: sheets/proposals.test.ts.
func TestNamesFormulasAsTheBrowserDoes(t *testing.T) {
	_, f := load(t, "names.sheet.json")
	raw, err := os.ReadFile("testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var want struct {
		Version  string
		Formulas map[string]string
	}
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if v := f.Version(); v != want.Version {
		t.Errorf("version %s, want %s", v, want.Version)
	}
	names, found := f.Names(), 0
	for _, s := range f.Sheets {
		rows, cols := s.Live()
		for y, row := range rows {
			for x, col := range cols {
				if c := s.Cells[row][col]; c.Formula != "" {
					found++
					at := s.Name + "!" + CellName(x, y)
					if got := names.Formula(c.Formula, s.ID); got != want.Formulas[at] {
						t.Errorf("%s is %s, want %s", at, got, want.Formulas[at])
					}
				}
			}
		}
	}
	if found != len(want.Formulas) {
		t.Errorf("found %d formulas, want %d", found, len(want.Formulas))
	}
	if got := names.Formula("SUM({#t1|amount})+{#t1|amount|rent}+{#t9|a}", f.Sheets[0].ID); got != "=SUM(Plan[amount])+Plan[rent, amount]+#REF!" {
		t.Errorf("a table's is %s", got)
	}
}

func TestBlocks(t *testing.T) {
	_, f := load(t, "names.sheet.json")
	for in, want := range map[string]string{
		"b2": "My year!B2", "$B$2:C4": "My year!B2:C4", "C4:B2": "My year!B2:C4", "B:B": "My year!B1:B12", "2:3": "My year!A2:F3",
		"rates!A1": "Rates!A1", "'My year'!A1:B1": "My year!A1:B1", "'A1'!B3": "A1!B3",
	} {
		b, err := f.Block(in)
		if err != nil {
			t.Errorf("%s: %v", in, err)
		} else if got := b.Sheet.Name + "!" + BlockName(b.Col0, b.Row0, b.Col1, b.Row1); got != want {
			t.Errorf("%s is %s, want %s", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"": "names no cells", "B": "names no cells", "B2:C": "names no cells", "2:B3": "names no cells", ":": "names no cells", "Plan!A1": "there are My year, Rates, A1",
		"G1": "goes to F12", "A13": "goes to F12", "Rates!B2:D3": "goes to C8",
	} {
		if _, err := f.Block(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
}

func TestProposesInAFile(t *testing.T) {
	raw, f := load(t, "names.sheet.json")
	rows, cols := f.Sheets[1].Live()
	key := ProposedKey(cols[1], rows[2])
	in := map[string]map[string]Proposed{f.Sheets[1].ID: {key: {Text: "=A1*2", From: [2]string{cols[1], rows[2]}, By: "Chat", Ask: "1"}}}
	if _, err := Propose(raw, "00000000", in); !errors.Is(err, ErrMoved) {
		t.Fatalf("an old version: %v", err)
	}
	out, err := Propose(raw, f.Version(), in)
	if err != nil {
		t.Fatal(err)
	}
	g, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if g.Proposals() != 1 || g.Sheets[1].Extras[key] == nil {
		t.Errorf("it is not there: %s", g.Sheets[1].Extras)
	}
	a, _ := f.Markdown()
	if b, _ := g.Markdown(); a != b {
		t.Error("a proposal changed what the sheets hold")
	}
	if l := g.Sheets[0].Linked(); len(l) != 1 || l[0].Name != "Plan" || len(l[0].Cols) != 2 {
		t.Errorf("the table is gone: %+v", l)
	}
}

// laneId in sheets/linked.ts gives the same.
func TestLanesOfALinkedTable(t *testing.T) {
	l := Linked{ID: "t1", Cols: map[string]string{"a": "3"}}
	if got := l.Lane("rent"); got != "t1-rent" {
		t.Error(got)
	}
	if got := l.Lane(strings.Repeat("a", 39) + "b"); got != wantLong {
		t.Errorf("a long one is %s", got)
	}
	if !l.Holds("t1-rent", "3") || l.Holds("t1-rent", "4") || l.Holds("7", "3") {
		t.Error("the wrong cells are the table's")
	}
}

const wantLong = "t1-_1siitg4_1t5a5sz"
