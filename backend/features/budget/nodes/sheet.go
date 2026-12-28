package budgetnodes

import (
	"encoding/json"
	"fmt"
	"maps"

	"github.com/SgtFlame/foundation/backend/features/budget"
	budgetsheet "github.com/SgtFlame/foundation/backend/features/budget/sheet"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/sheets"
)

// The nodes that put a budget in a spreadsheet (forge 83c-1).
const (
	SheetID      = "budget.sheet"
	SheetWriteID = "budget.sheetWrite"
)

const sheetConfig = `{"type":"object","properties":{"table":{"type":"string","enum":["plan","paydays"],"title":"Table","description":"Which of a budget's tables: plan, its income and lines by month, or paydays"}},"required":["table"]}`

func contributeSheet(reg *extensions.Registry) {
	budgetPins := func(more ...cognition.Pin) []cognition.Pin {
		in := func(id, name string) cognition.Pin {
			return cognition.Pin{ID: id, Name: name, Type: "json", Optional: true, Description: "As Forecast budget takes them"}
		}
		return append([]cognition.Pin{
			{ID: "plan", Name: "Plan", Type: "json", Description: "{currency, opening, openingDay}, as Forecast budget takes it"},
			in("incomes", "Incomes"), in("daysOff", "Days off"), in("paychecks", "Paychecks"), in("lines", "Lines"), in("months", "Months"), in("actual", "Actual"),
			{ID: "today", Name: "Today", Type: "string", Description: "Today in the budget's own zone, YYYY-MM-DD; the tables are of its month and the eleven after"},
		}, more...)
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SheetID, Source: source, Order: 494}, Title: "Budget as a table", Category: "Data",
		Description: "Gives a personal budget as a table for a spreadsheet: its income and lines with a column for each of twelve months and what is left below them, or its paydays with their hours and amounts. Each cell says whether it was typed, worked out or typed over, and what it would go back to. Reads and writes nothing.",
		Example:     "Budget as a table of a plan's records, answered by the query a linked table is read with",
		Examples:    cognition.ConfigExample(SheetID, `{"table":"plan"}`),
		Tags:        []string{"budget", "spreadsheet", "table", "months"},
		Sample:      cognition.Values{"table": map[string]any{"columns": []any{}, "rows": []any{}}, "problem": ""},
		Config:      json.RawMessage(sheetConfig),
		Pins: cognition.Pins{In: budgetPins(), Out: []cognition.Pin{
			cognition.DataPin("table", "Table", "json", "{title, columns, rows, removes} as a spreadsheet's linked tables take it (sheets.Data)"),
			cognition.DataPin("problem", "Problem", "string", "What is wrong with the budget; empty when nothing is"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			paydays, p, today, err := sheetOf(x, in)
			if err != nil {
				return nil, "", err
			}
			make := budgetsheet.PlanTable
			if paydays {
				make = budgetsheet.PaydaysTable
			}
			d, err := make(p, today)
			if err != nil {
				return cognition.Values{"table": map[string]any{}, "problem": err.Error()}, "", nil
			}
			out, err := plain(d)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"table": out, "problem": ""}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SheetWriteID, Source: source, Order: 495}, Title: "Take what a budget's table got", Category: "Data",
		Description: "Turns what one gesture typed in a personal budget's table in a spreadsheet into the writes of its records, or says at which cell what is refused and why: something somebody else changed meanwhile, a total, a paycheck that came. Then nothing is written. Reads and writes nothing itself.",
		Example:     "Take what a budget's table got from the command's args, and Write records with its lines and months",
		Examples:    cognition.ConfigExample(SheetWriteID, `{"table":"plan"}`),
		Tags:        []string{"budget", "spreadsheet", "table", "typed"},
		Sample:      cognition.Values{"problems": []any{}, "incomes": []any{}, "lines": []any{}, "months": []any{}, "paychecks": []any{}},
		Config:      json.RawMessage(sheetConfig),
		Pins: cognition.Pins{
			In: budgetPins(
				cognition.Pin{ID: "write", Name: "Write", Type: "json", Description: "{changes: [{row, column, value, seen}], add: [{key, row, cells}], remove: [ids]}, as a spreadsheet sends it (sheets.Write)"},
				cognition.Pin{ID: "stamp", Name: "Stamp", Type: "json", Optional: true, Description: "The fields every new record gets, such as its budget and who may read it"},
				cognition.Pin{ID: "ranks", Name: "Ranks", Type: "json", Optional: true, Description: "The places of the new lines, one for each"},
			),
			Out: []cognition.Pin{
				cognition.DataPin("problems", "Problems", "json", "What is refused: [{path (the cell's, such as changes.0), message}]; empty when nothing is"),
				cognition.DataPin("incomes", "Incomes", "json", "Writes of incomes, for Write records"),
				cognition.DataPin("lines", "Lines", "json", "Writes of lines"),
				cognition.DataPin("months", "Months", "json", "Writes of months typed over"),
				cognition.DataPin("paychecks", "Paychecks", "json", "Writes of paychecks typed over"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			paydays, p, today, err := sheetOf(x, in)
			if err != nil {
				return nil, "", err
			}
			var w sheets.Write
			raw, err := json.Marshal(in["write"])
			if err != nil {
				return nil, "", err
			}
			if err := json.Unmarshal(raw, &w); err != nil {
				return nil, "", fmt.Errorf("write: %w", err)
			}
			take := budgetsheet.WritePlan
			if paydays {
				take = budgetsheet.WritePaydays
			}
			c, bad, err := take(p, today, w)
			if err != nil {
				bad = []budgetsheet.Problem{{Message: err.Error()}}
			}
			problems := make([]any, len(bad))
			for i, b := range bad {
				problems[i] = map[string]any{"path": b.Path, "message": b.Message}
			}
			stamp, _ := in["stamp"].(map[string]any)
			ranks, _ := in["ranks"].([]any)
			return cognition.Values{"problems": problems, "incomes": writes(c.Incomes, stamp, nil), "lines": writes(c.Lines, stamp, ranks),
				"months": writes(c.Months, stamp, nil), "paychecks": writes(c.Paychecks, stamp, nil)}, "", nil
		},
	})
}

func sheetOf(x *cognition.Exec, in cognition.Values) (paydays bool, p budget.Plan, today string, err error) {
	var c struct{ Table string }
	if err = x.Config(&c); err != nil {
		return
	}
	err = planOf(in, &p, pinned{"today", &today})
	return c.Table == "paydays", p, today, err
}

// writes are changes as Write records takes them.
func writes(list []budgetsheet.Change, stamp map[string]any, ranks []any) []any {
	out := make([]any, 0, len(list))
	for _, c := range list {
		switch {
		case c.Delete:
			out = append(out, map[string]any{"id": c.ID, "delete": true})
		case !c.New:
			out = append(out, map[string]any{"id": c.ID, "set": c.Set})
		default:
			values := maps.Clone(stamp)
			if values == nil {
				values = map[string]any{}
			}
			for k, v := range c.Set {
				if v != nil {
					values[k] = v
				}
			}
			if len(ranks) > 0 {
				values["rank"], ranks = ranks[0], ranks[1:]
			}
			out = append(out, map[string]any{"id": c.ID, "values": values})
		}
	}
	return out
}
