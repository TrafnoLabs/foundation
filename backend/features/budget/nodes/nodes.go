// Package budgetnodes contributes the nodes of a personal budget (forge
// 83a-1): Forecast budget, which plays a plan forward, and Check budget
// item, which a command asks before it keeps one. Both are pure.
package budgetnodes

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/budget"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

const source = "budget"

// The nodes' ids.
const (
	ForecastID = "budget.forecast"
	CheckID    = "budget.check"
	CompareID  = "budget.compare"
	DueID      = "budget.due" // 099-125
)

// Contribute registers the nodes.
func Contribute(reg *extensions.Registry) {
	in := func(id, name, description string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: "json", Optional: true, Description: description}
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ForecastID, Source: source, Order: 490}, Title: "Forecast budget", Category: "Data",
		Description: "Plays a personal budget forward, one day after another: every paycheck worked out from a rate, the usual hours and the days off, or as somebody typed it over; every bill, spending and saving on its day; and from them the balance at the end of each day, what each month brings in, sends out and leaves, the lowest day and what brings it there, and what each day off costs. The same input gives the same answer, in exact decimals. What is wrong with the budget is given as a problem in words, with no forecast. Reads and writes nothing.",
		Example:     "Forecast budget of a plan's records from the first of this month for a year, for a chart of the balance",
		Tags:        []string{"budget", "money", "pay", "paycheck", "bills", "balance", "cash flow", "hours", "holiday"},
		Sample:      cognition.Values{"forecast": map[string]any{"from": "2027-01-01", "to": "2027-01-31", "days": []any{}, "months": []any{}, "paydays": []any{}, "moves": []any{}, "daysOff": []any{}, "closing": "0.00"}, "problem": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "plan", Name: "Plan", Type: "json", Description: "{currency, opening (what is in the account), openingDay (at the end of which day)}"},
				in("incomes", "Incomes", "Money coming in: [{id, name, kind (hourly, fixed or once), rate, hours (seven, Monday first), every (week, twoWeeks, twiceMonth or month), start, payLag, weekend (before or same), keptPercent, keptAmount, from, until}]"),
				in("daysOff", "Days off", "Days not worked: [{id, day, hours (the whole day without), paid, name}]"),
				in("paychecks", "Paychecks", "Paychecks typed over: [{income, period (its first day), hours or amount, note}]"),
				in("lines", "Lines", "Money going out or put aside: [{id, name, category, kind (bill, spending or saving), amount, every (once, week, twoWeeks, fourWeeks, month, twoMonths, quarter, halfYear or year), start, until}]"),
				in("months", "Months", "Lines in one month where they differ: [{line, month (2027-06), amount, note}]"),
				in("actual", "Actual", actualPin),
				{ID: "from", Name: "From", Type: "string", Description: "The first day, YYYY-MM-DD"},
				{ID: "to", Name: "To", Type: "string", Description: "The last day, at most three years later"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("forecast", "Forecast", "json", "{from, to, currency, days: [{day, balance, change}], months: [{month, partial, opening, in, out, saved, left, closing, low, lowDay, incomes, lines}], paydays: [{id, income, name, day, from, to, usualHours, hoursOff, hours, rate, gross, kept, amount, usual, changed, note, working}], moves: [{day, kind, id, name, amount}], low: {day, balance, because, below}, daysOff: [{id, day, name, hours, paid, cost}], offCost, in, out, saved, closing}; with Actual also asOf (the last day that is the bank's), balance (at its end), past: [{day, balance, change}] (up to 60 days before), and came and cameDay on a payday that came; empty with a problem"),
				cognition.DataPin("problem", "Problem", "string", "What is wrong with the budget; empty when nothing is"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var p budget.Plan
			var first, last string
			if err := planOf(in, &p, pinned{"from", &first}, pinned{"to", &last}); err != nil {
				return nil, "", err
			}
			f, err := budget.Make(p, first, last)
			if err != nil {
				return cognition.Values{"forecast": map[string]any{}, "problem": err.Error()}, "", nil
			}
			out, err := plain(f)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"forecast": out, "problem": ""}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CheckID, Source: source, Order: 491}, Title: "Check budget item", Category: "Data",
		Description: "Tells in words what is wrong with one thing of a personal budget before it is kept, such as a pay period that never begins or an amount below zero, since a budget holding it could not be played forward. Give the whole item as it would be, not only what changes. Reads and writes nothing.",
		Example:     "Check budget item of an income with the sender's changes laid over it, and refuse the command with the problem",
		Examples:    cognition.ConfigExample(CheckID, `{"kind":"income"}`),
		Tags:        []string{"budget", "check", "validate", "money"},
		Sample:      cognition.Values{"problem": ""},
		Config:      json.RawMessage(`{"type":"object","properties":{"kind":{"type":"string","enum":["plan","income","line","dayOff","paycheck","month"],"title":"Kind","description":"What the item is"}},"required":["kind"]}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "item", Name: "Item", Type: "json", Description: "The item, with the fields Forecast budget names, or a list of them, whose first problem is given; a plan also its zone"},
				in("of", "Of", "For a paycheck, the income it is of"),
			},
			Out: []cognition.Pin{cognition.DataPin("problem", "Problem", "string", "What is wrong with it; empty when nothing is")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Kind string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			err := check(c.Kind, in["item"], in["of"])
			if err != nil {
				return cognition.Values{"problem": err.Error()}, "", nil
			}
			return cognition.Values{"problem": ""}, "", nil
		},
	})
	contributeBank(reg)
	contributeCompare(reg)
	contributeSheet(reg)
	contributeDue(reg)
}

const actualPin = "What the budget's banks gave, in place of what the plan says is in the account: {asOf (the last day they were read), accounts: [{id, kind, balance, apart, skipped}], lines: [{id, account, day, amount, description, merchant, category, pending, said (the category a person gave it, or - for not counted), planned (what a person said it was planned as, or -)}], rules: [{says, category, since}], categories: [{id, name, colour}]}. Without an account whose balance is known the plan stands alone"

type pinned struct {
	pin  string
	into any
}

// planOf reads a plan's pins.
func planOf(in cognition.Values, p *budget.Plan, more ...pinned) error {
	for _, read := range append([]pinned{{"plan", p}, {"incomes", &p.Incomes}, {"daysOff", &p.DaysOff}, {"paychecks", &p.Paychecks}, {"lines", &p.Lines}, {"months", &p.Months}}, more...) {
		if err := decode(in[read.pin], read.into); err != nil {
			return fmt.Errorf("%s: %w", read.pin, err)
		}
	}
	given, _ := in["actual"].(map[string]any)
	if given == nil {
		return nil
	}
	p.Actual = &budget.Actual{AsOf: fmt.Sprint(given["asOf"])}
	for _, read := range []pinned{{"accounts", &p.Actual.Accounts}, {"lines", &p.Actual.Lines}, {"rules", &p.Actual.Rules}, {"categories", &p.Actual.Categories}} {
		if err := decode(given[read.pin], read.into); err != nil {
			return fmt.Errorf("actual %s: %w", read.pin, err)
		}
	}
	return nil
}

func check(kind string, item, of any) error {
	switch kind {
	case "plan":
		var p struct {
			budget.Plan
			Zone string `json:"zone"`
		}
		if err := decode(item, &p); err != nil {
			return err
		}
		return budget.CheckPlan(p.Plan, p.Zone)
	case "income":
		return checked(item, budget.CheckIncome)
	case "line":
		return checked(item, budget.CheckLine)
	case "dayOff":
		return checked(item, budget.CheckDayOff)
	case "month":
		return checked(item, budget.CheckMonth)
	case "paycheck":
		var inc budget.Income
		if err := decode(of, &inc); err != nil {
			return err
		}
		return checked(item, func(c budget.Paycheck) error { return budget.CheckPaycheck(inc, c) })
	}
	return fmt.Errorf("%q is nothing a budget holds", kind)
}

func checked[T any](item any, check func(T) error) error {
	if list, ok := item.([]any); ok {
		for _, one := range list {
			if err := checked(one, check); err != nil {
				return err
			}
		}
		return nil
	}
	var v T
	if err := decode(item, &v); err != nil {
		return errors.New("a part of it is not what it should be")
	}
	return check(v)
}

// decode reads a pin's value; a record's own id, _id, is its id.
func decode(v, into any) error {
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = named(e)
		}
		v = out
	default:
		v = named(v)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

func named(v any) any {
	m, ok := v.(map[string]any)
	if !ok || m["_id"] == nil || m["id"] != nil {
		return v
	}
	out := make(map[string]any, len(m)+1)
	for k, e := range m {
		out[k] = e
	}
	out["id"] = m["_id"]
	return out
}

func plain(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	return out, json.Unmarshal(raw, &out)
}
