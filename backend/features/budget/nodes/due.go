package budgetnodes

import (
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/budget"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// contributeDue registers Bills due (099-125), for My day.
func contributeDue(reg *extensions.Registry) {
	list := func(id, name, description string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: "json", Optional: true, Description: description}
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: DueID, Source: source, Order: 496}, Title: "Bills due", Category: "Data",
		Description: "The bills of several personal budgets that fall on the days from one to another, the earliest first, each at what it costs that month. Spending spread over the days and saving are not among them. A bill that is set up wrongly is left out; the budget itself says so. Reads and writes nothing.",
		Example:     "Bills due today and tomorrow over every budget the person may read, for a list of what to pay",
		Tags:        []string{"budget", "money", "bills", "due", "pay"},
		Sample:      cognition.Values{"bills": []any{}},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				list("plans", "Budgets", "The budgetPlan records: [{id, name, currency}]"),
				list("lines", "Lines", "Their budgetLine records, each with its plan, as Forecast budget takes them"),
				list("months", "Months", "Their budgetMonth records of those months: [{line, month, amount}]"),
				{ID: "from", Name: "From", Type: "string", Description: "The first day, YYYY-MM-DD"},
				{ID: "to", Name: "To", Type: "string", Description: "The last day"},
			},
			Out: []cognition.Pin{cognition.DataPin("bills", "Bills", "json", "[{plan, planName, line, name, day, amount, currency}]")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var (
				plans []budget.BillsOf
				lines []struct {
					budget.Line
					Plan string `json:"plan"`
				}
				months   []budget.Month
				from, to string
			)
			for _, read := range []pinned{{"plans", &plans}, {"lines", &lines}, {"months", &months}, {"from", &from}, {"to", &to}} {
				if err := decode(in[read.pin], read.into); err != nil {
					return nil, "", fmt.Errorf("%s: %w", read.pin, err)
				}
			}
			for i := range plans {
				plans[i].Months = months // each names its line, whose id is its alone
				for _, l := range lines {
					if l.Plan == plans[i].ID {
						plans[i].Lines = append(plans[i].Lines, l.Line)
					}
				}
			}
			bills, err := budget.Due(plans, from, to)
			if err != nil {
				return nil, "", err
			}
			out := make([]any, len(bills))
			for i, b := range bills {
				if out[i], err = plain(b); err != nil {
					return nil, "", err
				}
			}
			return cognition.Values{"bills": out}, "", nil
		},
	})
}
