package when

import (
	"errors"
	"time"
)

// BookingGrid is what booked times start on, and what one claim holds of a
// person's time (forge 28n-1).
const BookingGrid = 30 * time.Minute

// MaxBooking is the longest time that can be booked.
const MaxBooking = 12 * time.Hour

// BookingArgs are what BookingTime needs (forge 28n-1).
type BookingArgs struct {
	Person string // whose time it is, a user id
	Start  string // the time asked for, RFC 3339
	Length time.Duration
	Before time.Duration // kept free before it
	After  time.Duration // and after
	Notice time.Duration // how long from now it must be at least
	Ahead  time.Duration // and at most; 0 for no limit
	Now    time.Time
}

// Booking is a time asked for, checked, with the claims that take it.
type Booking struct {
	OK      bool    `json:"ok"`
	Problem string  `json:"problem"` // why it cannot be booked, for the person asking
	Start   string  `json:"start"`   // UTC, as are the rest
	End     string  `json:"end"`
	From    string  `json:"from"` // with what is kept free before
	To      string  `json:"to"`   // and after
	Now     string  `json:"now"`
	Claims  []Claim `json:"claims"`
}

// Claim is one half hour of a person's time: two bookings of one time make
// the same claim, and only one of them can.
type Claim struct {
	ID    string `json:"id"` // <person>-<YYYYMMDDHHMM, UTC>
	Start string `json:"start"`
	End   string `json:"end"` // the booking's own when it ends inside the claim
}

// BookingTime checks a time asked for on a booking page or by a shop: an
// instant on the half hour, neither past, too soon nor too far ahead. It
// gives the claims that take it, one for each half hour it lasts; a time
// that cannot be read has none. Whether the person is free is not its to
// say.
func BookingTime(a BookingArgs) (Booking, error) {
	if a.Length <= 0 || a.Length > MaxBooking {
		return Booking{}, errors.New("a booking lasts from a minute to 12 hours")
	}
	say := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	if a.Person == "" {
		a.Person = "none"
	}
	t, err := time.Parse(time.RFC3339, a.Start)
	bad := err != nil
	if bad {
		t = a.Now
	}
	t = t.UTC()
	end := t.Add(a.Length)
	b := Booking{Start: say(t), End: say(end), From: say(t.Add(-a.Before)), To: say(end.Add(a.After)), Now: say(a.Now), Claims: []Claim{}}
	switch {
	case bad:
		b.Problem = "start must be an RFC 3339 instant"
		return b, nil
	case !t.Equal(t.Truncate(BookingGrid)):
		b.Problem = "start must be on the half hour"
		return b, nil
	case !t.After(a.Now):
		b.Problem = "that time has passed: choose another"
	case t.Before(a.Now.Add(a.Notice)):
		b.Problem = "that time is too soon to book"
	case a.Ahead > 0 && t.After(a.Now.Add(a.Ahead)):
		b.Problem = "that time is too far ahead to book"
	}
	b.OK = b.Problem == ""
	for at := t; at.Before(end); at = at.Add(BookingGrid) {
		to := at.Add(BookingGrid)
		if to.After(end) {
			to = end
		}
		b.Claims = append(b.Claims, Claim{ID: a.Person + "-" + at.Format("200601021504"), Start: say(at), End: say(to)})
	}
	return b, nil
}
