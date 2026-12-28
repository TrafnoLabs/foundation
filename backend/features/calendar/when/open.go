package when

import (
	"errors"
	"time"
)

// OpenArgs are what OpenSlots needs (forge 62g-1: booking pages).
type OpenArgs struct {
	People   []Person // in the order ties are broken
	Duration time.Duration
	Window   Window
	Step     time.Duration // 30 minutes when 0
	Before   time.Duration // a buffer free before each slot
	After    time.Duration // and after
	Count    int           // at most this many slots; 200 when 0
	// Load is how many bookings each person already has: a slot goes to the
	// free person with the least, ties to the earlier in People
	Load map[string]int
	// Booked are times already given away, counted against DayLimit in the
	// person's own day (they should be in Busy too)
	Booked   []Booked
	DayLimit int // at most this many bookings a person a day; 0 for none
}

// Booked is one booking a person already has.
type Booked struct {
	Person string `json:"person"`
	Start  string `json:"start"`
}

// OpenSlot is a time someone can be booked, with who gets it.
type OpenSlot struct {
	Start  string   `json:"start"`
	End    string   `json:"end"`
	Person string   `json:"person"`
	Zone   string   `json:"zone"`
	Local  string   `json:"local"`
	Free   []string `json:"free"`
}

// MaxOpenSlots caps what OpenSlots gives.
const MaxOpenSlots = 500

// OpenSlots finds every time on a grid of Step from the window's start
// when at least one person is free (with buffers) inside their working
// hours and under their daily limit, in time order, each given to the
// free person with the least load (a booking page's round-robin).
func OpenSlots(a OpenArgs) ([]OpenSlot, error) {
	if len(a.People) == 0 {
		return nil, ErrNoPeople
	}
	if a.Duration <= 0 {
		return nil, errors.New("give a duration")
	}
	if !a.Window.To.After(a.Window.From) {
		return nil, errors.New("the window ends before it starts")
	}
	if a.Step <= 0 {
		a.Step = 30 * time.Minute
	}
	if a.Count <= 0 || a.Count > MaxOpenSlots {
		a.Count = 200
	}
	type person struct {
		id    string
		busy  []Interval
		hours []Interval
		loc   *time.Location
		days  map[string]int
	}
	ps := make([]person, len(a.People))
	idx := map[string]int{}
	for i, p := range a.People {
		p.Hours = p.Hours.orDefault()
		hours, err := p.Hours.Within(a.Window)
		if err != nil {
			return nil, err
		}
		loc, _ := Location(p.Hours.Zone)
		ps[i] = person{id: p.ID, busy: Merge(p.Busy), hours: hours, loc: loc, days: map[string]int{}}
		idx[p.ID] = i
	}
	for _, b := range a.Booked {
		i, ok := idx[b.Person]
		if !ok {
			continue
		}
		t, err := time.Parse(time.RFC3339, b.Start)
		if err != nil {
			continue
		}
		ps[i].days[t.In(ps[i].loc).Format(DateLayout)]++
	}
	load := map[string]int{}
	for k, v := range a.Load {
		load[k] = v
	}
	inside := func(ivs []Interval, s, e time.Time) bool {
		for _, iv := range ivs {
			if !s.Before(iv.Start) && !e.After(iv.End) {
				return true
			}
		}
		return false
	}
	overlaps := func(ivs []Interval, s, e time.Time) bool {
		for _, iv := range ivs {
			if s.Before(iv.End) && e.After(iv.Start) {
				return true
			}
		}
		return false
	}
	start := a.Window.From.Truncate(a.Step)
	if start.Before(a.Window.From) {
		start = start.Add(a.Step)
	}
	out := []OpenSlot{}
	for t, n := start, 0; !t.Add(a.Duration).After(a.Window.To) && n < 40000 && len(out) < a.Count; t, n = t.Add(a.Step), n+1 {
		e := t.Add(a.Duration)
		var free []string
		best := -1
		for i, p := range ps {
			if overlaps(p.busy, t.Add(-a.Before), e.Add(a.After)) || !inside(p.hours, t, e) {
				continue
			}
			if a.DayLimit > 0 && p.days[t.In(p.loc).Format(DateLayout)] >= a.DayLimit {
				continue
			}
			free = append(free, p.id)
			if best < 0 || load[p.id] < load[ps[best].id] {
				best = i
			}
		}
		if best < 0 {
			continue
		}
		p := ps[best]
		out = append(out, OpenSlot{Start: t.UTC().Format(time.RFC3339), End: e.UTC().Format(time.RFC3339),
			Person: p.id, Zone: p.loc.String(), Local: t.In(p.loc).Format(LocalLayout), Free: free})
	}
	return out, nil
}
