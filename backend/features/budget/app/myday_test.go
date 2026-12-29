package budgetapp_test

import (
	"fmt"
	"testing"
)

// The section of My day (099-125): the bills that fall on today or tomorrow,
// for the budget's owner and whom they share it with, nobody else.
func TestMyDay(t *testing.T) {
	s := newStack(t)
	plan, _ := s.job(ana)
	s.as(ana, "line.set", id(), o{"plan": plan, "name": "Rent", "kind": "bill", "amount": "1200", "every": "month", "start": "2027-01-01"})
	s.as(ana, "line.set", id(), o{"plan": plan, "name": "Phone", "kind": "bill", "amount": "40", "every": "month", "start": "2027-01-15"})
	s.as(ana, "line.set", id(), o{"plan": plan, "name": "Food", "kind": "spending", "amount": "150", "every": "week", "start": "2027-01-01"})
	day := func(who uint64, today, tomorrow string) string {
		t.Helper()
		var out struct{ Items []map[string]any }
		s.ask(who, "myDay", o{"today": today, "tomorrow": tomorrow}, &out)
		got := ""
		for _, x := range out.Items {
			got += fmt.Sprintf("%v|%v|%v|%v;", x["title"], x["detail"], x["due"], x["link"])
		}
		return got
	}
	want(t, "the last day of the year", day(ana, "2026-12-31", "2027-01-01"), "Rent|1200.00 USD|2027-01-01|workbench:budgetPlan/"+plan+";")
	want(t, "a day without bills", day(ana, "2027-01-05", "2027-01-06"), "")
	want(t, "Bo before", day(bo, "2026-12-31", "2027-01-01"), "")
}
