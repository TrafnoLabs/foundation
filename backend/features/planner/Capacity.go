package planner

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/calendar/when"
)

// CapacityInput is what Capacity reads (forge 47d-1): a person's profile,
// their busy time and their planned blocks, over a window cut into days
// or weeks in their zone.
type CapacityInput struct {
	Profile Profile   `json:"profile"`
	Busy    []Busy    `json:"busy,omitempty"`
	Blocks  []Block   `json:"blocks,omitempty"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Bucket  string    `json:"bucket,omitempty"` // week (the default, from Monday) or day
	// Unplaced is work the plan could not place: each counts in the bucket
	// holding its due date, or the first bucket when it has none or is
	// overdue, and not at all when due after the window.
	Unplaced []Unplaced `json:"unplaced,omitempty"`
}

// Unplaced is a task's work the plan left out (forge 47d-1).
type Unplaced struct {
	Task    string `json:"task,omitempty"`
	Minutes int    `json:"minutes"`
	Due     string `json:"due,omitempty"` // YYYY-MM-DD in the person's zone
}

// Load is one bucket of a person's time, in minutes.
type Load struct {
	// Start is the bucket's first local date, YYYY-MM-DD (a Monday for a week).
	Start string `json:"start"`
	// Work is their working hours in the bucket (within the window).
	Work int `json:"workMinutes"`
	// Busy is the busy time (meetings, time off) within their working hours.
	Busy int `json:"busyMinutes"`
	// Available is Work less Busy: the time tasks may take.
	Available int `json:"availableMinutes"`
	// Planned is the time their planned blocks take in the bucket.
	Planned int `json:"plannedMinutes"`
	// Unplaced is the work due in the bucket that the plan could not place.
	Unplaced int `json:"unplacedMinutes"`
	// Percent is Planned plus Unplaced as a share of Available, rounded;
	// 0 with nothing available and nothing planned, and 999 when something
	// is planned with nothing available.
	Percent int `json:"percent"`
}

// Capacity gives a person's load per bucket: how much of their working
// time is free of busy time, and how much of it their planned blocks
// take. The same input gives the same output.
func Capacity(in CapacityInput) ([]Load, error) {
	p := in.Profile
	zone := orDefault(p.Zone, "UTC")
	loc, err := when.Location(zone)
	if err != nil {
		return nil, err
	}
	from, to := in.From.UTC(), in.To.UTC()
	if !to.After(from) {
		return []Load{}, nil
	}
	if to.Sub(from) > MaxDays*24*time.Hour {
		to = from.Add(MaxDays * 24 * time.Hour)
	}
	week := p.WorkingHours
	if len(week) == 0 {
		week = Week(when.DefaultWorkingHours("").Days)
	}
	work, err := when.WorkingHours{Zone: zone, Days: week, Off: p.DaysOff}.Within(when.Window{From: from, To: to})
	if err != nil {
		return nil, err
	}
	work = when.Merge(work)
	var busy, blocks []when.Interval
	for _, b := range in.Busy {
		if b.End.After(b.Start) {
			busy = append(busy, when.Interval{Start: b.Start.UTC(), End: b.End.UTC()})
		}
	}
	for _, b := range in.Blocks {
		if b.End.After(b.Start) {
			blocks = append(blocks, when.Interval{Start: b.Start.UTC(), End: b.End.UTC()})
		}
	}
	busy, blocks = when.Merge(busy), when.Merge(blocks)

	out := []Load{}
	start := startOfDay(from.In(loc))
	if in.Bucket != "day" {
		start = start.AddDate(0, 0, -((int(start.Weekday()) + 6) % 7)) // back to Monday
	}
	for bs := start; bs.Before(to); {
		be := bs.AddDate(0, 0, 1)
		if in.Bucket != "day" {
			be = bs.AddDate(0, 0, 7)
		}
		span := []when.Interval{{Start: maxTime(bs.UTC(), from), End: minTime(be.UTC(), to)}}
		w := intersect(work, span)
		l := Load{Start: bs.Format("2006-01-02"), Work: minutes(w), Busy: minutes(intersect(w, busy)), Planned: minutes(intersect(blocks, span))}
		l.Available = max(l.Work-l.Busy, 0)
		first := len(out) == 0
		for _, u := range in.Unplaced {
			due := u.Due
			if due == "" {
				due = "0000-00-00"
			}
			inside := due >= l.Start && due < be.Format("2006-01-02")
			if u.Minutes > 0 && (inside || (first && due < l.Start)) {
				l.Unplaced += u.Minutes
			}
		}
		load := l.Planned + l.Unplaced
		switch {
		case l.Available > 0:
			l.Percent = (load*100 + l.Available/2) / l.Available
		case load > 0:
			l.Percent = 999
		}
		out = append(out, l)
		bs = be
	}
	return out, nil
}

func minutes(in []when.Interval) int {
	var d time.Duration
	for _, iv := range in {
		d += iv.End.Sub(iv.Start)
	}
	return int(d / time.Minute)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
