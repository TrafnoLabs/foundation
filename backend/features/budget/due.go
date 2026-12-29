package budget

import (
	"cmp"
	"slices"
	"time"
)

// BillsOf is a budget with what tells which of its bills fall when.
type BillsOf struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Currency string  `json:"currency"`
	Lines    []Line  `json:"-"`
	Months   []Month `json:"-"`
}

// BillDue is a bill on the day it falls (099-125).
type BillDue struct {
	Plan     string `json:"plan"`
	PlanName string `json:"planName"`
	Line     string `json:"line"`
	Name     string `json:"name"`
	Day      string `json:"day"`
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

// Due are the bills of several budgets from one day to another, both days
// among them, the earliest first. A bill that could not be played forward is
// left out, and so is one that costs nothing that month: the budget itself
// says what is wrong with it.
func Due(plans []BillsOf, first, last string) ([]BillDue, error) {
	from, err := ParseDay(first)
	if err != nil {
		return nil, err
	}
	to, err := ParseDay(last)
	if err != nil {
		return nil, err
	}
	if to.Before(from) || days(from, to) > MaxDays {
		return nil, ErrRange
	}
	out := []BillDue{}
	for _, p := range plans {
		m := newMaker(Plan{Currency: p.Currency, Months: p.Months})
		for _, l := range p.Lines {
			if l.Kind != Bill {
				continue
			}
			var found []BillDue
			err := m.line(l, from, to, func(d time.Time, cents int64, _ bool) {
				found = append(found, BillDue{Plan: p.ID, PlanName: p.Name, Line: l.ID, Name: l.Name, Day: day(d), Amount: m.text(cents), Currency: p.Currency})
			}, func(string, LineMonth) {})
			if err == nil {
				out = append(out, found...)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b BillDue) int { return cmp.Or(cmp.Compare(a.Day, b.Day), cmp.Compare(a.Name, b.Name)) })
	return out, nil
}
