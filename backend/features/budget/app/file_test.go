package budgetapp_test

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/identity/keeptest"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// row is a line of a bank's file: days ago, amount, what it says.
type row struct {
	ago    int
	amount float64
	says   string
}

func ago(days int) string { return time.Now().AddDate(0, 0, -days).Format(time.DateOnly) }

// csvOf writes a file as a bank does, newest first, each line with what was
// in the account after it.
func csvOf(opening float64, rows ...row) string {
	var b strings.Builder
	w := csv.NewWriter(&b)
	var out [][]string
	for _, r := range rows {
		opening += r.amount
		out = append(out, []string{ago(r.ago), "09:00:00", fmt.Sprintf("%.2f", r.amount), "Transaction", r.says, fmt.Sprintf("%.2f", opening)})
	}
	slices.Reverse(out)
	_ = w.Write([]string{"Date", " Time", " Amount", " Type", " Description", " Balance"})
	_ = w.WriteAll(out)
	return b.String()
}

type brought struct {
	Kept, Same            bool
	Count, Added, Already int
	Closing, From, To     string
	Missing               []string
	Problems              []struct{ Row int }
	why                   string
	file                  string
	there                 bool // the file, before it was dropped
}

// bring brings a file in as the page does, and says what came of it.
func (s *stack) bring(as uint64, text string, more o) brought {
	s.t.Helper()
	ref, err := s.files.Put(context.Background(), features.LocalTenantID, as, "export.csv", "text/csv", strings.NewReader(text), 10<<20)
	if err != nil {
		s.t.Fatal(err)
	}
	in := cognition.Values{"file": map[string]any{"id": ref.ID}}
	for k, v := range more {
		in[k] = v
	}
	out := s.callAs(person(as), "fn-budget-bringFile", in)
	var b brought
	decoded(s.t, out["read"], &b)
	b.why, _ = out["error"].(string)
	b.file = ref.ID
	if !b.Kept {
		b.there = s.uploadThere(ref.ID)
		// As the page does an hour after a look, or when it is not wanted
		s.callAs(person(as), "budget-dropUpload", cognition.Values{"id": ref.ID})
		if s.uploadThere(ref.ID) {
			s.t.Error("the file is not deleted")
		}
	}
	return b
}

func (s *stack) uploadThere(id string) bool {
	s.t.Helper()
	_, ok, err := s.files.Uploader(context.Background(), features.LocalTenantID, id)
	if err != nil {
		s.t.Fatal(err)
	}
	return ok
}

func (b *theBank) fromFiles() (bk bankView, there bool) {
	b.t.Helper()
	for _, x := range b.banks(owner).Banks {
		if x.ByFile {
			return x, true
		}
	}
	return bk, false
}

// Files alone: a budget lives on what they say, one that overlaps adds
// nothing twice, and one taken away leaves what the others have.
func TestBankFile(t *testing.T) {
	const marked = "ZEBRAFINCH SURGERY"
	keeptest.Install(t, owner, nil)()
	b := &theBank{stack: newStack(t)}
	b.runTriggers()
	b.plan = b.as(owner, "plan.set", id(), o{"name": "Home", "zone": "America/Chicago", "opening": "1000", "openingDay": ago(0)})
	first := csvOf(500, row{40, 2000, "PAYROLL"}, row{39, -4.50, "KITE CAFE"}, row{39, -4.50, "KITE CAFE"}, row{20, -77.31, marked}, row{12, -30, "FUEL"})
	second := csvOf(2413.69, row{12, -30, "FUEL"}, row{3, 100, "REFUND"})

	// How it reads is shown first, and nothing is kept
	look := b.bring(owner, first, o{"plan": b.plan, "keep": false})
	if look.why != "" || look.Kept || look.Count != 5 || look.Closing != "2383.69" || look.From != ago(40) || look.To != ago(12) {
		t.Fatalf("%+v", look)
	}
	if n := len(b.banks(owner).Banks); n != 0 || !look.there {
		t.Errorf("%d banks after a look; the file is there: %v", n, look.there)
	}
	if got := b.bring(owner, first, o{"plan": b.plan}); !strings.Contains(got.why, "called") {
		t.Errorf("an account with no name: %q", got.why)
	}
	if got := b.bring(owner, first, o{"plan": "nope", "name": "Everyday"}); !strings.Contains(got.why, "no such budget") {
		t.Errorf("another budget: %q", got.why)
	}

	got := b.bring(owner, first, o{"plan": b.plan, "name": "Everyday", "kind": "checking"})
	if got.why != "" || !got.Kept || got.Added != 5 || b.uploadThere(got.file) {
		t.Fatalf("%+v, the file is still there: %v", got, b.uploadThere(got.file))
	}
	bk, _ := b.fromFiles()
	if len(bk.Accounts) != 1 || bk.Accounts[0].Balance != "2383.69" || bk.ReadAt != ago(12)+"T12:00:00Z" || len(bk.Files) != 1 {
		t.Fatalf("%+v", bk)
	}
	acc := bk.Accounts[0].ID
	if got = b.bring(owner, first, o{"plan": b.plan, "account": acc}); got.why != "" || !got.Same || got.Added != 0 || got.Already != 5 {
		t.Errorf("the same file again: %+v", got)
	}
	if got = b.bring(owner, second, o{"plan": b.plan, "account": acc}); got.why != "" || got.Added != 1 || got.Already != 1 {
		t.Errorf("one that overlaps: %+v", got)
	}
	bk, _ = b.fromFiles()
	if len(bk.Files) != 2 || bk.Accounts[0].Balance != "2483.69" || bk.ReadAt != ago(3)+"T12:00:00Z" {
		t.Errorf("%+v", bk)
	}
	if f := b.forecast(owner); f.Forecast.AsOf != ago(3) || f.Forecast.Balance != "2483.69" {
		t.Errorf("the budget goes on from %s on %s", f.Forecast.Balance, f.Forecast.AsOf)
	}

	// Nobody else brings one in, and no trace holds a line
	b.as(owner, "plan.share", b.plan, o{"people": o{fmt.Sprint(ana): "edit"}})
	until(t, "ana reads the budget", func() bool { return len(b.banks(ana).Banks) == 1 })
	if got := b.bring(ana, second, o{"plan": b.plan, "name": "Hers"}); !strings.Contains(got.why, "whose budget") {
		t.Errorf("somebody else's file: %q", got.why)
	}
	if g := b.banks(ana); len(g.Banks[0].Files) != 0 || len(g.Banks[0].Accounts) != 0 {
		t.Errorf("without a second step: %+v", g)
	}
	b.refused(owner, "account.leaveOut", acc, o{"leaveOut": true}, "files")
	b.refused(owner, "bank.read", bk.ID, nil, "files")
	if k := b.kept(); strings.Contains(k, marked) || strings.Contains(k, "77.31") {
		t.Error("a trace holds what a file had")
	}

	// The older file goes: its lines for good, the shared one stays
	old := bk.Files[1]
	b.refused(ana, "file.remove", old.ID, nil, "")
	b.refused(owner, "file.clear", old.ID, nil, "only the app")
	b.as(owner, "file.remove", old.ID, nil)
	until(t, "the file is gone", func() bool { x, _ := b.fromFiles(); return len(x.Files) == 1 && b.holds("budgetTransaction") == 2 })
	until(t, "its lines are erased", func() bool { return len(b.inStreams(marked)) == 0 })
	bk, _ = b.fromFiles()
	if bk.Accounts[0].Balance != "2483.69" {
		t.Errorf("what is in the account by the newer file: %+v", bk.Accounts)
	}
	b.as(owner, "file.remove", bk.Files[0].ID, nil)
	until(t, "nothing is left", func() bool {
		_, there := b.fromFiles()
		return !there && b.holds("budgetTransaction") == 0 && b.holds("budgetAccount") == 0
	})
	if got = b.bring(owner, second, o{"plan": b.plan, "name": "Everyday"}); got.why != "" || got.Added != 2 {
		t.Errorf("brought in anew: %+v", got)
	}
}

// Without a second step nothing of a file is kept.
func TestBankFileNeedsASecondStep(t *testing.T) {
	keeptest.Install(t, ana, nil)()
	b := &theBank{stack: newStack(t)}
	b.plan = b.as(owner, "plan.set", id(), o{"name": "Home", "zone": "America/Chicago", "opening": "1000", "openingDay": ago(0)})
	if got := b.bring(owner, csvOf(0, row{3, 5, "GIFT"}), o{"plan": b.plan, "name": "Everyday"}); !strings.Contains(got.why, "two-factor") {
		t.Errorf("%+v", got)
	}
	for _, e := range []string{"budgetBank", "budgetAccount", "budgetTransaction", "budgetFile"} {
		if n := b.holds(e); n != 0 {
			t.Errorf("%d of %s are kept", n, e)
		}
	}
}

// Files with something wrong, and long ones.
func TestOddBankFiles(t *testing.T) {
	keeptest.Install(t, owner, nil)()
	b := &theBank{stack: newStack(t)}
	b.plan = b.as(owner, "plan.set", id(), o{"name": "Home", "zone": "America/Chicago", "opening": "1000", "openingDay": ago(0)})
	broken := fmt.Sprintf("Date,Amount,Description\n%s,-4.50,CAFE\n%s,four,CAFE\n%s,-3,CAFE\n%s,-3,CAFE\n%s,12,GIFT\n", ago(5), ago(4), ago(3), ago(3), ago(2))
	if got := b.bring(owner, broken, o{"plan": b.plan, "name": "Broken"}); got.why != "" || got.Added != 4 || len(got.Problems) != 1 || got.Closing != "" {
		t.Errorf("a broken row: %+v", got)
	}
	bare := fmt.Sprintf("%s,-4.50,CAFE\n%s,-3.00,SHOP\n", ago(5), ago(3))
	if got := b.bring(owner, bare, o{"plan": b.plan, "name": "Bare", "closing": "$1,250.40"}); got.why != "" || got.Added != 2 || got.Closing != "1250.40" {
		t.Errorf("no header: %+v", got)
	}
	if got := b.bring(owner, "hello\nthere\n", o{"plan": b.plan, "name": "Not one"}); got.why == "" || got.Kept {
		t.Errorf("no bank's file: %+v", got)
	}
	var long strings.Builder
	long.WriteString("Date,Amount,Description\n")
	for i := range 10000 {
		fmt.Fprintf(&long, "%s,-%d.25,SHOP %d\n", ago(3000-i/5), i%90+1, i)
	}
	began := time.Now()
	got := b.bring(owner, long.String(), o{"plan": b.plan, "name": "Long"})
	if got.why != "" || got.Added != 10000 {
		t.Errorf("a long file: %+v", got)
	}
	t.Logf("10,000 lines in %s", time.Since(began))
	long.WriteString(ago(1) + ",-1,ONE MORE\n")
	if got := b.bring(owner, long.String(), o{"plan": b.plan, "name": "Longer"}); !strings.Contains(got.why, "10,000") {
		t.Errorf("one longer still: %+v", got)
	}
}

// Beside a connected bank: what both have is one line, and older months come
// in from the file.
func TestBankFileBesideTheBank(t *testing.T) {
	b := bankOf(t)
	b.runTriggers()
	b.as(owner, "bank.connect", b.id, o{"plan": b.plan})
	b.settled("")
	bk := b.banks(owner).Banks[0]
	acc := bk.Accounts[0]
	had := b.lines(owner)
	i := slices.IndexFunc(had, func(l line) bool { return !l.Pending && l.Account == acc.ID })
	both := had[i]
	day, _ := time.Parse(time.DateOnly, both.Day)
	text := fmt.Sprintf("Date,Amount,Description\n%s,-12.34,OLD SHOP\n%s,%s,AS THE FILE SAYS IT\n%s,-9.87,NOT YET\n", ago(500), day.AddDate(0, 0, 1).Format(time.DateOnly), both.Amount, ago(0))
	got := b.bring(owner, text, o{"plan": b.plan, "account": acc.ID})
	if got.why != "" || got.Added != 2 || got.Already != 1 {
		t.Fatalf("%+v", got)
	}
	bk = b.banks(owner).Banks[0]
	if bk.Accounts[0].Balance != acc.Balance || len(bk.Files) != 1 {
		t.Errorf("%+v", bk)
	}
	was, ok := b.find("NOT YET")
	if !ok {
		t.Fatal("the new line is not kept")
	}
	b.as(owner, "actual.say", b.plan, o{"lines": []o{{"id": was.ID, "category": "-"}}})

	// The bank gives it a day later: it is the same record, and what was
	// said of it stays
	b.control("post", o{"amount": "-9.87", "description": "GIVEN BY THE BANK"})
	b.read()
	if is, ok := b.find("GIVEN BY THE BANK"); !ok || is.ID != was.ID || len(b.lines(owner)) != len(had)+1 {
		t.Errorf("%+v, not %+v; %d lines", is, was, len(b.lines(owner)))
	}
	b.as(owner, "file.remove", bk.Files[0].ID, nil)
	until(t, "only what the file gave is gone", func() bool {
		return b.holds("budgetTransaction") == len(had)+1 && len(b.banks(owner).Banks[0].Files) == 0
	})
}

// holds is how many records of a type the owner sees.
func (s *stack) holds(entity string) int {
	s.t.Helper()
	res, err := data.Find(s.args(), s.data, data.Query{Entity: entity, Limit: 100})
	if err != nil {
		s.t.Fatal(err)
	}
	return len(res.Records)
}

func decoded(t *testing.T, v, to any) {
	t.Helper()
	raw, _ := json.Marshal(v)
	if err := json.Unmarshal(raw, to); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
}
