package staff

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Span is a part of a working day, "09:00" to "17:00".
type Span struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// Counted is what a request for time off comes to.
type Counted struct {
	Dates   []string `json:"dates"` // the working days in it
	Days    float64  `json:"days"`
	Start   string   `json:"awayStart"` // when they leave, an instant in UTC
	End     string   `json:"awayEnd"`   // when they are back
	Problem string   `json:"problem"`
}

// maxDays is the longest time off asked for at once, in calendar days.
const maxDays = 731

const day = "2006-01-02"

var weekdays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// Count works out which days between start and end somebody would have
// worked: those of their working week (Monday to Friday when they set none)
// that are no holiday. part is full, morning or afternoon; half a day is
// asked for one day at a time.
func Count(start, end, part string, hours map[string][]Span, off []string, zone string) Counted {
	c := Counted{Dates: []string{}}
	if end == "" {
		end = start
	}
	a, err := time.Parse(day, start)
	if err != nil {
		c.Problem = "give the first day as a date, such as 2026-12-31"
		return c
	}
	b, err := time.Parse(day, end)
	if err != nil {
		c.Problem = "give the last day as a date, such as 2026-12-31"
		return c
	}
	switch {
	case b.Before(a):
		c.Problem = "the last day is before the first"
		return c
	case int(b.Sub(a).Hours()/24) >= maxDays:
		c.Problem = "ask for at most two years at a time"
		return c
	case part != "" && part != "full" && part != "morning" && part != "afternoon":
		c.Problem = "part is full, morning or afternoon"
		return c
	case (part == "morning" || part == "afternoon") && start != end:
		c.Problem = "half a day is asked for one day at a time"
		return c
	}
	holiday := map[string]bool{}
	for _, d := range off {
		holiday[d] = true
	}
	set := false
	for _, spans := range hours {
		set = set || len(spans) > 0
	}
	for d := a; !d.After(b); d = d.AddDate(0, 0, 1) {
		w := d.Weekday()
		works := w != time.Saturday && w != time.Sunday
		if set {
			works = len(hours[weekdays[w]]) > 0
		}
		if works && !holiday[d.Format(day)] {
			c.Dates = append(c.Dates, d.Format(day))
		}
	}
	each := 1.0
	from, to := a, b.AddDate(0, 0, 1)
	switch part {
	case "morning":
		each, to = 0.5, a.Add(12*time.Hour)
	case "afternoon":
		each, from = 0.5, a.Add(12*time.Hour)
	}
	c.Days = each * float64(len(c.Dates))
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "" || zone == "Local" {
		loc = time.UTC
	}
	at := func(t time.Time) string {
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, loc).UTC().Format(time.RFC3339)
	}
	c.Start, c.End = at(from), at(to)
	if len(c.Dates) == 0 {
		c.Problem = "none of these is a working day"
	}
	return c
}

// Policy is a kind of time off, as records.query gives it.
type Policy struct {
	ID       string   `json:"_id"`
	Name     string   `json:"name"`
	Paid     bool     `json:"paid"`
	Days     *float64 `json:"days"` // a year; nil for no limit
	Accrual  string   `json:"accrual"`
	Carry    float64  `json:"carry"`
	From     float64  `json:"from"` // the first year counted
	Archived bool     `json:"archived"`
}

// Request is somebody's time off.
type Request struct {
	ID     string   `json:"_id"`
	Person string   `json:"person"`
	Policy string   `json:"policy"`
	State  string   `json:"state"`
	Part   string   `json:"part"`
	Dates  []string `json:"dates"`
}

// Adjust is days given or taken by hand.
type Adjust struct {
	Person string  `json:"person"`
	Policy string  `json:"policy"`
	Year   float64 `json:"year"`
	Days   float64 `json:"days"`
}

// Balance is what somebody has of one kind of time off in one year.
type Balance struct {
	Person   string  `json:"person"`
	Policy   string  `json:"policy"`
	Name     string  `json:"name"`
	Paid     bool    `json:"paid"`
	Archived bool    `json:"archived"`
	Year     int     `json:"year"`
	Limited  bool    `json:"limited"`
	Allowed  float64 `json:"allowed"`  // the year's days, in proportion in the first year
	Carried  float64 `json:"carried"`  // from the year before; below zero when more was taken than there was
	Adjusted float64 `json:"adjusted"` // by hand
	Taken    float64 `json:"taken"`    // approved, until today
	Planned  float64 `json:"planned"`  // approved, after today
	Asked    float64 `json:"asked"`    // waiting
	Left     float64 `json:"left"`     // as of today, with what is planned taken off
	YearEnd  float64 `json:"yearEnd"`  // what is left once the whole year is earned
}

// Balances works out what each person has of each kind in a year. Nothing
// is stored: a change to a kind, a request or an adjustment shows at once.
func Balances(people []Person, starts map[string]string, policies []Policy, requests []Request, adjusts []Adjust, today string, year int) []Balance {
	out := []Balance{}
	now, _ := strconv.Atoi(first(today, 4))
	month := 12
	if m, err := strconv.Atoi(strings.TrimPrefix(first(today, 7), first(today, 5))); err == nil {
		month = m
	}
	if year == 0 {
		year = now
	}
	type key struct {
		person, policy string
		year           int
	}
	used, planned, asked, by := map[key]float64{}, map[key]float64{}, map[key]float64{}, map[key]float64{}
	for _, r := range requests {
		each := 1.0
		if r.Part == "morning" || r.Part == "afternoon" {
			each = 0.5
		}
		for _, d := range r.Dates {
			y, err := strconv.Atoi(first(d, 4))
			if err != nil {
				continue
			}
			k := key{r.Person, r.Policy, y}
			switch {
			case r.State == "asked":
				asked[k] += each
			case r.State == "approved" && d <= today:
				used[k] += each
			case r.State == "approved":
				planned[k] += each
			}
		}
	}
	for _, a := range adjusts {
		by[key{a.Person, a.Policy, int(a.Year)}] += a.Days
	}
	for _, p := range people {
		for _, pol := range policies {
			b := Balance{Person: p.ID, Policy: pol.ID, Name: pol.Name, Paid: pol.Paid, Archived: pol.Archived, Year: year, Limited: pol.Days != nil}
			carried := 0.0
			from := int(pol.From)
			if from == 0 || from > year {
				from = year
			}
			if year-from > 60 {
				from = year - 60
			}
			for y := from; y <= year; y++ {
				k := key{p.ID, pol.ID, y}
				b.Taken, b.Planned, b.Asked, b.Adjusted, b.Carried = used[k], planned[k], asked[k], by[k], carried
				if !b.Limited {
					continue
				}
				b.Allowed = allowed(*pol.Days, starts[p.ID], y, 12)
				b.YearEnd = b.Allowed + carried + b.Adjusted - b.Taken - b.Planned
				b.Left = b.YearEnd
				if pol.Accrual == "month" && y == now {
					b.Left += allowed(*pol.Days, starts[p.ID], y, month) - b.Allowed
				}
				carried = math.Min(b.YearEnd, math.Max(pol.Carry, 0))
			}
			out = append(out, b)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Person != out[j].Person {
			return false
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// allowed is a year's days by the end of a month, from the month somebody
// began, to the nearest half day.
func allowed(days float64, starts string, year, month int) float64 {
	begin := 1
	if s, err := time.Parse(day, first(starts, 10)); err == nil {
		if s.Year() > year {
			return 0
		}
		if s.Year() == year {
			begin = int(s.Month())
		}
	}
	if month < begin {
		return 0
	}
	return math.Round(days*float64(month-begin+1)/12*2) / 2
}

func first(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
