package staff

import "time"

// Step is something to do for somebody who joins, leaves or changes jobs
// (forge 65f-1), as records.query gives it.
type Step struct {
	ID       string  `json:"_id"`
	Person   string  `json:"person"` // whom the checklist is for
	Who      string  `json:"who"`    // person, manager, admins or named
	Named    string  `json:"named"`  // who does it, by id in the directory, when Who is named
	Days     float64 `json:"days"`   // before (below zero) or after the day
	Due      string  `json:"due"`
	Moved    bool    `json:"moved"` // its date was set by hand
	State    string  `json:"state"` // open, done or skipped
	Doer     string  `json:"doer"`
	Approver string  `json:"approver"`
}

// Set is how a step should stand now.
type Set struct {
	ID       string `json:"id"`
	Due      string `json:"due"`
	Doer     string `json:"doer"`     // the sign-in who does it; empty for the staff administrators
	Approver string `json:"approver"` // the line manager of whom it is for
	Waits    bool   `json:"waits"`    // it is for somebody who has no sign-in yet
	Changed  bool   `json:"changed"`
}

// Steps works out who does each step and when, in the order they are given.
// A step counts from day, unless its date was set by hand or day is empty.
// One that was done stays with whoever did it. Somebody without a sign-in,
// or who does not work here any more, leaves theirs to the administrators.
func Steps(steps []Step, people []Person, places []Place, day string, off []string) []Set {
	byID, at := make(map[string]Person, len(people)), make(map[string]Place, len(places))
	for _, p := range people {
		byID[p.ID] = p
	}
	for _, p := range places {
		at[p.ID] = p
	}
	out := make([]Set, 0, len(steps))
	for _, s := range steps {
		n := Set{ID: s.ID, Due: dayOf(s.Due), Doer: s.Doer, Approver: at[s.Person].Approver.User}
		if s.State == "" || s.State == "open" {
			n.Doer = ""
			switch s.Who {
			case "manager":
				n.Doer = n.Approver
				n.Waits = n.Doer == "" && len(at[s.Person].Chain) > 0
			case "person", "named":
				id := s.Person
				if s.Who == "named" {
					id = s.Named
				}
				if p, ok := byID[id]; ok && !at[id].Gone {
					n.Doer, n.Waits = p.User, p.User == ""
				}
			}
			if day != "" && !s.Moved {
				n.Due = DueOn(day, int(s.Days), off)
			}
		}
		n.Changed = n.Due != dayOf(s.Due) || n.Doer != s.Doer || n.Approver != s.Approver
		out = append(out, n)
	}
	return out
}

// DueOn is the day that many days before or after on. One that falls on a
// weekend or a holiday is the working day before it, but never so that what
// comes on or after the day is asked before it: then it is the next one.
func DueOn(on string, days int, off []string) string {
	from, err := time.Parse(day, dayOf(on))
	if err != nil {
		return ""
	}
	holiday := make(map[string]bool, len(off))
	for _, d := range off {
		holiday[d] = true
	}
	rest := func(t time.Time) bool {
		return t.Weekday() == time.Saturday || t.Weekday() == time.Sunday || holiday[t.Format(day)]
	}
	due := from.AddDate(0, 0, days)
	d := due
	for i := 0; rest(d) && i < 60; i++ {
		d = d.AddDate(0, 0, -1)
	}
	if days >= 0 && d.Before(from) {
		d = due
		for i := 0; rest(d) && i < 60; i++ {
			d = d.AddDate(0, 0, 1)
		}
	}
	return d.Format(day)
}
