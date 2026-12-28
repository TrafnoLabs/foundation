package budgetnodes

import (
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/budget"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

func contributeCompare(reg *extensions.Registry) {
	in := func(id, name, description string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: "json", Optional: true, Description: description}
	}
	same := " as Forecast budget takes them"
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CompareID, Source: source, Order: 494}, Title: "Compare budget", Category: "Data",
		Description: "Lays one month of a personal budget beside what its banks gave: what was planned, spent and is left in each category; each paycheck and bill with what came of it; every line of the month with its category and how it came to it (a person's word, the planned bill's, a rule's or the bank's own); and the lines that look like something planned, for a person to say. Money moved between one's own accounts counts as neither. The same input gives the same answer. Reads and writes nothing.",
		Example:     "Compare budget of January, for a table of the categories and a question about a deposit that looks like a paycheck",
		Tags:        []string{"budget", "money", "bank", "actual", "spent", "categories", "match", "compare"},
		Sample:      cognition.Values{"comparison": map[string]any{"month": "2027-01", "asOf": "2027-01-12", "categories": []any{}, "items": []any{}, "waiting": []any{}, "lines": []any{}, "offers": []any{}, "planned": "0.00", "spent": "0.00", "expected": "0.00", "came": "0.00"}, "problem": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "plan", Name: "Plan", Type: "json", Description: "{currency}"},
				in("incomes", "Incomes", "Money coming in,"+same), in("daysOff", "Days off", "Days not worked,"+same),
				in("paychecks", "Paychecks", "Paychecks typed over,"+same), in("lines", "Lines", "Money going out or put aside,"+same),
				in("months", "Months", "Lines in one month where they differ,"+same), in("actual", "Actual", actualPin),
				{ID: "month", Name: "Month", Type: "string", Description: "The month, YYYY-MM"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("comparison", "Comparison", "json", "{month, asOf, planned, spent, expected, came, categories: [{id, name, colour, planned, spent, left, over}], items: [{ref, kind, name, day, amount, came, on, state (came, offered, late, missed or ahead)}], waiting: [{the same, with no line yet and near enough for one of the month to be it}], lines: [{id, day, name, amount, pending, category, by, planned, plannedName, plannedDay, how, moved, apart, said, like (what a rule for such lines would say)}], offers: [{line, name, day, amount, ref, kind, as, due, expected}]}; null without a bank"),
				cognition.DataPin("problem", "Problem", "string", "What is wrong with the budget; empty when nothing is"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var p budget.Plan
			if err := planOf(in, &p); err != nil {
				return nil, "", err
			}
			c, err := budget.Compare(p, fmt.Sprint(in["month"]))
			if err != nil {
				return cognition.Values{"comparison": nil, "problem": err.Error()}, "", nil
			}
			if c == nil {
				return cognition.Values{"comparison": nil, "problem": ""}, "", nil
			}
			out, err := plain(c)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"comparison": out, "problem": ""}, "", nil
		},
	})
}
