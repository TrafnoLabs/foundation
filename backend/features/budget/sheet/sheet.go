// Package budgetsheet is a personal budget as two tables of a spreadsheet
// (forge 83c-1): Plan, a row for each source of income and each line with
// its months, and Paydays, a row for each paycheck. It gives the tables from
// a budget's records and turns what was typed in them into changes of those
// records. It is pure: it reads no record and writes none.
package budgetsheet

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/budget"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	"github.com/SgtFlame/foundation/backend/features/sheets"
)

// The tables, by the kind a sheet keeps.
const (
	Plan    = "budget.plan"
	Paydays = "budget.paydays"
)

// The rows that are no record of the budget's.
const (
	newRow     = "_new"
	totalIn    = "_in"
	totalOut   = "_out"
	totalSaved = "_saved"
	totalLeft  = "_left"
	totalEnd   = "_balance"
	totalPay   = "_total"
)

// The columns of Plan before its months, and those of Paydays.
const (
	colName  = "name"
	colEvery = "every"

	colDay    = "day"
	colUsual  = "usual"
	colOff    = "off"
	colHours  = "hours"
	colGross  = "gross"
	colKept   = "kept"
	colAmount = "amount"
	colCame   = "came"
)

const months = 12 // from the present one

const beforeIt = "The budget begins after this month"

// Window is the days the tables are of: from the first of today's month to
// the end of the twelfth.
func Window(today string) (from, to string, err error) {
	d, err := budget.ParseDay(today)
	if err != nil {
		return "", "", err
	}
	first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
	return first.Format(time.DateOnly), first.AddDate(0, months, -1).Format(time.DateOnly), nil
}

// money is how a currency's amounts are shown.
func money(currency string) string {
	if n := budget.Scale(currency); n > 0 {
		return "#,##0." + strings.Repeat("0", n)
	}
	return "#,##0"
}

func column(month string) string { return "m" + month }

// often says how often a line comes, after its amount.
var often = map[string]string{"once": "once", "week": "every week", "twoWeeks": "every two weeks", "fourWeeks": "every four weeks", "month": "every month",
	"twoMonths": "every two months", "quarter": "every quarter", "halfYear": "twice a year", "year": "every year"}

// inYear is how many times a line comes in twelve months.
var inYear = map[string]*big.Rat{"week": big.NewRat(52, 1), "twoWeeks": big.NewRat(26, 1), "fourWeeks": big.NewRat(13, 1), "month": big.NewRat(12, 1),
	"twoMonths": big.NewRat(6, 1), "quarter": big.NewRat(4, 1), "halfYear": big.NewRat(2, 1), "year": big.NewRat(1, 1)}

// everyMonth is a line's cell in Every month: its own amount when it comes
// every month, else what that is a month.
func everyMonth(l budget.Line, scale int) sheets.Cell {
	amount, err := decimal.Parse(l.Amount)
	if err != nil {
		return sheets.Cell{K: sheets.Fixed}
	}
	if l.Every == "month" {
		return sheets.Cell{V: amount.FloatString(scale), K: sheets.Typed}
	}
	c := sheets.Cell{K: sheets.Fixed, Note: amount.FloatString(scale) + " " + often[l.Every]}
	if n := inYear[l.Every]; n != nil {
		amount.Mul(amount, n).Quo(amount, big.NewRat(12, 1))
		c.V = decimal.Round(amount, scale, decimal.HalfUp).FloatString(scale)
	}
	return c
}

// lineCell is a line in one month.
func lineCell(lm budget.LineMonth) sheets.Cell {
	if lm.Changed {
		return sheets.Cell{V: lm.Whole, K: sheets.Changed, Base: lm.WholeUsual, Note: lm.Note}
	}
	return sheets.Cell{V: lm.Whole, K: sheets.Worked}
}

// PlanTable is the table Plan as it stands today.
func PlanTable(p budget.Plan, today string) (sheets.Data, error) {
	from, to, err := Window(today)
	if err != nil {
		return sheets.Data{}, err
	}
	f, err := budget.Make(p, from, to)
	if err != nil {
		return sheets.Data{}, err
	}
	scale, look := budget.Scale(p.Currency), money(p.Currency)
	d := sheets.Data{Removes: true, Columns: []sheets.Column{
		{ID: colName, Name: "Name", Type: "text", Editable: true, Width: 170},
		{ID: colEvery, Name: "Every month", Type: "number", Format: look, Editable: true, Width: 110},
	}, Rows: []sheets.Row{}}
	of := map[string]budget.MonthSum{}
	for _, m := range f.Months {
		of[m.Month] = m
	}
	first, _ := budget.ParseDay(from)
	keys := make([]string, months)
	for i := range keys {
		m := first.AddDate(0, i, 0)
		keys[i] = m.Format("2006-01")
		d.Columns = append(d.Columns, sheets.Column{ID: column(keys[i]), Name: m.Month().String(), Type: "number", Format: look, Editable: true, Width: 100})
	}
	last, _ := budget.ParseDay(to)
	d.Title = "Plan, " + first.Format("January 2006") + " to " + last.Format("January 2006")

	for _, inc := range p.Incomes {
		r := sheets.Row{ID: inc.ID, Cells: map[string]sheets.Cell{colName: {V: inc.Name, K: sheets.Typed}}}
		sum := new(big.Rat)
		n := int64(0)
		for i, k := range keys {
			c := sheets.Cell{V: decimal.Text(new(big.Rat), scale), K: sheets.Fixed}
			for _, im := range of[k].Incomes {
				if im.ID == inc.ID {
					c.V = im.Amount
					if i > 0 { // the present month may have begun before the budget
						v, _ := decimal.Parse(im.Amount)
						sum.Add(sum, v)
						n++
					}
				}
			}
			r.Cells[column(k)] = c
		}
		every := sheets.Cell{K: sheets.Fixed, Note: "Once"}
		if inc.Kind != budget.Once && n > 0 {
			every = sheets.Cell{V: decimal.Round(sum.Quo(sum, big.NewRat(n, 1)), scale, decimal.HalfUp).FloatString(scale), K: sheets.Fixed, Note: "On average; each paycheck is a row of Paydays"}
		}
		r.Cells[colEvery] = every
		d.Rows = append(d.Rows, r)
	}
	for _, l := range p.Lines {
		r := sheets.Row{ID: l.ID, Cells: map[string]sheets.Cell{colName: {V: l.Name, K: sheets.Typed}, colEvery: everyMonth(l, scale)}}
		for _, k := range keys {
			for _, lm := range of[k].Lines {
				if lm.ID == l.ID {
					r.Cells[column(k)] = lineCell(lm)
				}
			}
		}
		for _, k := range keys {
			if _, there := r.Cells[column(k)]; !there {
				r.Cells[column(k)] = sheets.Cell{K: sheets.Fixed, Note: beforeIt}
			}
		}
		d.Rows = append(d.Rows, r)
	}
	d.Rows = append(d.Rows, sheets.Row{ID: newRow, Kind: sheets.New, Needs: []string{colName, colEvery}, Cells: map[string]sheets.Cell{}})

	for _, t := range []struct {
		id, name string
		of       func(budget.MonthSum) string
	}{
		{totalIn, "In", func(m budget.MonthSum) string { return m.In }},
		{totalOut, "Out", func(m budget.MonthSum) string { return m.Out }},
		{totalSaved, "Put aside", func(m budget.MonthSum) string { return m.Saved }},
		{totalLeft, "Left", func(m budget.MonthSum) string { return m.Left }},
		{totalEnd, "In the account at month's end", func(m budget.MonthSum) string { return m.Closing }},
	} {
		r := sheets.Row{ID: t.id, Kind: sheets.Total, Cells: map[string]sheets.Cell{colName: {V: t.name}}}
		for _, k := range keys {
			m, there := of[k]
			if !there {
				continue
			}
			c := sheets.Cell{V: t.of(m), K: sheets.Worked}
			if m.Partial && t.id != totalEnd {
				c.Note = "Counts only the days after the budget's opening day"
			} else if f.AsOf != "" && k <= f.AsOf[:7] {
				c.Note = "What the bank says until " + f.AsOf + ", then the plan"
			}
			r.Cells[column(k)] = c
		}
		d.Rows = append(d.Rows, r)
	}
	return d, nil
}

// PaydaysTable is the table Paydays as it stands today.
func PaydaysTable(p budget.Plan, today string) (sheets.Data, error) {
	from, to, err := Window(today)
	if err != nil {
		return sheets.Data{}, err
	}
	f, err := budget.Make(p, from, to)
	if err != nil {
		return sheets.Data{}, err
	}
	look, scale := money(p.Currency), budget.Scale(p.Currency)
	const hours = "0.##"
	d := sheets.Data{Title: "Paydays", Columns: []sheets.Column{
		{ID: colName, Name: "Paycheck", Type: "text", Width: 150},
		{ID: colDay, Name: "Payday", Type: "date", Format: "mmm d, yyyy", Width: 110},
		{ID: colUsual, Name: "Usual hours", Type: "number", Format: hours, Width: 95},
		{ID: colOff, Name: "Hours off", Type: "number", Format: hours, Width: 85},
		{ID: colHours, Name: "Hours", Type: "number", Format: hours, Editable: true, Width: 75},
		{ID: colGross, Name: "Before", Type: "number", Format: look, Width: 100},
		{ID: colKept, Name: "Kept back", Type: "number", Format: look, Width: 100},
		{ID: colAmount, Name: "Arrives", Type: "number", Format: look, Editable: true, Width: 100},
		{ID: colCame, Name: "Came", Type: "number", Format: look, Width: 100},
	}, Rows: []sheets.Row{}}
	sums := map[string]*big.Rat{colHours: {}, colGross: {}, colKept: {}, colAmount: {}, colCame: {}}
	came := false
	for _, pd := range f.Paydays {
		amount := pd.Amount
		r := sheets.Row{ID: pd.ID, Name: pd.Name + " " + pd.Day, Cells: map[string]sheets.Cell{
			colName: {V: pd.Name}, colDay: {V: pd.Day},
			colUsual: number(pd.UsualHours), colOff: number(pd.HoursOff), colGross: number(pd.Gross), colKept: number(pd.Kept), colCame: number(pd.Came),
			colHours: {K: sheets.Fixed}, colAmount: {V: amount, K: sheets.Worked, Note: pd.Working},
		}}
		if pd.Kind == budget.Hourly {
			r.Cells[colHours] = sheets.Cell{V: pd.Hours, K: sheets.Worked}
		}
		switch pd.Changed {
		case "hours":
			usual, _ := decimal.Parse(pd.UsualHours)
			off, _ := decimal.Parse(pd.HoursOff)
			r.Cells[colHours] = sheets.Cell{V: pd.Hours, K: sheets.Changed, Base: decimal.Text(usual.Sub(usual, off), 0), Note: pd.Note}
		case "amount":
			r.Cells[colAmount] = sheets.Cell{V: amount, K: sheets.Changed, Base: pd.Usual, Note: pd.Note}
			// It is worked out from no hours, so those stand as they are
		}
		if pd.Came != "" {
			came = true
			for _, id := range []string{colHours, colAmount} {
				c := r.Cells[id]
				r.Cells[id] = sheets.Cell{V: c.V, K: sheets.Fixed, Note: "It came on " + pd.CameDay}
			}
		}
		d.Rows = append(d.Rows, r)
		for id, s := range sums {
			if v, err := decimal.Parse(r.Cells[id].V); err == nil {
				s.Add(s, v)
			}
		}
	}
	total := sheets.Row{ID: totalPay, Kind: sheets.Total, Cells: map[string]sheets.Cell{colName: {V: "All of them"}}}
	for id, s := range sums {
		n := scale
		if id == colHours {
			n = 0
		}
		if id != colCame || came {
			total.Cells[id] = sheets.Cell{V: decimal.Text(s, n), K: sheets.Worked}
		}
	}
	d.Rows = append(d.Rows, total)
	return d, nil
}

func number(s string) sheets.Cell {
	if s == "" {
		return sheets.Cell{}
	}
	return sheets.Cell{V: s}
}

// Problem is something typed that is refused, at the cell it was typed in.
type Problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// Change makes, changes or deletes one record: Set nil deletes it, New makes
// it, and a value nil clears its field.
type Change struct {
	ID     string         `json:"id"`
	New    bool           `json:"new,omitempty"`
	Set    map[string]any `json:"set,omitempty"`
	Delete bool           `json:"delete,omitempty"`
}

// Changes is what a Write means for a budget's records.
type Changes struct {
	Incomes   []Change `json:"incomes"`
	Lines     []Change `json:"lines"`
	Months    []Change `json:"months"`
	Paychecks []Change `json:"paychecks"`
}

// writer collects changes, one for each record however many of its cells
// were typed in.
type writer struct {
	order    []string
	of       map[string]*Change
	problems []Problem
}

func (w *writer) set(id string, isNew bool, field string, value any) {
	c := w.of[id]
	if c == nil {
		c = &Change{ID: id, New: isNew, Set: map[string]any{}}
		w.of[id] = c
		w.order = append(w.order, id)
	}
	c.Set[field] = value
}

func (w *writer) all() []Change {
	out := []Change{}
	for _, id := range w.order {
		out = append(out, *w.of[id])
	}
	return out
}

func newWriter() *writer { return &writer{of: map[string]*Change{}} }

func text(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// meanwhile refuses what was typed over something the sender did not see.
func meanwhile(now any) string {
	if text(now) == "" {
		return "Somebody emptied this meanwhile"
	}
	return "Somebody made this " + text(now) + " meanwhile"
}

// amountOf reads an amount typed for a line; what is wrong with it is said
// in words.
func amountOf(v any) (string, error) {
	s := text(v)
	if err := budget.CheckMonth(budget.Month{Month: "2027-01", Amount: s}); err != nil {
		return "", err
	}
	return kept(s), nil
}

// kept is a number as records keep it, with at most two digits after the
// point: a sheet's own sums, pasted, have more.
func kept(s string) string {
	r, err := decimal.Parse(s)
	if err != nil {
		return s // the check says what is wrong
	}
	return decimal.Text(decimal.Round(r, 2, decimal.HalfUp), 0)
}

// rows finds a table's rows by id.
func rows(d sheets.Data) map[string]sheets.Row {
	out := map[string]sheets.Row{}
	for _, r := range d.Rows {
		out[r.ID] = r
	}
	return out
}

// WritePlan is what a Write on the table Plan changes, or what is wrong with
// it: then nothing is to be changed.
func WritePlan(p budget.Plan, today string, w sheets.Write) (Changes, []Problem, error) {
	d, err := PlanTable(p, today)
	if err != nil {
		return Changes{}, nil, err
	}
	there := rows(d)
	columns := map[string]bool{}
	for _, c := range d.Columns {
		columns[c.ID] = true
	}
	lines, incomes := map[string]budget.Line{}, map[string]bool{}
	for _, l := range p.Lines {
		lines[l.ID] = l
	}
	for _, i := range p.Incomes {
		incomes[i.ID] = true
	}
	typed := map[string]bool{}
	for _, m := range p.Months {
		typed[m.Line+"_"+m.Month] = true
	}
	var bad []Problem
	say := func(path, message string) { bad = append(bad, Problem{path, message}) }
	inc, line, month := newWriter(), newWriter(), newWriter()
	setMonth := func(id, key string, v any) {
		m := id + "_" + key
		month.set(m, !typed[m], "line", id)
		month.set(m, !typed[m], "month", key)
		month.set(m, !typed[m], "amount", v)
	}
	gone := map[string]bool{}
	for i, id := range w.Remove {
		switch {
		case incomes[id]:
			say(sheets.RemovePath(i), "Take income away on the budget's Pay tab")
		case lines[id].ID == "":
			say(sheets.RemovePath(i), "This line is not there any more")
		case gone[id]:
			say(sheets.RemovePath(i), "This line is named twice")
		default:
			gone[id] = true
		}
	}
	for i, c := range w.Changes {
		at, r, l := sheets.ChangePath(i), there[c.Row], lines[c.Row]
		key, isMonth := strings.CutPrefix(c.Column, "m")
		switch {
		case !columns[c.Column]:
			say(at, "This month is not in the table any more")
			continue
		case r.ID == "" || gone[c.Row]:
			say(at, "This line is not there any more")
			continue
		case r.Kind == sheets.Total:
			say(at, "This is worked out from the rows above")
			continue
		case !incomes[c.Row] && l.ID == "":
			say(at, "This is where a new line is typed")
			continue
		case !sheets.Same(r.Cells[c.Column].V, c.Seen):
			say(at, meanwhile(r.Cells[c.Column].V))
			continue
		}
		if c.Column == colName {
			if text(c.Value) == "" {
				say(at, "It needs a name")
			} else if incomes[c.Row] {
				inc.set(c.Row, false, "name", text(c.Value))
			} else {
				line.set(c.Row, false, "name", text(c.Value))
			}
			continue
		}
		if incomes[c.Row] {
			say(at, "This comes from its paychecks: type over one in Paydays, or change it on the budget's Pay tab")
			continue
		}
		if isMonth && r.Cells[c.Column].K == sheets.Fixed {
			say(at, beforeIt)
			continue
		}
		if c.Value == nil || text(c.Value) == "" {
			if isMonth {
				if typed[c.Row+"_"+key] {
					setMonth(c.Row, key, nil)
				}
			} else {
				say(at, "It needs an amount; for nothing, type 0")
			}
			continue
		}
		v, err := amountOf(c.Value)
		switch {
		case err != nil:
			say(at, upper(err.Error()))
		case isMonth:
			setMonth(c.Row, key, v)
		case l.Every != "month":
			say(at, "It is "+r.Cells[colEvery].Note+": change it on the budget's Goes out tab")
		default:
			line.set(c.Row, false, "amount", v)
		}
	}
	from, _, _ := Window(today)
	first, _ := budget.ParseDay(from)
	keys := map[string]bool{}
	for i, a := range w.Add {
		name := text(a.Cells[colName])
		switch {
		case a.Row != "" && a.Row != newRow:
			say(sheets.AddPath(i, ""), "This is not where a new line is typed")
			continue
		case there[a.Key].ID != "" || keys[a.Key] || a.Key == "":
			say(sheets.AddPath(i, ""), "This line is there already")
			continue
		case name == "":
			say(sheets.AddPath(i, colName), "It needs a name")
			continue
		}
		keys[a.Key] = true
		v, err := amountOf(a.Cells[colEvery])
		if text(a.Cells[colEvery]) == "" {
			say(sheets.AddPath(i, colEvery), "It needs an amount; for nothing, type 0")
			continue
		} else if err != nil {
			say(sheets.AddPath(i, colEvery), upper(err.Error()))
			continue
		}
		// As the Plan tab offers: a bill of every month from the next one
		for f, v := range map[string]any{"name": name, "kind": budget.Bill, "amount": v, "every": "month", "start": first.AddDate(0, 1, 0).Format(time.DateOnly)} {
			line.set(a.Key, true, f, v)
		}
		for _, id := range slices.Sorted(maps.Keys(a.Cells)) {
			v := a.Cells[id]
			key, isMonth := strings.CutPrefix(id, "m")
			if !isMonth || text(v) == "" {
				continue
			}
			if !columns[id] {
				say(sheets.AddPath(i, id), "This month is not in the table any more")
			} else if v, err := amountOf(v); err != nil {
				say(sheets.AddPath(i, id), upper(err.Error()))
			} else {
				setMonth(a.Key, key, v)
			}
		}
	}
	if len(w.Restore) > 0 {
		say("restore.0", "A line taken out is not brought back; type it again")
	}
	if len(bad) > 0 {
		return Changes{}, bad, nil
	}
	out := Changes{Incomes: inc.all(), Lines: line.all(), Months: month.all(), Paychecks: []Change{}}
	for i, m := range out.Months {
		if m.Set["amount"] == nil {
			out.Months[i] = Change{ID: m.ID, Delete: true}
		}
	}
	for _, id := range w.Remove {
		out.Lines = append(out.Lines, Change{ID: id, Delete: true})
	}
	for _, m := range p.Months { // with the months of it that were typed over
		if gone[m.Line] {
			out.Months = append(out.Months, Change{ID: m.Line + "_" + m.Month, Delete: true})
		}
	}
	return out, nil, nil
}

// WritePaydays is what a Write on the table Paydays changes.
func WritePaydays(p budget.Plan, today string, w sheets.Write) (Changes, []Problem, error) {
	d, err := PaydaysTable(p, today)
	if err != nil {
		return Changes{}, nil, err
	}
	there := rows(d)
	incomes := map[string]budget.Income{}
	for _, i := range p.Incomes {
		incomes[i.ID] = i
	}
	typed := map[string]budget.Paycheck{}
	for _, c := range p.Paychecks {
		typed[c.Income+"_"+c.Period] = c
	}
	var bad []Problem
	say := func(path, message string) { bad = append(bad, Problem{path, message}) }
	now, at := map[string]budget.Paycheck{}, map[string]string{}
	var order []string
	for i, c := range w.Changes {
		path, r := sheets.ChangePath(i), there[c.Row]
		switch {
		case r.ID == "":
			say(path, "This payday is not there any more")
			continue
		case r.Kind == sheets.Total:
			say(path, "This is worked out from the rows above")
			continue
		case !sheets.Same(r.Cells[c.Column].V, c.Seen):
			say(path, meanwhile(r.Cells[c.Column].V))
			continue
		case c.Column != colHours && c.Column != colAmount:
			say(path, "Only the hours and what arrives are typed here")
			continue
		case r.Cells[c.Column].K == sheets.Fixed && r.Cells[colCame].V != nil:
			say(path, "This paycheck came already")
			continue
		}
		cut := len(c.Row) - len(time.DateOnly) // <income>_<period>
		income, period := c.Row[:cut-1], c.Row[cut:]
		pc, seen := now[c.Row]
		if !seen {
			pc = typed[c.Row]
			pc.Income, pc.Period = income, period
			order = append(order, c.Row)
		}
		var v any
		if s := text(c.Value); s != "" {
			v = kept(s)
		}
		if c.Column == colHours {
			pc.Hours = v
			if v != nil {
				pc.Amount = nil // else the hours would say nothing
			}
		} else {
			pc.Amount = v
		}
		now[c.Row], at[c.Row] = pc, path
	}
	for i := range w.Add {
		say(sheets.AddPath(i, ""), "Paydays come from the income: add it on the budget's Pay tab")
	}
	for i := range w.Remove {
		say(sheets.RemovePath(i), "Paydays come from the income: change it on the budget's Pay tab")
	}
	if len(w.Restore) > 0 {
		say("restore.0", "Paydays come from the income")
	}
	out := Changes{Incomes: []Change{}, Lines: []Change{}, Months: []Change{}, Paychecks: []Change{}}
	for _, id := range order {
		pc := now[id]
		_, had := typed[id]
		if empty(pc.Hours) && empty(pc.Amount) {
			if had {
				out.Paychecks = append(out.Paychecks, Change{ID: id, Delete: true})
			}
			continue
		}
		if err := budget.CheckPaycheck(incomes[pc.Income], pc); err != nil {
			say(at[id], upper(err.Error()))
			continue
		}
		out.Paychecks = append(out.Paychecks, Change{ID: id, New: !had, Set: map[string]any{"income": pc.Income, "period": pc.Period, "hours": pc.Hours, "amount": pc.Amount}})
	}
	if len(bad) > 0 {
		return Changes{}, bad, nil
	}
	return out, nil, nil
}

func empty(v any) bool { return text(v) == "" }

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// ForModel is a table as its query answered it, given to a model only where
// the budget's owner opened it to AI.
func ForModel(answer any) (*sheets.Data, error) {
	raw, err := json.Marshal(answer)
	if err != nil {
		return nil, err
	}
	var d *struct {
		sheets.Data
		AI bool `json:"ai"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	switch {
	case d == nil:
		return nil, nil
	case !d.AI:
		return nil, errors.New("this budget is not open to AI; its owner can open it in its settings")
	}
	return &d.Data, nil
}
