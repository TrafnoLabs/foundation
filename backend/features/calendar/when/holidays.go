package when

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// How a holiday comes back each year.
const (
	HolidayOnce        = "once"        // only its first days
	HolidayYearly      = "yearly"      // the same date, December 25
	HolidayWeekday     = "weekday"     // the same weekday of the month, the fourth Thursday of November
	HolidayLastWeekday = "lastWeekday" // the month's last such weekday, the last Monday of May
	HolidayEaster      = "easter"      // as many days from Easter Sunday, Good Friday
)

// Which day is off when a one-day holiday falls on a weekend.
const (
	ObservedSame    = "same"    // the day itself
	ObservedNearest = "nearest" // Saturday's on the Friday before, Sunday's on the Monday after
	ObservedMonday  = "monday"  // the Monday after
)

// MaxHolidayDays is the longest one holiday may be, and maxHolidayYears how
// far one expansion reaches.
const (
	MaxHolidayDays  = 366
	maxHolidayYears = 10
)

// Holiday is a day off, or several in a row, that everybody has: its first
// date says which weekday, date or distance from Easter comes back.
type Holiday struct {
	ID       string  `json:"_id"`
	Name     string  `json:"name"`
	Date     string  `json:"date"`
	Days     float64 `json:"days"` // 1 when 0
	Repeats  string  `json:"repeats"`
	Observed string  `json:"observed"`
}

// HolidayDay is one date off. Date is a local date: the day is off in each
// person's own zone.
type HolidayDay struct {
	Date    string `json:"date"`
	Name    string `json:"name"`
	Holiday string `json:"holiday"`
	// Moved is the date the holiday itself falls on, when another is off for it
	Moved string `json:"moved,omitempty"`
}

// ParseDate reads a local date, or the date an instant starts with.
func ParseDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if len(s) > len(DateLayout) {
		s = s[:len(DateLayout)]
	}
	d, err := time.Parse(DateLayout, s)
	if err != nil {
		return d, fmt.Errorf("%q is not a date like 2026-12-25", s)
	}
	return d, nil
}

// Easter is Easter Sunday in the Gregorian calendar (the anonymous
// Gregorian computus).
func Easter(year int) time.Time {
	a, b, c := year%19, year/100, year%100
	d, e := b/4, b%4
	g := (8*b + 13) / 25
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	n := h + l - 7*m + 114
	return time.Date(year, time.Month(n/31), n%31+1, 0, 0, 0, 0, time.UTC)
}

// in is the holiday's first day in a year, given its first ever.
func (h Holiday) in(year int, first time.Time) time.Time {
	date := func(m time.Month, d int) time.Time { return time.Date(year, m, d, 0, 0, 0, 0, time.UTC) }
	last := date(first.Month()+1, 0)
	switch h.Repeats {
	case HolidayYearly:
		if first.Day() > last.Day() { // February 29 in a common year
			return last
		}
		return date(first.Month(), first.Day())
	case HolidayWeekday:
		n := (first.Day() - 1) / 7
		if n < 4 {
			one := date(first.Month(), 1)
			return one.AddDate(0, 0, (int(first.Weekday())-int(one.Weekday())+7)%7+7*n)
		}
		fallthrough // the fifth is the last, since not every month has five
	case HolidayLastWeekday:
		return last.AddDate(0, 0, -((int(last.Weekday()) - int(first.Weekday()) + 7) % 7))
	case HolidayEaster:
		return Easter(year).AddDate(0, 0, int(first.Sub(Easter(first.Year())).Hours()/24))
	}
	return first
}

// Holidays gives the dates off from one date to another, both included, in
// order. Dates further than ten years after from are left out.
func Holidays(list []Holiday, from, to time.Time) ([]HolidayDay, error) {
	if limit := from.AddDate(maxHolidayYears, 0, 0); to.After(limit) {
		to = limit
	}
	out := []HolidayDay{}
	for _, h := range list {
		first, err := ParseDate(h.Date)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", h.Name, err)
		}
		days := min(max(int(h.Days), 1), MaxHolidayDays)
		add := func(day time.Time) {
			actual := day
			if days == 1 {
				day = observed(day, h.Observed)
			}
			for n := range days {
				d := day.AddDate(0, 0, n)
				if d.Before(from) || d.After(to) {
					continue
				}
				o := HolidayDay{Date: d.Format(DateLayout), Name: h.Name, Holiday: h.ID}
				if !day.Equal(actual) {
					o.Moved = actual.Format(DateLayout)
				}
				out = append(out, o)
			}
		}
		if h.Repeats == "" || h.Repeats == HolidayOnce {
			add(first)
			continue
		}
		// One more year each side: a holiday may run over New Year, or be
		// kept on the last day of the year before
		for y := max(from.Year()-2, first.Year()); y <= to.Year()+1; y++ {
			if d := h.in(y, first); !d.Before(first) {
				add(d)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func observed(day time.Time, rule string) time.Time {
	switch {
	case day.Weekday() == time.Saturday && rule == ObservedNearest:
		return day.AddDate(0, 0, -1)
	case day.Weekday() == time.Saturday && rule == ObservedMonday:
		return day.AddDate(0, 0, 2)
	case day.Weekday() == time.Sunday && (rule == ObservedNearest || rule == ObservedMonday):
		return day.AddDate(0, 0, 1)
	}
	return day
}
