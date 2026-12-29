package budget

import (
	"reflect"
	"testing"
)

// The bills of two days over several budgets (099-125): each on its day, at
// what it costs that month, and nothing else.
func TestDue(t *testing.T) {
	bill := func(id, name, amount, every, start string) Line {
		return Line{ID: id, Name: name, Kind: Bill, Amount: amount, Every: every, Start: start}
	}
	home := BillsOf{ID: "home", Name: "Home", Currency: "USD", Lines: []Line{
		bill("rent", "Rent", "1200", "month", "2026-01-31"), // the last day of a shorter month
		bill("phone", "Phone", "40", "month", "2026-01-01"),
		bill("gym", "Gym", "30", "week", "2026-06-03"),
		bill("old", "Old", "9", "once", "2026-06-29"),
		{ID: "food", Name: "Food", Kind: Spending, Amount: "600", Every: "month", Start: "2026-01-01"},
		bill("broken", "Broken", "5", "now and then", "2026-01-30"),
	}, Months: []Month{{Line: "phone", Month: "2026-07", Amount: "55.5"}, {Line: "rent", Month: "2026-07", Amount: "0"}}}
	trip := BillsOf{ID: "trip", Name: "Trip", Currency: "JPY", Lines: []Line{bill("hotel", "Hotel", "9000", "once", "2026-06-30")}}
	got, err := Due([]BillsOf{home, trip}, "2026-06-30", "2026-07-01")
	want := []BillDue{
		{Plan: "trip", PlanName: "Trip", Line: "hotel", Name: "Hotel", Day: "2026-06-30", Amount: "9000", Currency: "JPY"},
		{Plan: "home", PlanName: "Home", Line: "rent", Name: "Rent", Day: "2026-06-30", Amount: "1200.00", Currency: "USD"},
		{Plan: "home", PlanName: "Home", Line: "gym", Name: "Gym", Day: "2026-07-01", Amount: "30.00", Currency: "USD"},
		{Plan: "home", PlanName: "Home", Line: "phone", Name: "Phone", Day: "2026-07-01", Amount: "55.50", Currency: "USD"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := Due(nil, "2026-07-01", "2026-06-30"); err == nil {
		t.Error("the last day came before the first")
	}
}
