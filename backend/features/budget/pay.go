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

var usualWeek = []any{8, 8, 8, 8, 8, 0, 0}

type period struct{ from, to time.Time }

// periods are an income's pay periods that may pay between two days.
func periods(inc Income, lag int, from, to time.Time) ([]period, error) {
	first, err := ParseDay(inc.Start)
	if err != nil {
		return nil, errors.New("say when one of its pay periods begins")
	}
	// A payday is lag days after its period, or a little before for a weekend
	a, b := from.AddDate(0, 0, -lag), to.AddDate(0, 0, max(0, -lag)+7)
	var out []period
	switch inc.Every {
	case "week", "twoWeeks":
		n := 7
		if inc.Every == "twoWeeks" {
			n = 14
		}
		k := days(first, a) / n
		for d := first.AddDate(0, 0, (k-2)*n); !d.After(b); d = d.AddDate(0, 0, n) {
			out = append(out, period{d, d.AddDate(0, 0, n-1)})
		}
	case "twiceMonth":
		for d := monthStart(a).AddDate(0, -1, 0); !d.After(b); d = d.AddDate(0, 1, 0) {
			out = append(out, period{d, d.AddDate(0, 0, 14)}, period{d.AddDate(0, 0, 15), monthEnd(d)})
		}
	case "month":
		for d := monthStart(a).AddDate(0, -1, 0); !d.After(b); d = d.AddDate(0, 1, 0) {
			out = append(out, period{d, monthEnd(d)})
		}
	default:
		return nil, fmt.Errorf("it is paid every %q, which is none of %s", inc.Every, strings.Join(PayEvery, ", "))
	}
	return out, nil
}

// paydays are every paycheck whose payday is from from to to, in order.
func (m *maker) paydays(from, to time.Time) ([]Payday, error) {
	out := []Payday{}
	for _, inc := range m.plan.Incomes {
		list, err := m.incomePaydays(inc, from, to)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", inc.Name, err)
		}
		out = append(out, list...)
	}
	slices.SortStableFunc(out, func(a, b Payday) int { return a.day.Compare(b.day) })
	return out, nil
}

func (m *maker) incomePaydays(inc Income, from, to time.Time) ([]Payday, error) {
	if inc.Kind == Once {
		d, err := ParseDay(inc.Start)
		if err != nil {
			return nil, errors.New("say on which day it comes")
		}
		if d.Before(from) || d.After(to) {
			return nil, nil
		}
		pd, err := m.pay(inc, period{d, d}, d)
		return []Payday{pd}, err
	}
	lagRat, err := decimal.Parse(inc.PayLag)
	if err != nil || !lagRat.IsInt() || lagRat.Num().BitLen() > 10 || lagRat.Sign() < 0 || lagRat.Num().Int64() > 92 {
		return nil, errors.New("the days until it is paid are a whole number up to 92")
	}
	lag := int(lagRat.Num().Int64())
	list, err := periods(inc, lag, from, to)
	if err != nil {
		return nil, err
	}
	since, until, err := span(inc.From, inc.Until)
	if err != nil {
		return nil, err
	}
	var out []Payday
	for _, p := range list {
		if p.to.Before(since) || !until.IsZero() && p.from.After(until) {
			continue // it had not begun, or was over
		}
		d := p.to.AddDate(0, 0, lag)
		if inc.Weekend != "same" {
			switch d.Weekday() {
			case time.Saturday:
				d = d.AddDate(0, 0, -1)
			case time.Sunday:
				d = d.AddDate(0, 0, -2)
			}
		}
		if d.Before(from) || d.After(to) {
			continue
		}
		pd, err := m.pay(inc, p, d)
		if err != nil {
			return nil, err
		}
		out = append(out, pd)
	}
	return out, nil
}

// span reads when something begins and ends; either may be left open.
func span(from, until string) (a, b time.Time, err error) {
	if from != "" {
		if a, err = ParseDay(from); err != nil {
			return
		}
	}
	if until != "" {
		b, err = ParseDay(until)
	}
	return
}

// hours are the usual hours of a period and those of them not worked and
// not paid, with how many days those are.
func (m *maker) hours(inc Income, p period) (usual, off *big.Rat, offDays int, err error) {
	week := inc.Hours
	if len(week) == 0 {
		week = usualWeek
	}
	if len(week) != 7 {
		return nil, nil, 0, errors.New("usual hours are seven numbers, Monday first")
	}
	since, until, err := span(inc.From, inc.Until)
	if err != nil {
		return nil, nil, 0, err
	}
	usual, off = new(big.Rat), new(big.Rat)
	for d := p.from; !d.After(p.to); d = d.AddDate(0, 0, 1) {
		if d.Before(since) || !until.IsZero() && d.After(until) {
			continue
		}
		h, err := decimal.Parse(week[(int(d.Weekday())+6)%7])
		if err != nil || h.Sign() < 0 || h.Cmp(big.NewRat(24, 1)) > 0 {
			return nil, nil, 0, errors.New("the hours of a day are from 0 to 24")
		}
		usual.Add(usual, h)
		gone := new(big.Rat)
		for _, o := range m.off[day(d)] {
			if o.Paid {
				continue
			}
			g := h
			if o.Hours != nil && o.Hours != "" {
				if g, err = decimal.Parse(o.Hours); err != nil {
					return nil, nil, 0, err
				}
			}
			gone.Add(gone, g)
		}
		if gone.Cmp(h) > 0 {
			gone = h // no more is lost than would have been worked
		}
		if gone.Sign() > 0 {
			offDays++
			off.Add(off, gone)
		}
	}
	return usual, off, offDays, nil
}

// pay works one paycheck out, and lays what somebody typed over it.
func (m *maker) pay(inc Income, p period, on time.Time) (Payday, error) {
	pd := Payday{ID: inc.ID + "_" + day(p.from), Income: inc.ID, Name: inc.Name, Kind: inc.Kind, Day: day(on), From: day(p.from), To: day(p.to), day: on}
	rate, err := decimal.Parse(inc.Rate)
	if err != nil {
		return pd, err
	}
	if rate.Sign() < 0 {
		return pd, errors.New("what it pays is below zero")
	}
	pd.Rate = decimal.Text(rate, m.scale)
	typed, isTyped := m.typed[pd.ID]
	var usual, off, worked *big.Rat
	gross := rate
	if inc.Kind == Hourly {
		if usual, off, pd.DaysOff, err = m.hours(inc, p); err != nil {
			return pd, err
		}
		worked = new(big.Rat).Sub(usual, off)
		gross = new(big.Rat).Mul(worked, rate)
		pd.UsualHours, pd.HoursOff, pd.Hours = decimal.Text(usual, 0), decimal.Text(off, 0), decimal.Text(worked, 0)
	}
	g, kept, net, err := m.net(inc, gross)
	if err != nil {
		return pd, err
	}
	pd.usual = net
	if isTyped && !blank(typed.Hours) && inc.Kind == Hourly && blank(typed.Amount) {
		if worked, err = decimal.Parse(typed.Hours); err != nil {
			return pd, err
		}
		if worked.Sign() < 0 {
			return pd, errors.New("hours are below zero")
		}
		if g, kept, net, err = m.net(inc, new(big.Rat).Mul(worked, rate)); err != nil {
			return pd, err
		}
		pd.Hours, pd.Changed = decimal.Text(worked, 0), "hours"
	}
	pd.cents = net
	pd.Gross, pd.Kept = m.text(g), m.text(kept)
	pd.Working = m.working(inc, pd, g, kept, net)
	if isTyped && !blank(typed.Amount) {
		if pd.cents, err = m.cents(typed.Amount); err != nil {
			return pd, err
		}
		pd.Changed = "amount"
		pd.Working = "Typed in: " + m.money(pd.cents) + ". Worked out it would be " + m.money(pd.usual) + "."
	}
	if isTyped {
		pd.Note = typed.Note
	}
	pd.Amount, pd.Usual = m.text(pd.cents), m.text(pd.usual)
	return pd, nil
}

// net is a gross amount less what is kept back, each rounded once.
func (m *maker) net(inc Income, gross *big.Rat) (g, kept, net int64, err error) {
	if g, err = m.round(gross); err != nil {
		return
	}
	percent, err := decimal.Parse(inc.KeptPercent)
	if err != nil {
		return
	}
	if percent.Sign() < 0 || percent.Cmp(big.NewRat(100, 1)) > 0 {
		return 0, 0, 0, errors.New("what is kept back is from 0 to 100 percent")
	}
	fixed, err := m.cents(inc.KeptAmount)
	if err != nil {
		return
	}
	if fixed < 0 {
		return 0, 0, 0, errors.New("what is kept back is below zero")
	}
	part := new(big.Rat).Mul(new(big.Rat).SetInt64(g), new(big.Rat).Quo(percent, big.NewRat(100, 1)))
	kept = decimal.Round(part, 0, decimal.HalfUp).Num().Int64() + fixed
	kept = min(kept, g) // no paycheck asks for money
	return g, kept, g - kept, nil
}

// working says how a paycheck was made, in words.
func (m *maker) working(inc Income, pd Payday, gross, kept, net int64) string {
	s := ""
	if inc.Kind == Hourly {
		if pd.Changed == "hours" {
			s = pd.Hours + " h typed in (usually " + pd.UsualHours + " h"
			if pd.DaysOff > 0 {
				s += ", less " + pd.HoursOff + " h off"
			}
			s += ")"
		} else {
			s = pd.UsualHours + " h"
			if pd.DaysOff > 0 {
				s += ", less " + pd.HoursOff + " h for " + count(pd.DaysOff, "a day off", "days off") + ", " + pd.Hours + " h"
			}
		}
		s += " × " + m.amount(pd.Rate) + " = " + m.money(gross)
	} else {
		s = m.money(gross)
	}
	if kept > 0 {
		s += "; "
		if p, _ := decimal.Parse(inc.KeptPercent); p != nil && p.Sign() > 0 {
			s += decimal.Text(p, 0) + "% "
			if f, _ := m.cents(inc.KeptAmount); f > 0 {
				s += "and " + m.money(f) + " "
			}
		} else {
			s += m.money(kept) + " "
		}
		s += "kept back = " + m.money(net)
	}
	return s
}

func count(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf("%d %s", n, many)
}

var signs = map[string]string{"USD": "$", "EUR": "€", "GBP": "£", "JPY": "¥", "CAD": "$", "AUD": "$", "INR": "₹"}

func (m *maker) money(c int64) string { return m.amount(m.text(c)) }

// amount is a decimal written as people read money: $3,600.00.
func (m *maker) amount(s string) string {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, rest, _ := strings.Cut(s, ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if rest != "" {
		whole += "." + rest
	}
	if sg := signs[strings.ToUpper(m.plan.Currency)]; sg != "" {
		whole = sg + whole
	} else {
		whole += " " + strings.ToUpper(m.plan.Currency)
	}
	if neg {
		whole = "-" + whole
	}
	return whole
}

func blank(v any) bool { return v == nil || v == "" }

// offCosts are the days off from one day to another with what each takes
// from what arrives, by working its paycheck out with and without it. One
// typed over takes nothing more: what arrives is what was typed.
func (m *maker) offCosts(from, to string) ([]OffCost, string, error) {
	out := []OffCost{}
	var all int64
	for _, o := range m.plan.DaysOff {
		if o.Day < from || o.Day > to {
			continue
		}
		c := OffCost{ID: o.ID, Day: o.Day, Name: o.Name, Paid: o.Paid}
		d, err := ParseDay(o.Day)
		if err != nil {
			return nil, "", err
		}
		lost := new(big.Rat)
		without := newMaker(m.plan)
		without.off = map[string][]DayOff{}
		for k, v := range m.off {
			without.off[k] = v
		}
		without.off[o.Day] = slices.DeleteFunc(slices.Clone(m.off[o.Day]), func(x DayOff) bool { return x.ID == o.ID })
		for _, inc := range m.plan.Incomes {
			if inc.Kind != Hourly {
				continue
			}
			list, err := periods(inc, 0, d, d)
			if err != nil {
				return nil, "", fmt.Errorf("%s: %w", inc.Name, err)
			}
			for _, p := range list {
				if d.Before(p.from) || d.After(p.to) {
					continue
				}
				with, err := m.pay(inc, p, d)
				if err != nil {
					return nil, "", fmt.Errorf("%s: %w", inc.Name, err)
				}
				whole, err := without.pay(inc, p, d)
				if err != nil {
					return nil, "", err
				}
				c.cents += whole.cents - with.cents
				a, _ := decimal.Parse(whole.HoursOff)
				b, _ := decimal.Parse(with.HoursOff)
				lost.Add(lost, new(big.Rat).Sub(b, a))
			}
		}
		c.Hours, c.Cost = decimal.Text(lost, 0), m.text(c.cents)
		all += c.cents
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b OffCost) int { return strings.Compare(a.Day, b.Day) })
	return out, m.text(all), nil
}
