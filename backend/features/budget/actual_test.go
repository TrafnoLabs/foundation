package budget

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/decimal"
)

func at(id, on, amount, merchant, category string) ActualLine {
	return ActualLine{ID: id, Account: "a", Day: on, Amount: amount, Merchant: merchant, Category: category}
}

// lived is a plan with a bank read on January 12, 2027.
func lived(lines ...ActualLine) Plan {
	return Plan{Currency: "USD", Opening: "1", OpeningDay: "2026-12-31",
		Incomes: []Income{{ID: "job", Name: "Maple Street Studio", Kind: Hourly, Rate: "50", Every: "twoWeeks", Start: "2026-12-28", PayLag: 4}},
		Lines: []Line{
			{ID: "rent", Name: "Rent", Kind: Bill, Category: "home", Amount: "1200", Every: "month", Start: "2026-12-14"},
			{ID: "power", Name: "City Power", Kind: Bill, Category: "util", Amount: "60", Every: "month", Start: "2026-12-04"},
			{ID: "food", Name: "Groceries", Kind: Spending, Category: "food", Amount: "310", Every: "month", Start: "2026-12-01"},
			{ID: "aside", Name: "Put aside", Kind: Saving, Category: "", Amount: "100", Every: "month", Start: "2026-12-20"},
		},
		Actual: &Actual{AsOf: "2027-01-12",
			Accounts:   []ActualAccount{{ID: "a", Kind: "checking", Balance: "2000"}, {ID: "s", Kind: "savings", Balance: "9000"}, {ID: "c", Kind: "creditCard", Balance: "-150"}},
			Categories: []Category{{ID: "home", Name: "Home"}, {ID: "util", Name: "Utilities"}, {ID: "food", Name: "Food"}, {ID: "fun", Name: "Fun"}},
			Lines:      lines}}
}

func made(t *testing.T, p Plan, from, to string) Forecast {
	t.Helper()
	f, err := Make(p, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func on(t *testing.T, f Forecast, d string) string {
	t.Helper()
	for _, x := range f.Days {
		if x.Day == d {
			return x.Balance
		}
	}
	t.Fatalf("no day %s", d)
	return ""
}

func compared(t *testing.T, p Plan, month string) *Comparison {
	t.Helper()
	c, err := Compare(p, month)
	if err != nil || c == nil {
		t.Fatalf("compare: %v %v", c, err)
	}
	return c
}

func (c *Comparison) line(id string) LineSeen {
	for _, l := range c.Lines {
		if l.ID == id {
			return l
		}
	}
	return LineSeen{}
}

func (c *Comparison) item(ref string) Item {
	for _, i := range c.Items {
		if i.Ref == ref {
			return i
		}
	}
	return Item{}
}

func (c *Comparison) category(id string) CategoryMonth {
	for _, k := range c.Categories {
		if k.ID == id {
			return k
		}
	}
	return CategoryMonth{}
}

// The past is the bank's and the future the plan's, joined at the balance
// there is: what the card is owed counts, what is in savings does not.
func TestJoinsAtTheBalance(t *testing.T) {
	p := lived(at("1", "2027-01-03", "-40", "Corner Grocery", "Food and drink"), at("2", "2027-01-10", "-70", "Corner Grocery", "Food and drink"),
		ActualLine{ID: "3", Account: "a", Day: "2027-01-12", Amount: "-25", Merchant: "Filmhouse", Category: "Entertainment", Pending: true})
	f := made(t, p, "2027-01-01", "2027-02-28")
	if f.AsOf != "2027-01-12" || f.Balance != "1825.00" {
		t.Fatalf("joined at %s with %s", f.AsOf, f.Balance)
	}
	for d, want := range map[string]string{"2027-01-01": "1960.00", "2027-01-03": "1920.00", "2027-01-09": "1920.00", "2027-01-10": "1850.00", "2027-01-12": "1825.00"} {
		if got := on(t, f, d); got != want {
			t.Errorf("%s: %s, not %s", d, got, want)
		}
	}
	// Of 310 for food 110 is spent: 200 is left for the 19 days ahead; the
	// power bill of the 4th was not seen and is still to come
	jan := f.Months[0]
	if jan.Out != "1595.00" { // 135 spent, 60 awaited, 1200 rent, 200 food
		t.Errorf("January sends out %s", jan.Out)
	}
	if len(f.Past) == 0 || f.Past[len(f.Past)-1].Balance != "1825.00" || f.Past[0].Day != "2027-01-03" {
		t.Errorf("past: %+v", f.Past)
	}
	if f.Low.Day < "2027-01-13" {
		t.Errorf("the lowest day is behind: %+v", f.Low)
	}
	// Without a bank it is the plan alone
	p.Actual.Accounts = p.Actual.Accounts[1:2]
	if f := made(t, p, "2027-01-01", "2027-01-31"); f.AsOf != "" || f.Days[0].Balance != "-9.00" {
		t.Errorf("without an everyday account: %q %+v", f.AsOf, f.Days[0])
	}
}

// A deposit near its payday is offered as that paycheck, and is not counted
// twice meanwhile. Once somebody says so the paycheck carries what came;
// said to be another, the paycheck is still to come.
func TestAPaycheckThatCame(t *testing.T) {
	// the payday of January 14 (80 h × 50 = 4000) came early and short
	p := lived(at("pay", "2027-01-12", "3900", "Maple Street Studio", "Income"))
	before := made(t, p, "2027-01-01", "2027-02-28")
	c := compared(t, p, "2027-01")
	if len(c.Offers) != 1 || c.Offers[0].Ref != "pay:job_2026-12-28" || c.Offers[0].Expected != "4000.00" || c.item("pay:job_2026-12-28").State != "offered" {
		t.Fatalf("offers: %+v", c.Offers)
	}
	p.Actual.Lines[0].Planned = c.Offers[0].Ref
	after := made(t, p, "2027-01-01", "2027-02-28")
	if a, b := on(t, before, "2027-01-31"), on(t, after, "2027-01-31"); a != b {
		t.Errorf("the end of January was %s and is %s", a, b)
	}
	if pd := after.Paydays[0]; pd.Came != "3900.00" || pd.CameDay != "2027-01-12" || pd.Amount != "4000.00" {
		t.Errorf("payday: %+v", pd)
	}
	c = compared(t, p, "2027-01")
	if len(c.Offers) != 0 || c.item("pay:job_2026-12-28").State != "came" || c.Came != "3900.00" || c.line("pay").How != ByPerson {
		t.Errorf("after: %+v", c)
	}
	p.Actual.Lines[0].Planned = NotPlanned
	if c = compared(t, p, "2027-01"); len(c.Offers) != 0 || c.item("pay:job_2026-12-28").State != "ahead" {
		t.Errorf("said to be another: %+v", c.Offers)
	}
	if other := made(t, p, "2027-01-01", "2027-02-28"); minus(t, on(t, other, "2027-01-31"), on(t, before, "2027-01-31")) != "4000" {
		t.Error("a paycheck still to come is not counted")
	}
	p.Actual.Lines[0].Planned = ""
	if again := made(t, p, "2027-01-01", "2027-02-28"); on(t, again, "2027-02-28") != on(t, before, "2027-02-28") {
		t.Error("taking it back does not bring back what was")
	}
}

func minus(t *testing.T, a, b string) string {
	t.Helper()
	x, _ := decimal.Parse(a)
	y, _ := decimal.Parse(b)
	return decimal.Text(x.Sub(x, y), 0)
}

// A bill that was matched and then changed by the bank counts as changed,
// and one that was dropped is awaited again: never twice, never lost.
func TestABillChangedOrDropped(t *testing.T) {
	ref := "line:power_2027-01-04"
	bill := at("1", "2027-01-05", "-61.20", "City Power and Light", "Rent and utilities")
	other := at("0", "2027-01-02", "-10", "Corner Grocery", "Food and drink")
	bill.Planned = ref
	end := func(p Plan) string { return on(t, made(t, p, "2027-01-01", "2027-01-31"), "2027-01-31") }
	p := lived(other, bill)
	if c := compared(t, p, "2027-01"); c.item(ref).Came != "-61.20" || c.line("1").Category != "util" || c.line("1").By != ByPlan || c.category("util").Left != "-1.20" || !c.category("util").Over {
		t.Errorf("matched: %+v %+v", c.item(ref), c.category("util"))
	}
	as := end(p)
	p.Actual.Lines[1].Amount = "-70" // the balance is the bank's, so nothing ahead moves
	if c := compared(t, p, "2027-01"); end(p) != as || c.item(ref).Came != "-70.00" {
		t.Errorf("changed: %s, was %s", end(p), as)
	}
	p.Actual.Lines = p.Actual.Lines[:1]
	if c := compared(t, p, "2027-01"); c.item(ref).State != "late" || minus(t, as, end(p)) != "60" {
		t.Errorf("dropped: %+v, %s", c.item(ref), end(p))
	}
	p.Actual.AsOf = "2027-01-20" // long past: nobody waits for it any more
	if c := compared(t, p, "2027-01"); c.item(ref).State != "missed" {
		t.Errorf("long past: %+v", c.item(ref))
	}
}

// What somebody said once is taken for granted the next time it comes from
// the same place, and may be taken back.
func TestAsLastTime(t *testing.T) {
	was := at("1", "2026-12-04", "-58", "City Power", "")
	was.Planned = "line:power_2026-12-04"
	p := lived(was, at("2", "2027-01-05", "-85", "City Power", ""))
	c := compared(t, p, "2027-01")
	if l := c.line("2"); l.How != ByAgain || l.Planned != "line:power_2027-01-04" || len(c.Offers) != 0 {
		t.Errorf("again: %+v %+v", l, c.Offers)
	}
	p.Actual.Lines[1].Planned = NotPlanned
	if l := compared(t, p, "2027-01").line("2"); l.Planned != "" {
		t.Errorf("said not to be: %+v", l)
	}
	// nothing is taken for granted of a line nobody spoke of
	p.Actual.Lines[0].Planned, p.Actual.Lines[1].Planned = "", ""
	if c := compared(t, p, "2027-01"); c.line("2").How != "" || len(c.Offers) != 1 {
		t.Errorf("offers: %+v", c.Offers)
	}
}

// A rule leaves the lines before it alone until it is asked not to, and
// then changes those it fits and no others.
func TestRules(t *testing.T) {
	p := lived(at("1", "2027-01-02", "-9", "HARBOR  Fuel", "Transportation"), at("2", "2027-01-09", "-8", "Harbor Fuel 12", "Transportation"), at("3", "2027-01-09", "-7", "Corner Grocery", "Food and drink"), at("4", "2027-01-10", "-6", "Filmhouse", "Entertainment"))
	p.Actual.Rules = []Rule{{ID: "r", Says: "harbor fuel", Category: "fun", Since: "2027-01-09"}}
	c := compared(t, p, "2027-01")
	if c.line("1").Category != "" || c.line("2").Category != "fun" || c.line("2").By != ByRule || c.line("3").Category != "food" || c.line("3").By != ByBank || c.line("4").Category != "fun" {
		t.Errorf("since: %+v", c.Lines)
	}
	p.Actual.Rules[0].Since = ""
	p.Actual.Lines[1].Said = "food"
	c = compared(t, p, "2027-01")
	if c.line("1").Category != "fun" || c.line("2").Category != "food" || c.line("2").By != ByPerson || c.line("3").Category != "food" {
		t.Errorf("all: %+v", c.Lines)
	}
	if c.category("food").Spent != "15.00" || c.category("food").Left != "295.00" || c.Spent != "30.00" {
		t.Errorf("categories: %+v", c.Categories)
	}
}

// Money moved between one's own accounts is neither earned nor spent, and
// what goes to savings is put aside.
func TestTransfers(t *testing.T) {
	card, saved := at("2", "2027-01-05", "200", "", "Loan payments"), at("4", "2027-01-08", "100", "", "Transfer in")
	card.Account, saved.Account = "c", "s"
	refund := at("5", "2027-01-09", "15", "Corner Grocery", "Food and drink")
	p := lived(at("1", "2027-01-04", "-200", "Card payment", "Loan payments"), card, at("3", "2027-01-07", "-100", "To savings", "Transfer out"), saved, refund, at("6", "2027-01-09", "-55", "Corner Grocery", "Food and drink"))
	c := compared(t, p, "2027-01")
	if c.Spent != "40.00" || c.Came != "0.00" || !c.line("1").Moved || !c.line("3").Moved || !c.line("4").Apart || c.category("food").Spent != "40.00" {
		t.Errorf("%+v", c)
	}
	f := made(t, p, "2027-01-01", "2027-01-12")
	if m := f.Months[0]; m.Saved != "100.00" || m.In != "0.00" || m.Moved != "0.00" {
		t.Errorf("month: %+v", m)
	}
}

// Whatever happened, a month's closing is its opening with what came in,
// went out, was saved and moved, and the days join up.
func TestActualAddsUp(t *testing.T) {
	r := rand.New(rand.NewSource(83))
	for n := range 300 {
		var lines []ActualLine
		for i := range r.Intn(40) {
			l := at(fmt.Sprint(i), fmt.Sprintf("%s-%02d", []string{"2026-11", "2026-12", "2027-01"}[r.Intn(3)], 1+r.Intn(12)), fmt.Sprint(r.Intn(400)-250), []string{"City Power", "Corner Grocery", "", "Rent"}[r.Intn(4)], []string{"Food and drink", "", "Income"}[r.Intn(3)])
			l.Account = []string{"a", "a", "c", "s"}[r.Intn(4)]
			l.Pending = r.Intn(9) == 0
			l.Said = []string{"", "", "", "food", NotCounted}[r.Intn(5)]
			l.Planned = []string{"", "", "", NotPlanned, "line:power_2027-01-04", "line:rent_2027-01-14", "pay:job_2026-12-28"}[r.Intn(7)]
			lines = append(lines, l)
		}
		p := lived(lines...)
		p.Actual.Rules = []Rule{{Says: "corner", Category: "fun"}}
		from := []string{"2026-11-01", "2026-12-10", "2027-01-01", "2027-02-01"}[r.Intn(4)]
		f := made(t, p, from, "2027-04-30")
		var before string
		for i, m := range f.Months {
			sum, _ := decimal.Parse(m.Opening)
			for _, x := range []struct {
				v    string
				sign int64
			}{{m.In, 1}, {m.Out, -1}, {m.Saved, -1}, {m.Moved, 1}} {
				c, err := decimal.Parse(x.v)
				if err != nil {
					t.Fatal(err)
				}
				if x.sign < 0 {
					sum.Sub(sum, c)
				} else {
					sum.Add(sum, c)
				}
			}
			if got := decimal.String(sum, 2); got != m.Closing || i > 0 && m.Opening != before {
				t.Fatalf("run %d, %s: opening %s makes %s, closing %s (%s before)", n, m.Month, m.Opening, got, m.Closing, before)
			}
			before = m.Closing
		}
		if f.Days[len(f.Days)-1].Balance != f.Closing {
			t.Fatal("the last day is not the closing")
		}
		if from < "2027-01-12" && on(t, f, "2027-01-12") != f.Balance {
			t.Fatalf("run %d: the join is %s, the balance %s", n, on(t, f, "2027-01-12"), f.Balance)
		}
	}
}

// A bank connected as a budget is begun gives months from before it: what
// was spent then is beside the first month planned, which says so.
func TestAMonthBeforeThePlan(t *testing.T) {
	p := lived(at("f", "2027-01-05", "-90", "Corner Market", "food"))
	for i := range p.Lines {
		p.Lines[i].Start = "2027-02" + p.Lines[i].Start[7:]
	}
	c := compared(t, p, "2027-01")
	eq(t, "beside", []string{c.Beside, c.Planned, c.Spent}, []string{"2027-02", "1570.00", "90.00"})
	f := c.category("food")
	eq(t, "food", []string{f.Planned, f.Spent, f.Left}, []string{"310.00", "90.00", "220.00"})
	for _, i := range c.Items {
		eq(t, i.Name+" is no bill of January's", i.Kind, "pay")
	}
	eq(t, "in the month it begins", compared(t, p, "2027-02").Beside, "")
	p.Lines = nil
	eq(t, "with nothing planned", compared(t, p, "2027-01").Beside, "")
}
