package when

import (
	"strings"
	"testing"
	"time"
)

func TestBookingTime(t *testing.T) {
	now := time.Date(2027, 3, 12, 15, 10, 0, 0, time.UTC)
	ask := func(start string, min int, mod func(*BookingArgs)) Booking {
		t.Helper()
		a := BookingArgs{Person: "7", Start: start, Length: time.Duration(min) * time.Minute, Notice: 4 * time.Hour, Ahead: 21 * 24 * time.Hour, Now: now}
		if mod != nil {
			mod(&a)
		}
		b, err := BookingTime(a)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, c := range []struct{ start, problem string }{
		{"2027-03-12T19:30:00Z", ""},
		{"2027-03-12T13:30:00-06:00", ""},
		{"2027-03-15T15:30:00+05:30", ""}, // India's half hour is on the grid
		{"2027-03-15T15:15:00Z", "on the half hour"},
		{"2027-03-15T15:30:01Z", "on the half hour"},
		{"2027-03-12T15:00:00Z", "has passed"},
		{"2027-03-12T19:00:00Z", "too soon"},
		{"2027-04-02T15:30:00Z", "too far ahead"},
		{"tomorrow", "RFC 3339"},
		{"", "RFC 3339"},
	} {
		b := ask(c.start, 30, nil)
		if b.OK != (c.problem == "") || !strings.Contains(b.Problem, c.problem) {
			t.Errorf("%q: %+v, want %q", c.start, b, c.problem)
		}
	}
	// one claim for each half hour, the last ending with the booking
	for min, want := range map[int]string{
		15: "7-202703151500 15:00-15:15",
		45: "7-202703151500 15:00-15:30, 7-202703151530 15:30-15:45",
		90: "7-202703151500 15:00-15:30, 7-202703151530 15:30-16:00, 7-202703151600 16:00-16:30",
	} {
		var got []string
		for _, c := range ask("2027-03-15T10:00:00-05:00", min, nil).Claims {
			got = append(got, c.ID+" "+c.Start[11:16]+"-"+c.End[11:16])
		}
		if s := strings.Join(got, ", "); s != want {
			t.Errorf("%d minutes: %s", min, s)
		}
	}
	// over the clock change in Chicago, March 14: an hour is an hour
	b := ask("2027-03-14T01:30:00-06:00", 60, func(a *BookingArgs) { a.Before, a.After = 15*time.Minute, 10*time.Minute })
	if b.Start != "2027-03-14T07:30:00Z" || b.End != "2027-03-14T08:30:00Z" || b.From != "2027-03-14T07:15:00Z" || b.To != "2027-03-14T08:40:00Z" || len(b.Claims) != 2 {
		t.Errorf("over the clock change: %+v", b)
	}
	if b := ask("later", 30, nil); len(b.Claims) != 0 {
		t.Errorf("a time that is none claims: %+v", b)
	}
	if _, err := BookingTime(BookingArgs{Start: "2027-03-15T15:00:00Z", Now: now}); err == nil {
		t.Error("a booking of no length")
	}
}
