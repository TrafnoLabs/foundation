package budget

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// step is the n-th day a line falls on.
func step(start time.Time, every string, n int) (time.Time, error) {
	switch every {
	case "once":
		if n > 0 {
			return time.Time{}, nil
		}
		return start, nil
	case "week":
		return start.AddDate(0, 0, 7*n), nil
	case "twoWeeks":
		return start.AddDate(0, 0, 14*n), nil
	case "fourWeeks":
		return start.AddDate(0, 0, 28*n), nil
	case "month":
		return addMonths(start, n), nil
	case "twoMonths":
		return addMonths(start, 2*n), nil
	case "quarter":
		return addMonths(start, 3*n), nil
	case "halfYear":
		return addMonths(start, 6*n), nil
	case "year":
		return addMonths(start, 12*n), nil
	}
	return time.Time{}, fmt.Errorf("it comes every %q, which is none of %s", every, strings.Join(LineEvery, ", "))
}

// line plays one line over the days from from to to: move for each day's
// part, paid saying it is paid on that day rather than spread, and month
// for each month's sum.
//
// Every month is worked out whole and then cut, so that a typed month is
// the whole month's even when the plan begins in the middle of it.
func (m *maker) line(l Line, from, to time.Time, move func(d time.Time, cents int64, paid bool), month func(string, LineMonth)) error {
	start, err := ParseDay(l.Start)
	if err != nil {
		return errors.New("say when it is first due")
	}
	_, until, err := span("", l.Until)
	if err != nil {
		return err
	}
	usual, err := m.cents(l.Amount)
	if err != nil {
		return err
	}
	if usual < 0 {
		return errors.New("an amount going out is typed without a minus")
	}
	first, last := monthStart(from), monthEnd(to)
	spread := l.Kind == Spending && l.Every != "once"
	parts := make([]int64, days(first, last)+1) // of each day of whole months
	on := make([]int, len(parts))               // how many times it falls on a day
	put := func(d time.Time, c int64) {
		if !d.Before(first) && !d.After(last) && (until.IsZero() || !d.After(until)) {
			parts[days(first, d)] += c
			on[days(first, d)]++
		}
	}
	for n := 0; ; n++ {
		d, err := step(start, l.Every, n)
		if err != nil {
			return err
		}
		if d.IsZero() || d.After(last) || !until.IsZero() && d.After(until) {
			break
		}
		if !spread {
			put(d, usual)
			continue
		}
		next, err := step(start, l.Every, n+1)
		if err != nil {
			return err
		}
		if next.Before(first) {
			continue
		}
		size := days(d, next)
		for i := range size {
			put(d.AddDate(0, 0, i), share(usual, i, size))
		}
	}
	for ms := first; !ms.After(last); ms = ms.AddDate(0, 1, 0) {
		a, n := days(first, ms), monthEnd(ms).Day()
		var sum int64
		var times int
		for i := range n {
			sum += parts[a+i]
			times += on[a+i]
		}
		lm := LineMonth{ID: l.ID, Usual: m.text(sum)}
		if typed, ok := m.months[l.ID+"_"+day(ms)[:7]]; ok && !blank(typed.Amount) {
			c, err := m.cents(typed.Amount)
			if err != nil {
				return err
			}
			if c < 0 {
				return errors.New("an amount going out is typed without a minus")
			}
			lm.Changed, lm.Note = true, typed.Note
			sum = c
			switch {
			case spread:
				for i := range n {
					parts[a+i] = share(c, i, n)
				}
			case times == 0: // it does not fall in this month: on its usual day
				parts[a+min(start.Day(), n)-1] = c
			default:
				k := 0
				for i := range n {
					parts[a+i] = 0
					for range on[a+i] {
						parts[a+i] += share(c, k, times)
						k++
					}
				}
			}
		}
		// Only the days of the plan count
		lm.cents = 0
		for i := range n {
			d := ms.AddDate(0, 0, i)
			if c := parts[a+i]; c != 0 && !d.Before(from) && !d.After(to) {
				move(d, c, !spread)
				lm.cents += c
			}
		}
		lm.Amount = m.text(sum)
		lm.Whole, lm.WholeUsual = lm.Amount, lm.Usual
		if ms.Before(from) || monthEnd(ms).After(to) {
			lm.Amount = m.text(lm.cents)
			if !lm.Changed {
				lm.Usual = lm.Amount
			}
		}
		month(day(ms)[:7], lm)
	}
	return nil
}

// share is the i-th of n parts of an amount, which add up to it exactly.
func share(c int64, i, n int) int64 {
	k, size := int64(i), int64(n)
	return c*(k+1)/size - c*k/size
}
