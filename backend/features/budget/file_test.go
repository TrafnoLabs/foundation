package budget

import (
	"fmt"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/bank"
)

var acc = OutsideRecord("b", "acc")

func filedLine(id, day, amount string) FiledLine {
	return FiledLine{ID: "sl-" + id, Date: day, Amount: amount, Description: "FUEL 12"}
}

// all are the lines kept, as a command that brings a file in reads them.
func (k *keep) all() (had []KeptLine) {
	for id := range k.lines {
		l := k.line(id)
		l.Files, _ = k.lines[id]["files"].([]string)
		l.FromFile, _ = k.lines[id]["fromFile"].(bool)
		had = append(had, l)
	}
	slices.SortFunc(had, func(a, b KeptLine) int { return slices.Compare([]string{a.Day, a.ID}, []string{b.Day, b.ID}) })
	return had
}

func (k *keep) do(ws []Write) {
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

func (k *keep) file(id string, given ...FiledLine) int {
	k.t.Helper()
	ws, added, err := FoldFile("b", acc, id, given, k.all())
	if err != nil {
		k.t.Fatal(err)
	}
	k.do(ws)
	return added
}

func (k *keep) synced(lines ...bank.Line) {
	k.t.Helper()
	ws, err := FoldLines("b", bank.Page{Added: lines}, k.all(), nil)
	if err != nil {
		k.t.Fatal(err)
	}
	k.do(ws)
}

func given(id, day, amount string) bank.Line {
	return bank.Line{ID: id, Account: "acc", Day: day, Amount: amount, Description: "Fuel"}
}

func (k *keep) want(what string, n int) {
	k.t.Helper()
	if len(k.lines) != n {
		k.t.Fatalf("%s: %d lines, not %d: %v", what, len(k.lines), n, k.lines)
	}
}

func newKeep(t *testing.T) *keep { return &keep{t: t, lines: map[string]map[string]any{}} }

func TestFilesOverlap(t *testing.T) {
	k := newKeep(t)
	a, b, c := filedLine("1", "2027-01-04", "-4.50"), filedLine("2", "2027-01-04", "-4.50"), filedLine("3", "2027-01-06", "20")
	if n := k.file("f1", a, b); n != 2 {
		t.Errorf("two equal payments on one day: %d new", n)
	}
	if n := k.file("f2", a, b); n != 0 {
		t.Errorf("the same file again: %d new", n)
	}
	if n := k.file("f3", b, c); n != 1 {
		t.Errorf("one that overlaps: %d new", n)
	}
	k.want("three files", 3)
	for _, l := range k.all() {
		if !l.FromFile || l.OutsideID == "sl-2" && !slices.Equal(l.Files, []string{"f1", "f2", "f3"}) {
			t.Errorf("held by %v, from a file: %v", l.Files, l.FromFile)
		}
	}
	for _, bad := range []FiledLine{filedLine("x", "soon", "1"), filedLine("x", "2027-01-04", ""), {Date: "2027-01-04", Amount: "1"}} {
		if _, _, err := FoldFile("b", acc, "f", []FiledLine{bad}, nil); err == nil {
			t.Errorf("%v is kept", bad)
		}
	}
}

func TestFileAfterTheBank(t *testing.T) {
	k := newKeep(t)
	k.synced(given("s1", "2027-01-05", "-4.50"), given("s2", "2027-01-12", "-9.99"))
	// One of the two payments the bank gave, the nearest; the other is new,
	// as is one too far off, and one in another part of the same file
	n := k.file("f1", filedLine("1", "2027-01-02", "-4.50"), filedLine("2", "2027-01-04", "-4.50"), filedLine("3", "2027-01-20", "-9.99"))
	if n != 2 {
		t.Errorf("%d new", n)
	}
	k.want("a file over a bank", 4)
	for _, l := range k.all() {
		if l.OutsideID == "s1" && (l.FromFile || len(l.Files) != 1) || l.OutsideID == "sl-2" {
			t.Errorf("the nearest is not the bank's: %+v", l)
		}
	}
	if n := k.file("f1", filedLine("4", "2027-01-05", "-4.50")); n != 1 {
		t.Error("a line taken for one of the file is taken for another of it too")
	}
}

func TestBankAfterTheFile(t *testing.T) {
	k := newKeep(t)
	k.file("f1", filedLine("1", "2027-01-04", "-4.50"), filedLine("2", "2027-01-05", "-4.50"), filedLine("3", "2027-01-20", "7"))
	first := OutsideRecord("b", "sl-1")
	k.lines[first]["said"] = "food"
	k.synced(given("s1", "2027-01-04", "-4.50"), given("s2", "2027-01-06", "-4.50"), given("s3", "2027-01-30", "7"))
	k.want("the bank gave what a file had", 4)
	if l := k.lines[first]; l["said"] != "food" || l["outsideId"] != "s1" || l["fromFile"] != false {
		t.Errorf("the line is not the bank's now: %v", l)
	}
	k.synced(given("s1", "2027-01-04", "-4.50"), given("s2", "2027-01-06", "-4.50"))
	k.want("read again", 4)
	if n := k.file("f2", filedLine("1", "2027-01-04", "-4.50"), filedLine("2", "2027-01-05", "-4.50")); n != 0 {
		t.Errorf("the file again, after the bank: %d new", n)
	}

	// A pending one settles as what a file has: the record a person saw stays
	k = newKeep(t)
	p := given("p1", "2027-01-03", "-5")
	p.Pending = true
	k.synced(p)
	k.file("f1", filedLine("1", "2027-01-04", "-5"))
	k.want("pending is no match", 2)
	s := given("s1", "2027-01-04", "-5")
	s.Settles = "p1"
	k.synced(s)
	k.want("settled", 1)
	if l := k.all()[0]; l.ID != OutsideRecord("b", "p1") || l.FromFile || len(l.Files) != 1 {
		t.Errorf("settled as %+v", l)
	}
}

func TestLongFile(t *testing.T) {
	k := newKeep(t)
	var ls []FiledLine
	for i := range 2000 {
		ls = append(ls, filedLine(fmt.Sprint(i), fmt.Sprintf("2026-%02d-%02d", i%12+1, i%28+1), "-1"))
	}
	if n := k.file("f1", ls...); n != 2000 {
		t.Errorf("%d new", n)
	}
	if n := k.file("f2", ls...); n != 0 {
		t.Errorf("%d new again", n)
	}
}
