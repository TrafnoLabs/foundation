package wiring

import (
	"encoding/json"
	"errors"

	foundation "github.com/SgtFlame/foundation/backend/features"
	budgetnodes "github.com/SgtFlame/foundation/backend/features/budget/nodes"
	budgetsheet "github.com/SgtFlame/foundation/backend/features/budget/sheet"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/sheets"
)

// The personal budget (forge 83a-1): the nodes that play one forward and
// check what goes in it, and its two tables for spreadsheets (forge 83c-1).
// The library app itself is seeded by Forge's starter.
func init() {
	Register(Feature{
		Name: "budget",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			budgetnodes.Contribute(reg)
			forModel := func(query string) func(foundation.ServiceArgs, json.RawMessage) (*sheets.Data, error) {
				return func(args foundation.ServiceArgs, params json.RawMessage) (*sheets.Data, error) {
					if env == nil || env.Subscriptions == nil {
						return nil, errors.New("the budget cannot be read here")
					}
					got, _, failed := env.Subscriptions.Once(args, query, params)
					if failed != nil {
						return nil, errors.New("the budget cannot be read")
					}
					return budgetsheet.ForModel(got)
				}
			}
			sheets.Tables.Register(reg, sheets.Table{
				Descriptor: extensions.Descriptor{ID: budgetsheet.Plan, Source: "budget", Order: 100}, App: "budget",
				Title: "Budget: the plan by month", Description: "A budget's income and lines, a column for each of twelve months, and what is left",
				Query: "budget.sheetPlan", Command: "budget.sheet.plan", Choices: "budget.sheetPlans", ForModel: forModel("budget.sheetPlan"),
			})
			sheets.Tables.Register(reg, sheets.Table{
				Descriptor: extensions.Descriptor{ID: budgetsheet.Paydays, Source: "budget", Order: 101}, App: "budget",
				Title: "Budget: the paydays", Description: "Each paycheck of twelve months, with its hours and what arrives",
				Query: "budget.sheetPaydays", Command: "budget.sheet.paydays", Choices: "budget.sheetPaychecks", ForModel: forModel("budget.sheetPaydays"),
			})
			return nil
		},
	})
}
