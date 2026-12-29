package wiring

import (
	"context"
	"encoding/json"
	"errors"

	foundation "github.com/SgtFlame/foundation/backend/features"
	budgetnodes "github.com/SgtFlame/foundation/backend/features/budget/nodes"
	budgetshare "github.com/SgtFlame/foundation/backend/features/budget/share"
	budgetsheet "github.com/SgtFlame/foundation/backend/features/budget/sheet"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/live/presence"
	recordsdata "github.com/SgtFlame/foundation/backend/features/records/data"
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
			budgetshare.Contribute(reg, func() budgetshare.Deps { return budgetShareDeps(env) })
			// A guest a budget is shared with sees who else is in it (forge 83d-1)
			presence.ForGuests(budgetshare.PlanEntity, func(args foundation.ServiceArgs, id string) bool {
				p, err := sharedPlan(env, args, id)
				return err == nil && p != nil
			})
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

// sharedPlan is a budget as args' principal reads it, nil when they do not.
func sharedPlan(env *Env, args foundation.ServiceArgs, id string) (*budgetshare.Plan, error) {
	d := env.RecordDeps()
	if d.Projections == nil {
		return nil, errors.New("no records here")
	}
	r, _, err := recordsdata.Get(args, d, budgetshare.PlanEntity, id)
	if err != nil || r == nil {
		return nil, err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	var p budgetshare.Plan
	return &p, json.Unmarshal(raw, &p)
}

// budgetShareDeps are what lets somebody from outside into a budget (forge
// 83d-1) and tells them of it, through the deployment's sender.
func budgetShareDeps(env *Env) budgetshare.Deps {
	if env == nil || env.Identity == nil {
		return budgetshare.Deps{}
	}
	id := env.Identity
	return budgetshare.Deps{
		Plan: func(args foundation.ServiceArgs, plan string) (*budgetshare.Plan, error) {
			return sharedPlan(env, args, plan)
		},
		GuestEmail: func(ctx context.Context, tenant, user uint64) string {
			return identity.GuestEmail(ctx, id.DB, tenant, user)
		},
		UserName: func(ctx context.Context, user uint64) string { return identity.UserName(ctx, id.DB, user) },
		Hosts:    func(ctx context.Context) []string { return guestSettings(ctx, env).Hosts },
		Send: func(ctx context.Context, tenant uint64, m budgetshare.Mail) error {
			return sendForTenant(ctx, env, tenant, guest.Message{To: m.To, Subject: m.Subject, Body: m.Body})
		},
		Leave: func(ctx context.Context, tenant, user uint64) (bool, error) {
			return leaveShared(ctx, env, tenant, user)
		},
	}
}
