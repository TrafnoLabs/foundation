package budgetsheet

import (
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/budget"
	"github.com/SgtFlame/foundation/backend/features/sheets"
)

const today = "2027-01-11"

func plan() budget.Plan {
	return budget.Plan{Currency: "USD", Opening: "1000", OpeningDay: "2027-01-10",
		Incomes: []budget.Income{
			{ID: "job", Name: "Job", Kind: "hourly", Rate: "50", Every: "twoWeeks", Start: "2027-01-04", PayLag: 5, KeptPercent: "20"},
			{ID: "gift", Name: "Gift", Kind: "once", Rate: "100", Start: "2027-03-02"},
		},
		DaysOff:   []budget.DayOff{{Day: "2027-01-18"}},
		Paychecks: []budget.Paycheck{{Income: "job", Period: "2027-02-01", Hours: "70"}, {Income: "job", Period: "2027-02-15", Amount: "3000"}},
		Lines: []budget.Line{
			{ID: "rent", Name: "Rent", Kind: "bill", Amount: "1200", Every: "month", Start: "2027-01-01"},
			{ID: "car", Name: "Car", Kind: "bill", Amount: "300", Every: "quarter", Start: "2027-02-05"},
			{ID: "food", Name: "Food", Kind: "spending", Amount: "310", Every: "month", Start: "2027-01-01"},
		},
		Months: []budget.Month{{Line: "food", Month: "2027-01", Amount: "400"}, {Line: "rent", Month: "2027-06", Amount: "1250", Note: "Raised"}},
	}
}

func cell(t *testing.T, d sheets.Data, row, column string) sheets.Cell {
	t.Helper()
	r, ok := rows(d)[row]
	if !ok {
		t.Fatalf("no row %s", row)
	}
	return r.Cells[column]
}

func TestPlanTable(t *testing.T) {
	d, err := PlanTable(plan(), today)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Check(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ row, column, v, k, base string }{
		{"rent", "every", "1200.00", "typed", ""},
		{"rent", "m2027-01", "0.00", "", ""}, // looked at below
		{"rent", "m2027-06", "1250.00", "changed", "1200.00"},
		{"rent", "m2027-07", "1200.00", "worked", ""},
		{"car", "every", "100.00", "fixed", ""},
		{"car", "m2027-02", "300.00", "worked", ""},
		{"car", "m2027-03", "0.00", "worked", ""},
		// The whole month, though the budget begins on the 11th
		{"food", "m2027-01", "400.00", "changed", "310.00"},
		{"gift", "m2027-03", "100.00", "fixed", ""},
		{"_out", "m2027-02", "1810.00", "worked", ""},
	} {
		if c.k == "" {
			continue
		}
		got := cell(t, d, c.row, c.column)
		if text(got.V) != c.v || got.K != c.k || text(got.Base) != c.base {
			t.Errorf("%s %s is %+v, not %s %s %s", c.row, c.column, got, c.v, c.k, c.base)
		}
	}
	if v := cell(t, d, "rent", "m2027-01"); text(v.V) != "1200.00" {
		t.Errorf("rent in the month the budget begins is %v", v)
	}
	f, _ := budget.Make(plan(), "2027-01-01", "2027-12-31")
	for i, m := range f.Months {
		if got := cell(t, d, "_balance", "m"+m.Month); got.V != m.Closing {
			t.Errorf("month %d ends with %v, not %s", i, got.V, m.Closing)
		}
	}
	if len(d.Columns) != 14 || d.Columns[7].Name != "June" {
		t.Errorf("columns %+v", d.Columns)
	}
}

func TestPaydaysTable(t *testing.T) {
	d, err := PaydaysTable(plan(), today)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Check(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ row, column, v, k, base string }{
		{"job_2027-01-04", "off", "8", "", ""}, // the 18th is in the next period
		{"job_2027-02-01", "hours", "70", "changed", "80"},
		{"job_2027-02-01", "amount", "2800.00", "worked", ""},
		{"job_2027-02-15", "hours", "80", "worked", ""},
		{"job_2027-02-15", "amount", "3000.00", "changed", "3200.00"},
		{"gift_2027-03-02", "hours", "", "fixed", ""},
	} {
		if c.column == "off" {
			c.row, c.v = "job_2027-01-18", "8"
		}
		got := cell(t, d, c.row, c.column)
		if text(got.V) != c.v || got.K != c.k || text(got.Base) != c.base {
			t.Errorf("%s %s is %+v, not %s %s %s", c.row, c.column, got, c.v, c.k, c.base)
		}
	}
}

func ch(row, column string, value, seen any) sheets.Change {
	return sheets.Change{Row: row, Column: column, Value: value, Seen: seen}
}

func TestWritePlan(t *testing.T) {
	c, bad, err := WritePlan(plan(), today, sheets.Write{
		Changes: []sheets.Change{
			ch("rent", "every", 1300, "1200"), ch("rent", "name", "The rent", "Rent"), ch("gift", "name", "Prize", "Gift"),
			ch("rent", "m2027-06", nil, "1250.00"), ch("car", "m2027-03", "33.336", 0), ch("food", "m2027-05", nil, "310"),
		},
		Add:    []sheets.Add{{Key: "phone", Row: "_new", Cells: map[string]any{"name": "Phone", "every": "45", "m2027-04": "60"}}},
		Remove: []string{"food"},
	})
	// food is taken out and typed in at once
	if err != nil || len(bad) != 1 || bad[0].Path != "changes.5" {
		t.Fatalf("%v %v %+v", err, bad, c)
	}
	c, bad, err = WritePlan(plan(), today, sheets.Write{
		Changes: []sheets.Change{
			ch("rent", "every", 1300, "1200"), ch("rent", "name", "The rent", "Rent"), ch("gift", "name", "Prize", "Gift"),
			ch("rent", "m2027-06", nil, "1250.00"), ch("car", "m2027-03", "33.336", 0),
		},
		Add:    []sheets.Add{{Key: "phone", Row: "_new", Cells: map[string]any{"name": "Phone", "every": "45", "m2027-04": "60"}}},
		Remove: []string{"food"},
	})
	if err != nil || len(bad) > 0 {
		t.Fatal(err, bad)
	}
	if len(c.Incomes) != 1 || c.Incomes[0].Set["name"] != "Prize" {
		t.Errorf("incomes %+v", c.Incomes)
	}
	if len(c.Lines) != 3 || c.Lines[0].Set["amount"] != "1300" || c.Lines[0].Set["name"] != "The rent" || !c.Lines[1].New || c.Lines[1].Set["start"] != "2027-02-01" || !c.Lines[2].Delete {
		t.Errorf("lines %+v", c.Lines)
	}
	if len(c.Months) != 4 || !c.Months[0].Delete || !c.Months[1].New || c.Months[1].Set["amount"] != "33.34" || c.Months[2].ID != "phone_2027-04" || c.Months[3].ID != "food_2027-01" || !c.Months[3].Delete {
		t.Errorf("months %+v", c.Months)
	}
}

func TestRefused(t *testing.T) {
	for _, c := range []struct {
		w          sheets.Write
		path, says string
	}{
		{sheets.Write{Changes: []sheets.Change{ch("rent", "m2027-07", 5, 1100)}}, "changes.0", "Somebody made this 1200.00 meanwhile"},
		{sheets.Write{Changes: []sheets.Change{ch("_left", "m2027-07", 5, nil)}}, "changes.0", "worked out"},
		{sheets.Write{Changes: []sheets.Change{ch("car", "every", 5, "100")}}, "changes.0", "It is 300.00 every quarter"},
		{sheets.Write{Changes: []sheets.Change{ch("rent", "every", nil, "1200")}}, "changes.0", "type 0"},
		{sheets.Write{Changes: []sheets.Change{ch("rent", "every", "-4", "1200")}}, "changes.0", "without a minus"},
		{sheets.Write{Changes: []sheets.Change{ch("rent", "every", "lots", "1200")}}, "changes.0", ""},
		{sheets.Write{Changes: []sheets.Change{ch("job", "m2027-02", "4", cellOf("job", "m2027-02"))}}, "changes.0", "paychecks"},
		{sheets.Write{Changes: []sheets.Change{ch("none", "every", "4", "")}}, "changes.0", "not there"},
		{sheets.Write{Remove: []string{"job"}}, "remove.0", "Pay tab"},
		{sheets.Write{Add: []sheets.Add{{Key: "x", Row: "_new", Cells: map[string]any{"name": "X"}}}}, "add.0.cells.every", "amount"},
		{sheets.Write{Add: []sheets.Add{{Key: "x", Row: "_new", Cells: map[string]any{"every": "3"}}}}, "add.0.cells.name", "name"},
		{sheets.Write{Add: []sheets.Add{{Key: "rent", Row: "_new", Cells: map[string]any{"name": "X", "every": "3"}}}}, "add.0", "already"},
	} {
		out, bad, err := WritePlan(plan(), today, c.w)
		if err != nil || len(bad) != 1 || bad[0].Path != c.path || !strings.Contains(bad[0].Message, c.says) || len(out.Lines)+len(out.Months) > 0 {
			t.Errorf("%+v: %v %+v", c.w, err, bad)
		}
	}
}

func cellOf(row, column string) any {
	d, _ := PlanTable(plan(), today)
	return rows(d)[row].Cells[column].V
}

func TestWritePaydays(t *testing.T) {
	c, bad, err := WritePaydays(plan(), today, sheets.Write{Changes: []sheets.Change{
		ch("job_2027-01-18", "hours", 60, 72), ch("job_2027-02-01", "hours", nil, 70), ch("job_2027-02-15", "hours", "64", "80"), ch("job_2027-03-01", "amount", "10", "3200"),
	}})
	if err != nil || len(bad) > 0 {
		t.Fatal(err, bad)
	}
	p := c.Paychecks
	if len(p) != 4 || !p[0].New || p[0].Set["hours"] != "60" || !p[1].Delete || p[2].New || p[2].Set["hours"] != "64" || p[2].Set["amount"] != nil || p[3].Set["amount"] != "10" {
		t.Errorf("%+v", p)
	}
	for _, x := range []struct {
		c    sheets.Change
		says string
	}{
		{ch("job_2027-01-18", "hours", 60, 80), "Somebody made this 72 meanwhile"},
		{ch("job_2027-01-18", "gross", 60, cellPay("job_2027-01-18", "gross")), "Only"},
		{ch("gift_2027-03-02", "hours", 60, nil), "hourly"},
		{ch("_total", "amount", 60, nil), "worked out"},
	} {
		if _, bad, _ := WritePaydays(plan(), today, sheets.Write{Changes: []sheets.Change{x.c}}); len(bad) != 1 || !strings.Contains(bad[0].Message, x.says) {
			t.Errorf("%+v: %+v", x.c, bad)
		}
	}
}

func cellPay(row, column string) any {
	d, _ := PaydaysTable(plan(), today)
	return rows(d)[row].Cells[column].V
}

func TestCameIsNotTypedOver(t *testing.T) {
	p := plan()
	p.Actual = &budget.Actual{AsOf: "2027-01-23", Accounts: []budget.ActualAccount{{ID: "a", Kind: "checking", Balance: "5000"}},
		Lines: []budget.ActualLine{{ID: "l", Account: "a", Day: "2027-01-22", Amount: "3200", Description: "JOB PAYROLL", Planned: "pay:job_2027-01-04"}}}
	d, err := PaydaysTable(p, "2027-01-24")
	if err != nil {
		t.Fatal(err)
	}
	if c := cell(t, d, "job_2027-01-04", "came"); text(c.V) != "3200.00" {
		t.Fatalf("came %+v", c)
	}
	if _, bad, _ := WritePaydays(p, "2027-01-24", sheets.Write{Changes: []sheets.Change{ch("job_2027-01-04", "hours", 3, 80)}}); len(bad) != 1 || !strings.Contains(bad[0].Message, "came already") {
		t.Errorf("%+v", bad)
	}
}
