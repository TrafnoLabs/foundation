// Package budget is the maths of a personal budget (forge 83a-1): what each
// paycheck is expected to be from a rate, usual hours and days off, and what
// is left in the account on every day of the plan. It is pure: the same plan
// gives the same forecast, and nothing here reads a record or a clock.
//
// Amounts come in as decimals and are held in the currency's smallest unit,
// rounded half up once where they are worked out, so that days, months and
// totals always add up. Days are plain dates in the plan's own zone.
package budget

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/decimal"
)

// Plan is what a forecast is worked out from.
type Plan struct {
	Currency   string     `json:"currency"`
	Opening    any        `json:"opening"`    // what is in the account
	OpeningDay string     `json:"openingDay"` // at the end of this day
	Incomes    []Income   `json:"incomes"`
	DaysOff    []DayOff   `json:"daysOff"`
	Paychecks  []Paycheck `json:"paychecks"`
	Lines      []Line     `json:"lines"`
	Months     []Month    `json:"months"`
	// Actual is what the budget's banks gave (forge 83b-2): what is in the
	// account is then theirs, and Opening is not used.
	Actual *Actual `json:"actual"`
}

// The kinds of income.
const (
	Hourly = "hourly" // a rate for the hours worked in a period
	Fixed  = "fixed"  // the same every period, whatever is worked
	Once   = "once"   // one amount on one day
)

// Income is one source of money coming in.
type Income struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Rate   any    `json:"rate"`   // for an hour, a period, or the one amount
	Hours  []any  `json:"hours"`  // usual hours, Monday first; 8 on weekdays when empty
	Every  string `json:"every"`  // week, twoWeeks, twiceMonth or month
	Start  string `json:"start"`  // the first day of any one period; the day itself for once
	PayLag any    `json:"payLag"` // days from a period's last day to its payday
	// Weekend is what happens to a payday on a weekend: before (the
	// Friday, the default) or same.
	Weekend     string `json:"weekend"`
	KeptPercent any    `json:"keptPercent"` // kept back from each, in percent
	KeptAmount  any    `json:"keptAmount"`  // and this much besides
	From        string `json:"from"`
	Until       string `json:"until"`
}

// DayOff is a day, or part of one, not worked.
type DayOff struct {
	ID    string `json:"id"`
	Day   string `json:"day"`
	Hours any    `json:"hours"` // hours not worked; the whole day when empty
	Paid  bool   `json:"paid"`
	Name  string `json:"name"`
}

// Paycheck is one paycheck somebody typed over: its hours, or what arrives.
type Paycheck struct {
	Income string `json:"income"`
	Period string `json:"period"` // the period's first day
	Hours  any    `json:"hours"`
	Amount any    `json:"amount"`
	Note   string `json:"note"`
}

// The kinds of line.
const (
	Bill     = "bill"
	Spending = "spending" // spread over the days, not paid on one
	Saving   = "saving"
)

// Line is money going out, or put aside.
type Line struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Kind     string `json:"kind"`
	Amount   any    `json:"amount"`
	Every    string `json:"every"` // once, week, twoWeeks, fourWeeks, month, twoMonths, quarter, halfYear or year
	Start    string `json:"start"` // the first day it falls on
	Until    string `json:"until"`
}

// Month is a line in one month where it differs from the usual.
type Month struct {
	Line   string `json:"line"`
	Month  string `json:"month"` // 2027-06
	Amount any    `json:"amount"`
	Note   string `json:"note"`
}

// PayEvery and LineEvery are how often money may come and go.
var (
	PayEvery  = []string{"week", "twoWeeks", "twiceMonth", "month"}
	LineEvery = []string{"once", "week", "twoWeeks", "fourWeeks", "month", "twoMonths", "quarter", "halfYear", "year"}
)

// Payday is one paycheck, expected or typed over, with how it was made.
type Payday struct {
	ID         string `json:"id"` // <income>_<period>
	Income     string `json:"income"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Day        string `json:"day"`
	From       string `json:"from"` // the period it pays for
	To         string `json:"to"`
	UsualHours string `json:"usualHours,omitempty"`
	HoursOff   string `json:"hoursOff,omitempty"`
	Hours      string `json:"hours,omitempty"`
	Rate       string `json:"rate,omitempty"`
	Gross      string `json:"gross,omitempty"`
	Kept       string `json:"kept,omitempty"`
	Amount     string `json:"amount"`         // what arrives
	Usual      string `json:"usual"`          // what it is worked out to be
	Changed    string `json:"changed"`        // hours or amount, when typed over; else empty
	Note       string `json:"note,omitempty"` // of whoever typed it over
	DaysOff    int    `json:"daysOff"`
	Working    string `json:"working"`
	Came       string `json:"came,omitempty"` // what arrived, once it is known (forge 83b-2)
	CameDay    string `json:"cameDay,omitempty"`
	cents      int64
	usual      int64
	day        time.Time
}

// Move is money in or out on one day. Spending spread over days is no move.
type Move struct {
	Day    string `json:"day"`
	Kind   string `json:"kind"` // pay, bill, spending or saving
	ID     string `json:"id"`
	Name   string `json:"name"`
	Amount string `json:"amount"` // below zero for money out
	cents  int64
}

// Day is the balance at the end of a day.
type Day struct {
	Day     string `json:"day"`
	Balance string `json:"balance"`
	Change  string `json:"change"`
	cents   int64
}

// LineMonth is one line's part of one month.
type LineMonth struct {
	ID      string `json:"id"`
	Amount  string `json:"amount"`
	Usual   string `json:"usual"`
	Changed bool   `json:"changed"`
	Note    string `json:"note,omitempty"`
	// Whole and WholeUsual are of the whole month, also where the plan
	// begins or ends in it (forge 83c-1).
	Whole      string `json:"-"`
	WholeUsual string `json:"-"`
	cents      int64
}

// IncomeMonth is what one source brings in one month.
type IncomeMonth struct {
	ID     string `json:"id"`
	Amount string `json:"amount"`
	cents  int64
}

// MonthSum is one month of the plan.
type MonthSum struct {
	Month   string        `json:"month"`
	Partial bool          `json:"partial"` // it begins or ends inside the month
	Opening string        `json:"opening"`
	In      string        `json:"in"`
	Out     string        `json:"out"` // bills and spending
	Saved   string        `json:"saved"`
	Left    string        `json:"left"`
	Moved   string        `json:"moved,omitempty"` // in and out that is neither, from the bank
	Closing string        `json:"closing"`
	Low     string        `json:"low"` // the least on any day of it
	LowDay  string        `json:"lowDay"`
	Incomes []IncomeMonth `json:"incomes"`
	Lines   []LineMonth   `json:"lines"`

	opening, in, out, saved, moved, closing, low int64
}

// Low is the lowest day, and what brings the balance there.
type Low struct {
	Day     string `json:"day"`
	Balance string `json:"balance"`
	Because string `json:"because"`
	Below   bool   `json:"below"` // below zero
}

// OffCost is what a day off costs.
type OffCost struct {
	ID    string `json:"id"`
	Day   string `json:"day"`
	Name  string `json:"name"`
	Hours string `json:"hours"`
	Paid  bool   `json:"paid"`
	Cost  string `json:"cost"` // of what arrives
	cents int64
}

// Forecast is a plan played forward.
type Forecast struct {
	From     string     `json:"from"`
	To       string     `json:"to"`
	Currency string     `json:"currency"`
	Days     []Day      `json:"days"`
	Months   []MonthSum `json:"months"`
	Paydays  []Payday   `json:"paydays"`
	Moves    []Move     `json:"moves"`
	Low      *Low       `json:"low"`
	DaysOff  []OffCost  `json:"daysOff"`
	OffCost  string     `json:"offCost"` // of all of them
	In       string     `json:"in"`
	Out      string     `json:"out"`
	Saved    string     `json:"saved"`
	Closing  string     `json:"closing"`
	// With a bank connected (forge 83b-2): the last day that is the bank's,
	// what was in the account at its end, and the days before it.
	AsOf    string `json:"asOf,omitempty"`
	Balance string `json:"balance,omitempty"`
	Past    []Day  `json:"past,omitempty"`
}

// pastDays is how many days gone by a forecast shows.
const pastDays = 60

// MaxDays is the longest forecast.
const MaxDays = 3 * 366

// maxAmount keeps sums far from an int64's end.
var maxAmount = big.NewRat(1_000_000_000, 1)

// ErrRange is a forecast over no days, or too many.
var ErrRange = errors.New("give a first and a last day, at most three years apart")

const layout = "2006-01-02"

// ParseDay reads a plain date; a longer text is refused, so that no UTC
// time is cut into the wrong day.
func ParseDay(s string) (time.Time, error) {
	d, err := time.Parse(layout, s)
	if err != nil {
		return d, fmt.Errorf("%q is not a day like 2027-01-31", s)
	}
	return d, nil
}

// Scale is how many digits a currency has after the point.
func Scale(currency string) int {
	switch strings.ToUpper(currency) {
	case "JPY", "KRW", "VND", "CLP", "ISK", "XAF", "XOF", "XPF", "PYG", "UGX", "RWF":
		return 0
	case "KWD", "BHD", "OMR", "JOD", "TND", "IQD", "LYD":
		return 3
	}
	return 2
}

type maker struct {
	plan   Plan
	scale  int
	unit   *big.Rat // smallest units in one
	off    map[string][]DayOff
	typed  map[string]Paycheck
	months map[string]Month
}

// Make plays a plan forward over the days from first to last, both among
// them. Days up to the opening day are left out: what is in the account at
// its end holds them already.
func Make(p Plan, first, last string) (Forecast, error) {
	from, err := ParseDay(first)
	if err != nil {
		return Forecast{}, err
	}
	to, err := ParseDay(last)
	if err != nil {
		return Forecast{}, err
	}
	if to.Before(from) || days(from, to) > MaxDays {
		return Forecast{}, ErrRange
	}
	m := newMaker(p)
	opening, err := m.cents(p.Opening)
	if err != nil {
		return Forecast{}, fmt.Errorf("what is in the account: %w", err)
	}
	b, err := m.books()
	if err != nil {
		return Forecast{}, err
	}
	start := from // the first day that moves the balance
	if b != nil {
		if next := b.asOf.AddDate(0, 0, 1); next.Before(start) {
			start = next
		}
		if days(start, to) > MaxDays {
			return Forecast{}, ErrRange
		}
		opening = b.balance
		if start.Before(b.asOf.AddDate(0, 0, 1)) {
			opening = b.ends(start.AddDate(0, 0, -1))[0]
		}
	} else if p.OpeningDay != "" {
		open, err := ParseDay(p.OpeningDay)
		if err != nil {
			return Forecast{}, err
		}
		start = open.AddDate(0, 0, 1)
		if days(start, to) > MaxDays {
			return Forecast{}, ErrRange
		}
	}
	f := Forecast{Currency: p.Currency, Days: []Day{}, Months: []MonthSum{}, Moves: []Move{}, Paydays: []Payday{}, DaysOff: []OffCost{}}
	if start.After(to) { // nothing is ahead
		f.From, f.To, f.Closing, f.In, f.Out, f.Saved, f.OffCost = day(to), day(to), m.text(opening), m.text(0), m.text(0), m.text(0), m.text(0)
		return f, nil
	}

	pays, err := m.paydays(start, to)
	if err != nil {
		return Forecast{}, err
	}
	change := make([]int64, days(start, to)+1)
	at := func(d time.Time) int { return days(start, d) }
	months, index := m.monthsOf(start, to)
	var moves []Move
	for i, pd := range pays {
		if b != nil {
			if e := b.byRef[payRef(pd.ID)]; e != nil && len(e.lines) > 0 {
				came, on := e.came()
				pays[i].cents, pays[i].Came, pays[i].CameDay = came, m.text(came), on
				continue // among the bank's lines
			}
			if e := b.byRef[payRef(pd.ID)]; !pd.day.After(b.asOf) || e != nil && e.offered {
				continue // over, or it looks as if it came early
			}
		}
		change[at(pd.day)] += pd.cents
		moves = append(moves, Move{Day: pd.Day, Kind: "pay", ID: pd.ID, Name: pd.Name, cents: pd.cents})
		months[index[pd.Day[:7]]].in += pd.cents
	}
	for i := range months {
		for _, inc := range p.Incomes {
			im := IncomeMonth{ID: inc.ID}
			for _, pd := range pays {
				if pd.Income == inc.ID && pd.Day[:7] == months[i].Month {
					im.cents += pd.cents
				}
			}
			im.Amount = m.text(im.cents)
			months[i].Incomes = append(months[i].Incomes, im)
		}
	}
	for _, l := range p.Lines {
		if err := m.line(l, start, to, func(d time.Time, c int64, paid bool) {
			if b != nil && b.has(l, d, paid) {
				return
			}
			change[at(d)] -= c
			if paid {
				moves = append(moves, Move{Day: day(d), Kind: l.Kind, ID: l.ID, Name: l.Name, cents: -c})
			}
			if ms := &months[index[day(d)[:7]]]; l.Kind == Saving {
				ms.saved += c
			} else {
				ms.out += c
			}
		}, func(month string, lm LineMonth) {
			months[index[month]].Lines = append(months[index[month]].Lines, lm)
		}); err != nil {
			return Forecast{}, fmt.Errorf("%s: %w", l.Name, err)
		}
	}
	if b != nil {
		if err := m.happened(b, start, to, func(d time.Time, part int, c int64, mv *Move) {
			ms := &months[index[day(d)[:7]]]
			switch part {
			case partIn:
				ms.in += c
			case partOut:
				ms.out += c
				c = -c
			case partSaved:
				ms.saved += c
				c = -c
			default:
				ms.moved += c
			}
			change[at(d)] += c
			if mv != nil {
				moves = append(moves, *mv)
			}
		}); err != nil {
			return Forecast{}, err
		}
	}
	slices.SortStableFunc(moves, func(a, b Move) int {
		if c := strings.Compare(a.Day, b.Day); c != 0 {
			return c
		}
		return int(sign(b.cents - a.cents)) // what comes in first
	})

	// The balance, day by day from the opening one
	balance, shown := opening, max(0, at(from))
	low, lowAt := int64(0), -1
	for i, c := range change {
		d := start.AddDate(0, 0, i)
		ms := &months[index[day(d)[:7]]]
		if i == 0 || d.Day() == 1 {
			ms.opening, ms.low, ms.LowDay = balance, balance+c, day(d)
		}
		balance += c
		ms.closing = balance
		if balance < ms.low {
			ms.low, ms.LowDay = balance, day(d)
		}
		if i < shown {
			continue
		}
		if ahead := b == nil || d.After(b.asOf) || !to.After(b.asOf); ahead && (lowAt < 0 || balance < low) {
			low, lowAt = balance, i
		}
		f.Days = append(f.Days, Day{Day: day(d), Balance: m.text(balance), Change: m.text(c), cents: balance})
	}
	f.From, f.To, f.Closing = f.Days[0].Day, day(to), m.text(balance)
	lowDay := day(start.AddDate(0, 0, lowAt))
	f.Low = &Low{Day: lowDay, Balance: m.text(low), Below: low < 0, Because: because(moves, lowDay, f.From)}

	// What is shown begins with from's month
	var in, out, saved int64
	for _, ms := range months {
		if ms.Month < f.From[:7] {
			continue
		}
		ms.Opening, ms.In, ms.Out, ms.Saved = m.text(ms.opening), m.text(ms.in), m.text(ms.out), m.text(ms.saved)
		if b != nil {
			ms.Moved = m.text(ms.moved)
		}
		ms.Left, ms.Closing, ms.Low = m.text(ms.in-ms.out-ms.saved), m.text(ms.closing), m.text(ms.low)
		in, out, saved = in+ms.in, out+ms.out, saved+ms.saved
		f.Months = append(f.Months, ms)
	}
	f.In, f.Out, f.Saved = m.text(in), m.text(out), m.text(saved)
	for _, mv := range moves {
		if mv.Day >= f.From {
			mv.Amount = m.text(mv.cents)
			f.Moves = append(f.Moves, mv)
		}
	}
	for _, pd := range pays {
		if pd.Day >= f.From {
			f.Paydays = append(f.Paydays, pd)
		}
	}
	if b != nil {
		f.AsOf, f.Balance = day(b.asOf), m.text(b.balance)
		first := b.asOf.AddDate(0, 0, 1-pastDays)
		if first.Before(b.first) {
			first = b.first
		}
		was := int64(0)
		for i, c := range b.ends(first) {
			d := Day{Day: day(first.AddDate(0, 0, i)), Balance: m.text(c), Change: m.text(c - was), cents: c}
			if i == 0 {
				d.Change = m.text(0)
			}
			f.Past, was = append(f.Past, d), c
		}
	}
	f.DaysOff, f.OffCost, err = m.offCosts(f.From[:4]+"-01-01", day(to))
	return f, err
}

func newMaker(p Plan) *maker {
	m := &maker{plan: p, scale: Scale(p.Currency), off: map[string][]DayOff{}, typed: map[string]Paycheck{}, months: map[string]Month{}}
	m.unit = new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(m.scale)), nil))
	for _, d := range p.DaysOff {
		m.off[d.Day] = append(m.off[d.Day], d)
	}
	for _, c := range p.Paychecks {
		m.typed[c.Income+"_"+c.Period] = c
	}
	for _, c := range p.Months {
		m.months[c.Line+"_"+c.Month] = c
	}
	return m
}

// because names the largest payment on the lowest day, or the last before it.
func because(moves []Move, low, from string) string {
	best := Move{}
	for _, mv := range moves {
		if mv.cents >= 0 || mv.Day > low || mv.Day < from {
			continue
		}
		if mv.Day > best.Day || mv.Day == best.Day && mv.cents < best.cents {
			best = mv
		}
	}
	return best.Name
}

func (m *maker) cents(v any) (int64, error) {
	r, err := decimal.Parse(v)
	if err != nil {
		return 0, err
	}
	return m.round(r)
}

func (m *maker) round(r *big.Rat) (int64, error) {
	if new(big.Rat).Abs(r).Cmp(maxAmount) > 0 {
		return 0, errors.New("an amount is past a thousand million")
	}
	return decimal.Round(new(big.Rat).Mul(r, m.unit), 0, decimal.HalfUp).Num().Int64(), nil
}

func (m *maker) text(c int64) string {
	return new(big.Rat).Quo(new(big.Rat).SetInt64(c), m.unit).FloatString(m.scale)
}

func (m *maker) monthsOf(from, to time.Time) ([]MonthSum, map[string]int) {
	var out []MonthSum
	index := map[string]int{}
	for d := monthStart(from); !d.After(to); d = d.AddDate(0, 1, 0) {
		k := day(d)[:7]
		index[k] = len(out)
		out = append(out, MonthSum{Month: k, Partial: d.Before(from) || monthEnd(d).After(to), Incomes: []IncomeMonth{}, Lines: []LineMonth{}})
	}
	return out, index
}

func day(d time.Time) string  { return d.Format(layout) }
func days(a, b time.Time) int { return int(b.Sub(a).Hours() / 24) } // both midnight UTC
func monthStart(d time.Time) time.Time {
	return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
}
func monthEnd(d time.Time) time.Time { return monthStart(d).AddDate(0, 1, -1) }

// addMonths is the same day n months on, or that month's last day.
func addMonths(d time.Time, n int) time.Time {
	first := monthStart(d).AddDate(0, n, 0)
	return first.AddDate(0, 0, min(d.Day(), monthEnd(first).Day())-1)
}

func sign(n int64) int64 {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}
