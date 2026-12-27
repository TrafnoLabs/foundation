package statement

import (
	"encoding/csv"
	"fmt"
	"math/big"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/decimal"
)

func table(t *testing.T, s string) [][]string {
	t.Helper()
	r := csv.NewReader(strings.NewReader(strings.TrimSpace(s)))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func brief(f File) string {
	var out []string
	for _, l := range f.Lines {
		out = append(out, fmt.Sprintf("%s %s %s", l.Date, l.Amount, l.Description))
	}
	return strings.Join(out, "\n")
}

// Files as banks write them, each read with nothing said about it.
func TestReadBanksFiles(t *testing.T) {
	for _, c := range []struct {
		name, file, want string
		card             bool
		check            func(*testing.T, File)
	}{
		{name: "one signed amount, newest first, with a balance", file: `
Details,Posting Date,Description,Amount,Type,Balance,Check or Slip #
DEBIT,12/03/2026,"ETSY  FEES",-12.50,ACH,1087.50,
CREDIT,12/01/2026,PAYMENT FROM ADA,100.00,ACH,1100.00,
DEBIT,11/30/2026,COFFEE,-4.00,CARD,1000.00,`,
			want: "2026-11-30 -4.00 COFFEE\n2026-12-01 100.00 PAYMENT FROM ADA\n2026-12-03 -12.50 ETSY FEES",
			check: func(t *testing.T, f File) {
				if len(f.Closings) != 1 || f.Closings[0] != (Closing{"2026-11", "1000.00"}) {
					t.Errorf("closings %+v", f.Closings)
				}
				if f.Opening != "1004.00" {
					t.Errorf("opening %q", f.Opening)
				}
				if f.Lines[2].Balance != "1087.50" || f.In != "100.00" || f.Out != "16.50" {
					t.Errorf("balance %q, in %s, out %s", f.Lines[2].Balance, f.In, f.Out)
				}
			}},
		{name: "a preamble, two amount columns, the day first, a total", file: `
Account name:,Current account
Sort code:,00-00-00

Date,Type,Details,Paid out,Paid in,Balance
13/01/2026,DD,Rent,"£1,200.00",,£300.00
14/01/2026,BGC,Client Ltd,,"£2,000.50","£2,300.50"
,,Total,"£1,200.00","£2,000.50",`,
			want: "2026-01-13 -1200.00 Rent\n2026-01-14 2000.50 Client Ltd",
			check: func(t *testing.T, f File) {
				if f.Map.Dates != DayFirst || f.Unsure || f.Map.In != "Paid in" {
					t.Errorf("map %+v unsure %v", f.Map, f.Unsure)
				}
			}},
		{name: "a card that writes spending above zero", card: true, file: `
Date,Description,Amount
01/15/2026,Shop,20.00
01/16/2026,Paper,5.25
01/20/2026,PAYMENT THANK YOU,-25.25`,
			want: "2026-01-15 -20.00 Shop\n2026-01-16 -5.25 Paper\n2026-01-20 25.25 PAYMENT THANK YOU"},
		{name: "a column that says debit or credit", file: `
Booking date,Amount,Credit Debit Indicator,Name
2026-02-01,10.00,Debit,Shop
2026-02-02,30.00,Credit,Ada`,
			want: "2026-02-01 -10.00 Shop\n2026-02-02 30.00 Ada"},
		{name: "no header, semicolons already cut, a comma for the point", file: `
"01.02.2026","Miete","-1.200,50","99,50"
"28.02.2026","Kunde","2.000,00","2.099,50"`,
			want: "2026-02-01 -1200.50 Miete\n2026-02-28 2000.00 Kunde",
			check: func(t *testing.T, f File) {
				if len(f.Closings) != 1 || f.Closings[0].Balance != "2099.50" {
					// the balance column has no name to be known by, so it is not guessed
					if f.Map.Balance != "" {
						t.Errorf("closings %+v", f.Closings)
					}
				}
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := Read("1000", c.card, table(t, c.file), nil)
			if len(f.Missing) > 0 || len(f.Problems) > 0 {
				t.Fatalf("missing %v, problems %v, map %+v", f.Missing, f.Problems, f.Map)
			}
			if got := brief(f); got != c.want {
				t.Fatalf("got\n%s\nwant\n%s\nmap %+v", got, c.want, f.Map)
			}
			if c.check != nil {
				c.check(t, f)
			}
		})
	}
}

func TestReadSaysWhatItCannotTell(t *testing.T) {
	f := Read("1000", false, table(t, "Date,Description,Amount\n"+strings.Repeat("01/02/2026,Shop,5.00\n", 8)+"03/04/2026,Shop,x5\n31.31.2026,Shop,1.00"), nil)
	if len(f.Problems) != 2 || f.Problems[0].Row != 10 || !f.Unsure {
		t.Fatalf("problems %+v unsure %v", f.Problems, f.Unsure)
	}
	f = Read("1000", false, table(t, "Date,Description,Amount\n01/02/2026,Shop,5.00"), &Map{Date: "Date", Description: "Description", Amount: "Amount", Dates: DayFirst})
	if f.Unsure || f.Lines[0].Date != "2026-02-01" {
		t.Fatalf("%+v", f)
	}
	f = Read("1000", false, table(t, "One,Two\nhello,there"), nil)
	if len(f.Lines) != 0 || !slices.Contains(f.Missing, "date") || !slices.Contains(f.Missing, "amount") {
		t.Fatalf("%+v", f)
	}
	if f = Read("1000", false, nil, nil); len(f.Lines) != 0 {
		t.Fatal("lines from nothing")
	}
}

func TestAmounts(t *testing.T) {
	for in, want := range map[string]string{"$1,234.56": "1234.56", "(45.00)": "-45.00", "1.234,56": "1234.56", "1 234,5": "1234.50", "45.00-": "-45.00", "−3": "-3.00",
		"45.00 DR": "-45.00", "45.00 CR": "45.00", "USD 7": "7.00", "1,234": "1234.00", "1.234": "1234.00", ".5": "0.50", "12.5000": "12.50", "1,234,567.8": "1234567.80", "-$5.10": "-5.10", "12,34": "12.34"} {
		v, ok, err := parseAmount(in)
		if err != nil || !ok || decimal.String(v, 2) != want {
			t.Errorf("%q = %v %v %v, want %s", in, v, ok, err, want)
		}
	}
	for _, in := range []string{"x5", "1.2345", "--5", "5/6", "hello", "-", "$", "1-2"} {
		if v, _, err := parseAmount(in); err == nil {
			t.Errorf("%q read as %v", in, v)
		}
	}
}

// The same file twice, one that overlaps it and two identical coffees.
func TestIDsHoldAcrossFiles(t *testing.T) {
	ids := func(s string) []string {
		var out []string
		for _, l := range Read("1000", false, table(t, "Date,Description,Amount\n"+s), nil).Lines {
			out = append(out, l.ID)
		}
		return out
	}
	coffee := "2026-03-01,Coffee,-3.50\n"
	a := ids(coffee + coffee + "2026-03-02,Paper,-9.00\n")
	b := ids("2026-03-05,Rent,-900.00\n2026-03-02,PAPER ,-9\n" + coffee + coffee)
	if len(a) != 3 || a[0] == a[1] {
		t.Fatalf("two coffees are %v", a)
	}
	if !slices.Equal(a, b[:3]) || len(b) != 4 {
		t.Fatalf("the overlap reads as\n%v\nnot\n%v", b, a)
	}
	if x := Read("2200", false, table(t, "Date,Description,Amount\n"+coffee), nil).Lines[0].ID; x == a[0] {
		t.Fatal("two accounts share a line's id")
	}
}

func TestMatch(t *testing.T) {
	line := func(id, date, amount, desc string) Line {
		return Line{ID: id, Date: date, Amount: amount, Description: desc}
	}
	got, err := Match([]Line{
		line("one", "2026-03-10", "-20.00", "ETSY.COM fees"), line("far", "2026-03-20", "-20.00", "x"),
		line("c1", "2026-03-01", "-3.50", "Coffee"), line("c2", "2026-03-01", "-3.50", "Coffee"),
		line("two", "2026-03-10", "50.00", "Ada Lovelace"), line("inv", "2026-03-11", "120.00", "Transfer"), line("dr", "2026-03-11", "-7.25", "Post office")},
		[]Entry{{ID: "e1", Date: "2026-03-06", Net: "-20", Label: "Etsy"}, {ID: "k2", Date: "2026-03-02", Net: "-3.5"}, {ID: "k1", Date: "2026-03-01", Net: "-3.50"},
			{ID: "p1", Date: "2026-03-09", Net: "50.00", Label: "Payment from Bob"}, {ID: "p2", Date: "2026-03-12", Net: "50.00", Label: "Payment from Lovelace"}},
		[]Draft{{ID: "x1", Kind: "expense", Date: "2026-03-10", Net: "-7.25", Label: "Stamps", Ready: true}},
		[]Invoice{{ID: "i1", Date: "2026-01-05", Balance: "120.00", Label: "INV-1"}, {ID: "i2", Date: "2026-04-05", Balance: "120.00", Label: "INV-2"}},
		[]Rule{{ID: "a", Words: "etsy", Category: "6800"}, {ID: "b", Words: "etsy.com  FEES", Category: "6810"}})
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Matched{}
	for _, m := range got {
		by[m.ID] = m
	}
	if by["one"].Suggest != "e1" || by["one"].Rule == nil || by["one"].Rule.ID != "b" {
		t.Errorf("one: %+v", by["one"])
	}
	if len(by["far"].Candidates) != 0 {
		t.Errorf("far: %+v", by["far"])
	}
	if by["c1"].Suggest != "k1" || by["c2"].Suggest != "k2" {
		t.Errorf("coffees: %q %q", by["c1"].Suggest, by["c2"].Suggest)
	}
	if m := by["two"]; m.Suggest != "" || len(m.Candidates) != 2 || m.Candidates[0].ID != "p2" {
		t.Errorf("two: %+v", m)
	}
	if m := by["inv"]; len(m.Candidates) != 1 || m.Candidates[0].ID != "i1" || m.Suggest != "" {
		t.Errorf("inv: %+v", m)
	}
	if m := by["dr"]; len(m.Candidates) != 1 || m.Candidates[0].Kind != IsDraft || m.Suggest != "" {
		t.Errorf("dr: %+v", m)
	}
}

// However the lines and the entries fall, no entry is suggested twice and
// each suggestion is exact.
func TestSuggestionsAreOneToOne(t *testing.T) {
	r := rand.New(rand.NewSource(55))
	for range 500 {
		var lines []Line
		var entries []Entry
		net := map[string]Entry{}
		day := func() string { return fmt.Sprintf("2026-05-%02d", 1+r.Intn(28)) }
		amount := func() string { return fmt.Sprintf("%d.00", r.Intn(4)-6) }
		for i := range r.Intn(12) {
			lines = append(lines, Line{ID: fmt.Sprint("l", i), Date: day(), Amount: amount()})
		}
		for i := range r.Intn(12) {
			e := Entry{ID: fmt.Sprint("e", i), Date: day(), Net: amount()}
			entries, net[e.ID] = append(entries, e), e
		}
		got, err := Match(lines, entries, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		used := map[string]bool{}
		for _, m := range got {
			if m.Suggest == "" {
				continue
			}
			d, _ := apart(m.Date, net[m.Suggest].Date)
			if used[m.Suggest] || d > Window || net[m.Suggest].Net != m.Amount {
				t.Fatalf("%+v suggested %+v (used %v)", m, net[m.Suggest], used[m.Suggest])
			}
			used[m.Suggest] = true
		}
	}
}

// Whatever is matched, left out, extra or missing, the parts add up to the
// difference; and it is zero exactly when they are.
func TestCheckExplainsEveryCent(t *testing.T) {
	r := rand.New(rand.NewSource(1955))
	zero := 0
	for n := range 3000 {
		type entry struct{ day, amount int }
		type item struct {
			day, amount int
			status      string
			entry       int // its entry's day
		}
		const end = 60
		clean := n%2 == 0
		var lines []item
		var books []entry
		started := r.Intn(3) * 500 // what the account held before
		if clean || r.Intn(2) == 0 {
			books = append(books, entry{0, started})
		}
		for range 1 + r.Intn(20) {
			l := item{day: 10 + r.Intn(80), amount: r.Intn(4001) - 2000, status: "matched"}
			if !clean {
				l.status = []string{"matched", "matched", "open", "ignored"}[r.Intn(4)]
			}
			if l.status == "matched" {
				l.entry = l.day + r.Intn(11) - 5
				if clean {
					l.entry = l.day
				}
				books = append(books, entry{l.entry, l.amount})
			}
			lines = append(lines, l)
		}
		if !clean {
			for range r.Intn(4) {
				books = append(books, entry{r.Intn(90), r.Intn(999) - 500})
			}
		}
		from := lines[0].day
		for _, l := range lines {
			from = min(from, l.day)
		}
		if from > end {
			continue
		}
		sum := func(is func(item) bool) string {
			t := 0
			for _, l := range lines {
				if is(l) {
					t += l.amount
				}
			}
			return decimal.String(big.NewRat(int64(t), 100), 2)
		}
		ledger := func(is func(int) bool) string {
			t := 0
			for _, e := range books {
				if is(e.day) {
					t += e.amount
				}
			}
			return decimal.String(big.NewRat(int64(t), 100), 2)
		}
		short := 0
		if !clean {
			short = r.Intn(2) * 700
		}
		held := started + short
		for _, l := range lines {
			if l.day <= end {
				held += l.amount
			}
		}
		s := Sums{Ledger: ledger(func(d int) bool { return d <= end }), Lines: sum(func(l item) bool { return l.day <= end }), Month: sum(func(l item) bool { return l.day <= end && l.day > 30 }),
			Open: sum(func(l item) bool { return l.day <= end && l.status == "open" }), Ignored: sum(func(l item) bool { return l.day <= end && l.status == "ignored" }),
			Later:   sum(func(l item) bool { return l.day <= end && l.status == "matched" && l.entry > end }),
			Earlier: sum(func(l item) bool { return l.day > end && l.status == "matched" && l.entry <= end }),
			Before:  ledger(func(d int) bool { return d < from }), BeforeMatched: sum(func(l item) bool { return l.status == "matched" && l.entry < from }),
			Closing: decimal.String(big.NewRat(int64(held), 100), 2), Known: decimal.String(big.NewRat(int64(started), 100), 2), KnownLines: "0"}
		got, err := Check(s)
		if err != nil {
			t.Fatal(err)
		}
		total := new(big.Rat)
		allZero := true
		for i, v := range []string{got.Start, got.Missing, got.Open, got.Ignored, got.Later, got.Earlier, got.Extra} {
			x, _ := decimal.Parse(v)
			allZero = allZero && x.Sign() == 0
			if i >= 5 {
				x.Neg(x)
			}
			total.Add(total, x)
		}
		if decimal.String(total, 2) != got.Difference {
			t.Fatalf("the parts add up to %s, not %s: %+v", decimal.String(total, 2), got.Difference, got)
		}
		if got.Missing != decimal.String(big.NewRat(int64(short), 100), 2) {
			t.Fatalf("missing %s, not %d", got.Missing, short)
		}
		if clean && !(got.Agrees && allZero) {
			t.Fatalf("everything is matched and yet %+v from %+v", got, s)
		}
		if got.Agrees {
			zero++
		}
	}
	if zero < 1000 {
		t.Fatalf("only %d agreed", zero)
	}
}

func TestCheckWithoutABalance(t *testing.T) {
	r, err := Check(Sums{Ledger: "5.00", Lines: "5.00", Month: "5.00"})
	if err != nil || r.Known || r.Agrees || r.Ledger != "5.00" {
		t.Fatalf("%+v %v", r, err)
	}
	r, _ = Check(Sums{Ledger: "105.00", Lines: "5.00", Month: "5.00", Before: "100.00", Known: "102.00", KnownLines: "2.00"})
	if !r.Worked || r.Closing != "105.00" || !r.Agrees {
		t.Fatalf("%+v", r)
	}
}
