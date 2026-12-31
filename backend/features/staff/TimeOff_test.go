package staff_test

import (
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/staff"
)

func TestCount(t *testing.T) {
	four := map[string][]staff.Span{"mon": {{Start: "09:00", End: "17:00"}}, "tue": {{}}, "wed": {{}}, "sat": {{}}, "fri": {}}
	for _, c := range []struct {
		name, start, end, part string
		hours                  map[string][]staff.Span
		off                    []string
		dates                  string
		days                   float64
		from, to, problem      string
	}{
		{name: "over a weekend with a holiday", start: "2027-01-14", end: "2027-01-19", off: []string{"2027-01-18"}, dates: "2027-01-14 2027-01-15 2027-01-19", days: 3, from: "2027-01-14T06:00:00Z", to: "2027-01-20T06:00:00Z"},
		{name: "one day", start: "2027-01-14", dates: "2027-01-14", days: 1, from: "2027-01-14T06:00:00Z", to: "2027-01-15T06:00:00Z"},
		{name: "their own week", start: "2027-01-11", end: "2027-01-17", hours: four, dates: "2027-01-11 2027-01-12 2027-01-13 2027-01-16", days: 4, from: "2027-01-11T06:00:00Z", to: "2027-01-18T06:00:00Z"},
		{name: "over New Year", start: "2026-12-31", end: "2027-01-01", dates: "2026-12-31 2027-01-01", days: 2, from: "2026-12-31T06:00:00Z", to: "2027-01-02T06:00:00Z"},
		{name: "an afternoon", start: "2027-07-01", part: "afternoon", dates: "2027-07-01", days: 0.5, from: "2027-07-01T17:00:00Z", to: "2027-07-02T05:00:00Z"},
		{name: "half of more than a day", start: "2027-01-14", end: "2027-01-15", part: "morning", problem: "one day at a time"},
		{name: "a weekend", start: "2027-01-16", end: "2027-01-17", from: "2027-01-16T06:00:00Z", to: "2027-01-18T06:00:00Z", problem: "working day"},
		{name: "backwards", start: "2027-01-16", end: "2027-01-10", problem: "before the first"},
		{name: "too long", start: "2027-01-16", end: "2037-01-10", problem: "two years"},
		{name: "no date", start: "soon", problem: "first day"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := staff.Count(c.start, c.end, c.part, c.hours, c.off, "America/Chicago")
			if strings.Join(got.Dates, " ") != c.dates || got.Days != c.days && c.problem == "" || got.Start != c.from || got.End != c.to {
				t.Errorf("got %+v", got)
			}
			if (got.Problem == "") != (c.problem == "") || !strings.Contains(got.Problem, c.problem) {
				t.Errorf("problem %q", got.Problem)
			}
		})
	}
}

func TestBalances(t *testing.T) {
	n := func(f float64) *float64 { return &f }
	ana, bo := staff.Person{ID: "ana"}, staff.Person{ID: "bo"}
	starts := map[string]string{"ana": "2020-03-01", "bo": "2027-07-10"}
	kinds := []staff.Policy{
		{ID: "v", Name: "Vacation", Days: n(12), Carry: 3, From: 2026},
		{ID: "m", Name: "By month", Days: n(12), Accrual: "month", From: 2027},
		{ID: "u", Name: "Unpaid", From: 2026},
	}
	reqs := []staff.Request{
		{Person: "ana", Policy: "v", State: "approved", Dates: []string{"2026-12-31", "2027-01-04"}},
		{Person: "ana", Policy: "v", State: "approved", Part: "morning", Dates: []string{"2027-09-01"}},
		{Person: "ana", Policy: "v", State: "asked", Dates: []string{"2027-10-01"}},
		{Person: "ana", Policy: "v", State: "declined", Dates: []string{"2027-10-04"}},
		{Person: "ana", Policy: "u", State: "approved", Dates: []string{"2027-02-01"}},
		{Person: "bo", Policy: "m", State: "approved", Dates: []string{"2027-08-02", "2027-08-03", "2027-08-04"}},
	}
	adj := []staff.Adjust{{Person: "ana", Policy: "v", Year: 2027, Days: 2}}
	at := func(year int, person, policy string) staff.Balance {
		for _, b := range staff.Balances([]staff.Person{ana, bo}, starts, kinds, reqs, adj, "2027-08-15", year) {
			if b.Person == person && b.Policy == policy {
				return b
			}
		}
		t.Fatalf("no balance of %s for %s", policy, person)
		return staff.Balance{}
	}
	// 12 a year, 1 taken in 2026, so 3 of the 11 left carry over
	b := at(0, "ana", "v")
	if b.Carried != 3 || b.Allowed != 12 || b.Adjusted != 2 || b.Taken != 1 || b.Planned != 0.5 || b.Asked != 1 || b.Left != 15.5 {
		t.Errorf("vacation: %+v", b)
	}
	if b := at(2026, "ana", "v"); b.Carried != 0 || b.Taken != 1 || b.Left != 11 {
		t.Errorf("last year: %+v", b)
	}
	if b := at(2028, "ana", "v"); b.Carried != 3 || b.Left != 15 {
		t.Errorf("next year: %+v", b)
	}
	if b := at(0, "ana", "u"); b.Limited || b.Taken != 1 {
		t.Errorf("no limit: %+v", b)
	}
	// Bo began in July: 6 days for the half year, 2 of them earned by August, 3 taken
	if b := at(0, "bo", "m"); b.Allowed != 6 || b.Left != -1 || b.YearEnd != 3 {
		t.Errorf("by month: %+v", b)
	}
	if b := at(0, "bo", "v"); b.Allowed != 6 || b.Carried != 0 {
		// 2026 was before Bo began
		t.Errorf("first year: %+v", b)
	}
	// more taken than there was is owed the year after
	over := append(reqs, staff.Request{Person: "bo", Policy: "v", State: "approved", Dates: []string{"2027-11-01", "2027-11-02", "2027-11-03", "2027-11-04", "2027-11-05", "2027-11-08", "2027-11-09"}})
	for _, b := range staff.Balances([]staff.Person{bo}, starts, kinds, over, nil, "2027-08-15", 2028) {
		if b.Policy == "v" && (b.Carried != -1 || b.Left != 11) {
			t.Errorf("owed: %+v", b)
		}
	}
}
