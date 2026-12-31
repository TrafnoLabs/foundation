package when

import (
	"fmt"
	"slices"
	"sort"
	"time"
)

// Turn is a moment a clock started or stopped.
type Turn struct {
	At string `json:"at"`
	On bool   `json:"on"`
}

// clockReach is how far ahead of the last start a running clock is followed,
// inside what WorkingHours.Within goes through.
const clockReach = 2 * 365 * 24 * time.Hour

// Clocked is what a working-time clock says.
type Clocked struct {
	// At is when the clock reaches each of the marks asked for: in the past
	// when it has, in the future when it will if it keeps running, and empty
	// when it stands still before it, or never gets there.
	At map[string]string `json:"at"`
	// Spent is how many minutes it has counted up to now.
	Spent float64 `json:"spent"`
	// Running says whether it was started last, inside its hours or not.
	Running bool `json:"running"`
}

// Clock counts the time between its turns, only inside hours when they are
// given and around the clock without them, and says when it reaches each
// mark, a number of minutes by name. The turns come in any order; one that
// changes nothing (on while it runs) counts for nothing.
func Clock(turns []Turn, hours *WorkingHours, marks map[string]float64, now time.Time) (Clocked, error) {
	type turn struct {
		at time.Time
		on bool
	}
	ts := make([]turn, 0, len(turns))
	for _, t := range turns {
		at, err := ParseInstant(t.At)
		if err != nil {
			return Clocked{}, err
		}
		ts = append(ts, turn{at.UTC(), t.On})
	}
	slices.SortStableFunc(ts, func(a, b turn) int { return a.at.Compare(b.at) })
	out := Clocked{At: map[string]string{}}
	names := make([]string, 0, len(marks))
	for name, m := range marks {
		if m < 0 {
			return Clocked{}, fmt.Errorf("the mark %s is %g minutes: give 0 or more", name, m)
		}
		names, out.At[name] = append(names, name), ""
	}
	sort.Slice(names, func(i, j int) bool { return marks[names[i]] < marks[names[j]] })
	var counted time.Duration
	count := func(s, e time.Time) error {
		ivs := []Interval{{Start: s, End: e}}
		if hours != nil {
			ivs = ivs[:0]
			// Within goes through a limited stretch of days, so a long run is
			// counted a piece at a time
			for from := s; from.Before(e); from = from.Add(clockReach) {
				to := from.Add(clockReach)
				if to.After(e) {
					to = e
				}
				got, err := hours.Within(Window{From: from, To: to})
				if err != nil {
					return err
				}
				ivs = append(ivs, got...)
			}
		}
		for _, iv := range ivs {
			long := iv.End.Sub(iv.Start)
			for len(names) > 0 {
				left := time.Duration(marks[names[0]]*float64(time.Minute)) - counted
				if left > long {
					break
				}
				out.At[names[0]] = iv.Start.Add(max(left, 0)).UTC().Format(time.RFC3339)
				names = names[1:]
			}
			counted += long
			if until := minTime(iv.End, now); until.After(iv.Start) {
				out.Spent += until.Sub(iv.Start).Minutes()
			}
		}
		return nil
	}
	var since time.Time
	for _, t := range ts {
		if t.on == out.Running {
			continue
		}
		if t.on {
			since = t.at
		} else if err := count(since, t.at); err != nil {
			return Clocked{}, err
		}
		out.Running = t.on
	}
	if out.Running {
		if err := count(since, maxTime(since, now).Add(clockReach)); err != nil {
			return Clocked{}, err
		}
	}
	return out, nil
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
