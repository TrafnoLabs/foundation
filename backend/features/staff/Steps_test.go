package staff

import "testing"

func TestDueOn(t *testing.T) {
	// Monday 2027-01-11; the 6th is a holiday
	off := []string{"2027-01-06", "2027-01-18"}
	for _, c := range []struct {
		on   string
		days int
		want string
	}{
		{"2027-01-11", 0, "2027-01-11"},
		{"2027-01-11", -3, "2027-01-08"}, // the Friday itself
		{"2027-01-11", -2, "2027-01-08"}, // a Saturday
		{"2027-01-11", -5, "2027-01-05"}, // the holiday
		{"2027-01-11", 7, "2027-01-15"},  // a holiday on Monday, so Friday
		{"2027-01-16", 0, "2027-01-19"},  // a Saturday is never the Friday before they start
		{"2027-01-16", 1, "2027-01-19"},  // nor is what comes after it
		{"2027-01-16", -1, "2027-01-15"}, // what comes before stays before
		{"2027-01-11", 30, "2027-02-10"},
		{"", 3, ""},
	} {
		if got := DueOn(c.on, c.days, off); got != c.want {
			t.Errorf("%d days from %s is %s, not %s", c.days, c.on, got, c.want)
		}
	}
}

func TestSteps(t *testing.T) {
	people := []Person{{ID: "ana", User: "1", Manager: "ben"}, {ID: "ben", User: "2", Manager: "cleo"}, {ID: "cleo", User: "3"}, {ID: "dot", Manager: "ben"}, {ID: "eve", User: "5", Left: "2027-01-01"}}
	places := Tree(people, "2027-01-02")
	steps := []Step{
		{ID: "a", Person: "ana", Who: "person"},
		{ID: "b", Person: "ana", Who: "manager", Days: -3, State: "open"},
		{ID: "c", Person: "ana", Who: "admins", Due: "2027-01-07", Moved: true, State: "open"},
		{ID: "d", Person: "ana", Who: "named", Named: "cleo"},
		{ID: "e", Person: "ana", Who: "named", Named: "eve"},
		{ID: "f", Person: "ana", Who: "manager", State: "done", Doer: "9", Due: "2027-01-04", Approver: "2"},
		{ID: "g", Person: "dot", Who: "person"},
	}
	want := []Set{
		{ID: "a", Due: "2027-01-11", Doer: "1", Approver: "2", Changed: true},
		{ID: "b", Due: "2027-01-08", Doer: "2", Approver: "2", Changed: true},
		{ID: "c", Due: "2027-01-07", Approver: "2", Changed: true},
		{ID: "d", Due: "2027-01-11", Doer: "3", Approver: "2", Changed: true},
		{ID: "e", Due: "2027-01-11", Approver: "2", Changed: true}, // who left does nothing more
		{ID: "f", Due: "2027-01-04", Doer: "9", Approver: "2"},     // what was done stays theirs
		{ID: "g", Due: "2027-01-11", Approver: "2", Waits: true, Changed: true},
	}
	for i, got := range Steps(steps, people, places, "2027-01-11", nil) {
		if got != want[i] {
			t.Errorf("%+v, not %+v", got, want[i])
		}
	}
	if got := Steps([]Step{{ID: "a", Person: "ana", Who: "manager", State: "open", Due: "2027-01-08", Doer: "2", Approver: "2"}}, people, places, "", nil)[0]; got.Changed {
		t.Errorf("without a day nothing moves: %+v", got)
	}
}
