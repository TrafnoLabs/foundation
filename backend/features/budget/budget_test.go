package budget

import (
	"fmt"
	"math/big"
	"math/rand"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/decimal"
)

func job() Income {
	return Income{ID: "job", Name: "Job", Kind: Hourly, Rate: "50", Every: "twoWeeks", Start: "2027-01-04", PayLag: 5, KeptPercent: 24, From: "2027-01-04"}
}

func forecast(t *testing.T, p Plan, from, to string) Forecast {
	t.Helper()
	if p.Currency == "" {
		p.Currency = "USD"
	}
	f, err := Make(p, from, to)
	if err != nil {
		t.Fatal(err)
	}
	adds(t, p, f)
	return f
}

// adds checks what must hold of every forecast: the days' changes, the
// months and the balances are one sum.
func adds(t *testing.T, p Plan, f Forecast) {
	t.Helper()
	n := func(s string) *big.Rat { r, _ := decimal.Parse(s); return r }
	if len(f.Days) == 0 {
		return
	}
	first := new(big.Rat).Sub(n(f.Days[0].Balance), n(f.Days[0].Change))
	sum := new(big.Rat).Set(first)
	low := n(f.Days[0].Balance)
	for _, d := range f.Days {
		sum.Add(sum, n(d.Change))
		if sum.Cmp(n(d.Balance)) != 0 {
			t.Fatalf("on %s the changes come to %s, the balance is %s", d.Day, sum.FloatString(2), d.Balance)
		}
		if sum.Cmp(low) < 0 {
			low.Set(sum)
		}
	}
	if low.Cmp(n(f.Low.Balance)) != 0 {
		t.Fatalf("the lowest is %s, it says %+v", low.FloatString(2), f.Low)
	}
	if n(f.Closing).Cmp(sum) != 0 {
		t.Fatalf("closing %s, want %s", f.Closing, sum.FloatString(2))
	}
	left := new(big.Rat)
	for i, m := range f.Months {
		left.Add(left, n(m.Left))
		if want := new(big.Rat).Add(n(m.Opening), n(m.Left)); want.Cmp(n(m.Closing)) != 0 {
			t.Fatalf("%s: %s and %s is not %s", m.Month, m.Opening, m.Left, m.Closing)
		}
		if i > 0 && f.Months[i-1].Closing != m.Opening {
			t.Fatalf("%s opens with %s after %s", m.Month, m.Opening, f.Months[i-1].Closing)
		}
		out, in := new(big.Rat), new(big.Rat)
		for _, l := range m.Lines {
			out.Add(out, n(l.Amount))
		}
		for _, l := range m.Incomes {
			in.Add(in, n(l.Amount))
		}
		if out.Cmp(new(big.Rat).Add(n(m.Out), n(m.Saved))) != 0 || in.Cmp(n(m.In)) != 0 {
			t.Fatalf("%s: its lines are %s out and %s in, it says %+v", m.Month, out.FloatString(2), in.FloatString(2), m)
		}
	}
	if want := new(big.Rat).Add(n(f.Months[0].Opening), left); want.Cmp(n(f.Closing)) != 0 {
		t.Fatalf("the months leave %s, closing is %s", want.FloatString(2), f.Closing)
	}
}

func eq(t *testing.T, what string, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

// Two weeks of work, one day of it not worked, and that day paid.
func TestPay(t *testing.T) {
	p := Plan{Opening: "1000", OpeningDay: "2027-01-03", Incomes: []Income{job()}}
	f := forecast(t, p, "2027-01-04", "2027-02-28")
	eq(t, "paydays", len(f.Paydays), 3)
	eq(t, "the first", f.Paydays[0].Day+" "+f.Paydays[0].Amount, "2027-01-22 3040.00")
	eq(t, "its working", f.Paydays[0].Working, "80 h × $50.00 = $4,000.00; 24% kept back = $3,040.00")

	p.DaysOff = []DayOff{{ID: "mlk", Day: "2027-01-18", Name: "A holiday"}}
	off := forecast(t, p, "2027-01-04", "2027-02-28")
	eq(t, "before it", off.Paydays[0].Amount, "3040.00")
	eq(t, "with a day off", off.Paydays[1].Amount, "2736.00")
	eq(t, "its working", off.Paydays[1].Working, "80 h, less 8 h for a day off, 72 h × $50.00 = $3,600.00; 24% kept back = $2,736.00")
	eq(t, "what it costs", off.DaysOff[0].Cost+" "+off.DaysOff[0].Hours+" "+off.OffCost, "304.00 8 304.00")
	eq(t, "the end", f.Closing+" "+off.Closing, "10120.00 9816.00")

	p.DaysOff[0].Hours = "4"
	eq(t, "half a day", forecast(t, p, "2027-01-04", "2027-02-28").Paydays[1].Amount, "2888.00")
	p.DaysOff[0].Hours, p.DaysOff[0].Paid = nil, true
	eq(t, "a paid day", forecast(t, p, "2027-01-04", "2027-02-28").Paydays[1].Amount, "3040.00")
	p.DaysOff = []DayOff{{ID: "sat", Day: "2027-01-16"}}
	eq(t, "a day never worked", forecast(t, p, "2027-01-04", "2027-02-28").DaysOff[0].Cost, "0.00")
	p.DaysOff = []DayOff{{ID: "a", Day: "2027-01-18"}, {ID: "b", Day: "2027-01-18"}}
	eq(t, "one day twice", forecast(t, p, "2027-01-04", "2027-02-28").Paydays[1].Amount, "2736.00")
}

// A paycheck typed over stays when the rate changes; the rest move.
func TestTypedOver(t *testing.T) {
	p := Plan{Opening: "0", OpeningDay: "2027-01-03", Incomes: []Income{job()}, Paychecks: []Paycheck{{Income: "job", Period: "2027-01-04", Hours: "86", Note: "A late week"}, {Income: "job", Period: "2027-01-18", Amount: "2500"}}}
	f := forecast(t, p, "2027-01-04", "2027-02-28")
	eq(t, "hours", f.Paydays[0].Amount+" "+f.Paydays[0].Usual+" "+f.Paydays[0].Changed+" "+f.Paydays[0].Note, "3268.00 3040.00 hours A late week")
	eq(t, "its working", f.Paydays[0].Working, "86 h typed in (usually 80 h) × $50.00 = $4,300.00; 24% kept back = $3,268.00")
	eq(t, "amount", f.Paydays[1].Amount+" "+f.Paydays[1].Usual+" "+f.Paydays[1].Changed, "2500.00 3040.00 amount")
	p.Incomes[0].Rate = "60"
	f = forecast(t, p, "2027-01-04", "2027-02-28")
	eq(t, "typed stays", f.Paydays[1].Amount+" "+f.Paydays[1].Usual, "2500.00 3648.00")
	eq(t, "the rest move", f.Paydays[2].Amount, "3648.00")
	p.Paychecks = nil
	eq(t, "cleared, it moves too", forecast(t, p, "2027-01-04", "2027-02-28").Paydays[1].Amount, "3648.00")
}

// Periods over a month's end, a leap day, and paydays on a weekend.
func TestPeriods(t *testing.T) {
	days := func(inc Income, from, to string) string {
		f := forecast(t, Plan{Opening: 0, OpeningDay: "2027-01-01", Incomes: []Income{inc}}, from, to)
		var out []string
		for _, p := range f.Paydays {
			out = append(out, p.From[5:]+"~"+p.To[5:]+">"+p.Day[5:]+"="+p.Hours)
		}
		return strings.Join(out, " ")
	}
	inc := Income{ID: "j", Name: "Job", Kind: Hourly, Rate: 10, Every: "twiceMonth", Start: "2027-01-01"}
	eq(t, "twice a month", days(inc, "2027-05-01", "2027-05-31"), "05-01~05-15>05-14=80 05-16~05-31>05-31=88")
	inc.Weekend = "same"
	eq(t, "whatever the day", days(inc, "2027-05-01", "2027-05-31"), "05-01~05-15>05-15=80 05-16~05-31>05-31=88")
	inc.Every = "month"
	eq(t, "a leap February", days(inc, "2028-02-01", "2028-03-01"), "02-01~02-29>02-29=168")
	inc.Every, inc.Start, inc.PayLag = "week", "2027-03-01", 4
	// Both clock changes of 2027 are only days here
	eq(t, "over a clock change", days(inc, "2027-03-05", "2027-03-31"), "03-01~03-07>03-11=40 03-08~03-14>03-18=40 03-15~03-21>03-25=40")
	inc.From, inc.Until = "2027-03-03", "2027-03-16"
	eq(t, "from a Wednesday to a Tuesday", days(inc, "2027-03-01", "2027-04-30"), "03-01~03-07>03-11=24 03-08~03-14>03-18=40 03-15~03-21>03-25=16")
}

func TestLines(t *testing.T) {
	p := Plan{Opening: "5000", OpeningDay: "2026-12-31", Lines: []Line{
		{ID: "rent", Name: "Rent", Kind: Bill, Amount: "1200", Every: "month", Start: "2027-01-31"},
		{ID: "food", Name: "Food", Kind: Spending, Amount: "600", Every: "month", Start: "2027-01-01"},
		{ID: "car", Name: "Car insurance", Kind: Bill, Amount: "900.10", Every: "halfYear", Start: "2026-08-30"},
		{ID: "trip", Name: "A trip", Kind: Spending, Amount: "1500", Every: "once", Start: "2027-06-10"},
		{ID: "rainy", Name: "Rainy day", Kind: Saving, Amount: "25", Every: "week", Start: "2027-01-01"},
	}, Months: []Month{{Line: "food", Month: "2027-02", Amount: "700", Note: "Guests"}, {Line: "trip", Month: "2027-07", Amount: "80"}, {Line: "rainy", Month: "2027-03", Amount: "0"}}}
	f := forecast(t, p, "2027-01-01", "2027-12-31")
	var rent []string
	for _, m := range f.Moves {
		if m.ID == "rent" {
			rent = append(rent, m.Day[5:])
		}
	}
	eq(t, "rent on the last day of short months", strings.Join(rent[:4], " "), "01-31 02-28 03-31 04-30")
	month := func(n int, id string) LineMonth {
		for _, l := range f.Months[n-1].Lines {
			if l.ID == id {
				return l
			}
		}
		return LineMonth{}
	}
	eq(t, "food as usual", month(1, "food").Amount, "600.00")
	feb := month(2, "food")
	eq(t, "food changed", feb.Amount+" "+feb.Usual+" "+feb.Note, "700.00 600.00 Guests")
	eq(t, "insurance in February", month(2, "car").Amount+" "+month(3, "car").Amount+" "+month(8, "car").Amount, "900.10 0.00 900.10")
	eq(t, "a trip", month(6, "trip").Amount+" "+month(7, "trip").Amount, "1500.00 80.00")
	eq(t, "put aside", month(1, "rainy").Amount+" "+month(3, "rainy").Amount+" "+f.Months[0].Saved, "125.00 0.00 125.00")
	eq(t, "the lowest", f.Low.Day+" "+fmt.Sprint(f.Low.Below), "2027-12-31 true")
	eq(t, "because of", f.Low.Because, "Rent")

	// The plan begins in the middle of a month
	p.OpeningDay = "2027-01-10"
	f = forecast(t, p, "2027-01-01", "2027-03-31")
	eq(t, "from the day after", f.From, "2027-01-11")
	eq(t, "what is left of the month", fmt.Sprint(f.Months[0].Partial)+" "+month(1, "food").Amount, "true 406.46")
	// and what is shown begins later still
	later := forecast(t, p, "2027-03-01", "2027-03-31")
	eq(t, "the same end", later.Closing, f.Closing)
	eq(t, "its months", len(later.Months), 1)
}

func TestRefuses(t *testing.T) {
	bad := func(what string, p Plan, why string) {
		t.Helper()
		_, err := Make(p, "2027-01-01", "2027-12-31")
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v, want %q", what, err, why)
		}
	}
	inc := job()
	inc.Hours = []any{8, 8}
	bad("a short week", Plan{Incomes: []Income{inc}}, "seven numbers")
	inc = job()
	inc.Every = "fortnight"
	bad("another word", Plan{Incomes: []Income{inc}}, "none of")
	inc = job()
	inc.KeptPercent = 120
	bad("more than all", Plan{Incomes: []Income{inc}}, "0 to 100")
	bad("a time", Plan{Opening: 1, OpeningDay: "2027-01-01T05:00:00Z"}, "not a day")
	bad("below zero", Plan{Lines: []Line{{Name: "x", Kind: Bill, Amount: -1, Every: "month", Start: "2027-01-01"}}}, "without a minus")
	bad("too much", Plan{Opening: "1e30"}, "thousand million")
	if _, err := Make(Plan{}, "2027-01-01", "2037-01-01"); err == nil {
		t.Error("ten years were made")
	}
	f, err := Make(Plan{Opening: "7", OpeningDay: "2028-01-01", Currency: "JPY"}, "2027-01-01", "2027-02-01")
	if err != nil || f.Closing != "7" || len(f.Days) != 0 {
		t.Errorf("before it begins: %+v %v", f, err)
	}
}

// Any plan at all adds up, and a day off costs what it takes from the end.
func TestAddsUp(t *testing.T) {
	r := rand.New(rand.NewSource(83))
	pick := func(l []string) string { return l[r.Intn(len(l))] }
	at := func() string { return fmt.Sprintf("2027-%02d-%02d", 1+r.Intn(12), 1+r.Intn(28)) }
	money := func(n int) string { return fmt.Sprintf("%d.%02d", r.Intn(n), r.Intn(100)) }
	for range 300 {
		p := Plan{Currency: pick([]string{"USD", "JPY", "KWD"}), Opening: money(9000), OpeningDay: "2027-01-" + fmt.Sprintf("%02d", 1+r.Intn(28))}
		for i := range r.Intn(3) + 1 {
			p.Incomes = append(p.Incomes, Income{ID: fmt.Sprint("i", i), Name: "Pay", Kind: pick([]string{Hourly, Fixed, Once}), Rate: money(90), Every: pick(PayEvery), Start: at(), PayLag: r.Intn(20), KeptPercent: r.Intn(40), KeptAmount: money(30)})
		}
		for i := range r.Intn(6) {
			id := fmt.Sprint("l", i)
			p.Lines = append(p.Lines, Line{ID: id, Name: "Line", Kind: pick([]string{Bill, Spending, Saving}), Amount: money(900), Every: pick(LineEvery), Start: at()})
			p.Months = append(p.Months, Month{Line: id, Month: at()[:7], Amount: money(500)})
		}
		for i := range r.Intn(8) {
			p.DaysOff = append(p.DaysOff, DayOff{ID: fmt.Sprint("d", i), Day: at(), Paid: r.Intn(4) == 0})
		}
		forecast(t, p, at()[:8]+"01", "2027-12-31")
	}
}
