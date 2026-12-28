package budgetsheet

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/budget"
	"github.com/SgtFlame/foundation/backend/features/sheets"
	"github.com/SgtFlame/foundation/backend/features/text/xlsx"
)

const yearDir = "../testdata/year/"

var update = flag.Bool("update", false, "write tables.json again, which the browser's test reads")

// tables are both tables, as the browser is given them.
type tables struct {
	Plan    sheets.Data `json:"plan"`
	Paydays sheets.Data `json:"paydays"`
}

type figures struct {
	Months []struct {
		Month, In, Out, Saved, Left, Closing string
		Lines                                map[string]string
	}
	Paydays []struct{ ID, Day, Amount, Hours, Gross, Kept string }
}

func readYear(t *testing.T, name string, to any) {
	t.Helper()
	b, err := os.ReadFile(yearDir + name)
	if err == nil {
		err = json.Unmarshal(b, to)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// The year of budget/testdata/year as the two tables: every figure is the
// one worked out apart from this code, to the cent.
func TestGoldenTables(t *testing.T) {
	var y struct{ Plan budget.Plan }
	var want figures
	readYear(t, "year.json", &y)
	readYear(t, "figures.json", &want)
	plan, err := PlanTable(y.Plan, "2027-01-01")
	if err != nil {
		t.Fatal(err)
	}
	paydays, err := PaydaysTable(y.Plan, "2027-01-01")
	if err != nil {
		t.Fatal(err)
	}
	is := func(d sheets.Data, row, column, want string) {
		t.Helper()
		for _, r := range d.Rows {
			if r.ID == row {
				if got := fmt.Sprint(r.Cells[column].V); got != want {
					t.Errorf("%s in %s: got %s, want %s", row, column, got, want)
				}
				return
			}
		}
		t.Errorf("no row %s", row)
	}
	for _, m := range want.Months {
		c := column(m.Month)
		for row, v := range map[string]string{totalIn: m.In, totalOut: m.Out, totalSaved: m.Saved, totalLeft: m.Left, totalEnd: m.Closing} {
			is(plan, row, c, v)
		}
		for line, v := range m.Lines {
			is(plan, line, c, v)
		}
	}
	for _, p := range want.Paydays {
		is(paydays, p.ID, colDay, p.Day)
		is(paydays, p.ID, colAmount, p.Amount)
		if p.Hours != "" {
			is(paydays, p.ID, colHours, p.Hours)
			is(paydays, p.ID, colGross, p.Gross)
			is(paydays, p.ID, colKept, p.Kept)
		}
	}

	now, _ := json.MarshalIndent(tables{plan, paydays}, "", " ")
	now = append(now, '\n')
	if *update {
		if err := os.WriteFile(yearDir+"tables.json", now, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if kept, err := os.ReadFile(yearDir + "tables.json"); err != nil || !bytes.Equal(kept, now) {
		t.Errorf("tables.json is not what the tables are now (%v): run with -update, then sheets/golden.test.ts of the browser's code", err)
	}
}

// The same year as an Excel file. book.json is what the browser gives to be
// written (sheets/golden.test.ts); read back, the file holds every figure.
func TestGoldenExcel(t *testing.T) {
	var want figures
	readYear(t, "figures.json", &want)
	raw, err := os.ReadFile(yearDir + "book.json")
	if err != nil {
		t.Fatal(err)
	}
	file, err := xlsx.InProcess{}.Write(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	back, err := xlsx.InProcess{}.Read(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	var book struct {
		Sheets []struct {
			Name  string
			Cells [][]any
		}
	}
	if err := json.Unmarshal(back, &book); err != nil || len(book.Sheets) != 2 {
		t.Fatalf("%v: %d sheets", err, len(book.Sheets))
	}
	// what is at a row (by its first cell, or its place) and a column
	grid := func(i int) map[[2]int]any {
		g := map[[2]int]any{}
		for _, c := range book.Sheets[i].Cells {
			if len(c) > 3 {
				g[[2]int{int(c[0].(float64)), int(c[1].(float64))}] = c[3]
			}
		}
		return g
	}
	cents := func(v any) string {
		n, ok := v.(float64)
		if !ok {
			return fmt.Sprint(v)
		}
		return strconv.FormatFloat(n, 'f', 2, 64)
	}
	plan, rowOf := grid(0), map[string]int{}
	for at, v := range plan {
		if name, ok := v.(string); ok && at[1] == 0 {
			rowOf[name] = at[0]
		}
	}
	var y struct{ Plan budget.Plan }
	readYear(t, "year.json", &y)
	for i, m := range want.Months {
		rows := map[string]string{"In": m.In, "Out": m.Out, "Put aside": m.Saved, "Left": m.Left, "In the account at month's end": m.Closing}
		for _, l := range y.Plan.Lines {
			rows[l.Name] = m.Lines[l.ID]
		}
		for name, v := range rows {
			r, there := rowOf[name]
			if got := cents(plan[[2]int{r, 2 + i}]); !there || got != v {
				t.Errorf("%s in %s: got %s, want %s", name, m.Month, got, v)
			}
		}
	}
	paydays, amounts := grid(1), map[string]int{}
	for at, v := range paydays {
		if at[1] == 7 {
			amounts[cents(v)]++
		}
	}
	for _, p := range want.Paydays {
		if amounts[p.Amount]--; amounts[p.Amount] < 0 {
			t.Errorf("no paycheck of %s", p.Amount)
		}
	}
}
