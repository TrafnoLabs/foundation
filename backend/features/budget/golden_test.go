package budget

import (
	"encoding/json"
	"os"
	"testing"
)

// year is testdata/year: a made-up year and its figures, worked out apart
// from this code by year.py.
type year struct {
	Plan   Plan   `json:"plan"`
	Actual Actual `json:"actual"`
}
type figures struct {
	Months []struct {
		Month, In, Out, Saved, Left, Closing string
		Lines                                map[string]string
	}
	Paydays []struct{ ID, Day, Amount, Usual, Hours, Gross, Kept string }
	Low     struct{ Day, Balance string }
	Costs   map[string]string
	Bank    struct {
		Spent, Planned          map[string]string
		Came, Expected, Closing string
	}
	In, Out, Saved, Closing string
}

func golden(t *testing.T, name string, to any) {
	t.Helper()
	b, err := os.ReadFile("testdata/year/" + name)
	if err == nil {
		err = json.Unmarshal(b, to)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// A whole year comes out as somebody worked it out by other means, to the cent.
func TestGoldenYear(t *testing.T) {
	var y year
	var want figures
	golden(t, "year.json", &y)
	golden(t, "figures.json", &want)
	f := forecast(t, y.Plan, "2027-01-01", "2027-12-31")
	eq(t, "the year", []string{f.In, f.Out, f.Saved, f.Closing}, []string{want.In, want.Out, want.Saved, want.Closing})
	eq(t, "the lowest day", []string{f.Low.Day, f.Low.Balance}, []string{want.Low.Day, want.Low.Balance})
	eq(t, "months", len(f.Months), len(want.Months))
	for i, w := range want.Months {
		m := f.Months[i]
		eq(t, w.Month, []string{m.Month, m.In, m.Out, m.Saved, m.Left, m.Closing}, []string{w.Month, w.In, w.Out, w.Saved, w.Left, w.Closing})
		for _, l := range m.Lines {
			eq(t, w.Month+" "+l.ID, l.Amount, w.Lines[l.ID])
		}
		eq(t, w.Month+"'s lines", len(m.Lines), len(w.Lines))
	}
	eq(t, "paydays", len(f.Paydays), len(want.Paydays))
	of := map[string]Payday{}
	for _, p := range f.Paydays {
		of[p.ID] = p
	}
	for _, w := range want.Paydays {
		p := of[w.ID]
		eq(t, w.ID, []string{p.Day, p.Amount, p.Usual}, []string{w.Day, w.Amount, w.Usual})
		if w.Hours != "" {
			eq(t, w.ID+"'s hours", []string{p.Hours, p.Gross, p.Kept}, []string{w.Hours, w.Gross, w.Kept})
		}
	}
	eq(t, "days off", len(f.DaysOff), len(want.Costs))
	for _, o := range f.DaysOff {
		eq(t, "what "+o.ID+" costs", o.Cost, want.Costs[o.ID])
	}
}

// January as the bank gave it: what was spent beside what was planned, and
// the year going on from the bank's balance.
func TestGoldenBank(t *testing.T) {
	var y year
	var want figures
	golden(t, "year.json", &y)
	golden(t, "figures.json", &want)
	y.Plan.Actual = &y.Actual
	c := compared(t, y.Plan, "2027-01")
	eq(t, "January's pay", []string{c.Expected, c.Came}, []string{want.Bank.Expected, want.Bank.Came})
	for id, spent := range want.Bank.Spent {
		k := c.category(id)
		eq(t, id, []string{k.Planned, k.Spent}, []string{want.Bank.Planned[id], spent})
	}
	for _, i := range c.Items {
		eq(t, i.Name, i.State, "came")
	}
	f := made(t, y.Plan, "2027-01-01", "2027-12-31")
	eq(t, "the year from the bank's balance", f.Closing, want.Bank.Closing)
}
