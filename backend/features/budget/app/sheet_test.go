package budgetapp_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	budgetsheet "github.com/SgtFlame/foundation/backend/features/budget/sheet"
	"github.com/SgtFlame/foundation/backend/features/sheets"
)

// table reads one of a budget's tables as somebody; nil when they have none.
func (s *stack) table(who uint64, query, plan string) *sheets.Data {
	s.t.Helper()
	var d *sheets.Data
	s.ask(who, query, map[string]any{"plan": plan}, &d)
	if d != nil {
		if err := d.Check(); err != nil {
			s.t.Fatalf("%s: %v", query, err)
		}
	}
	return d
}

func at(d *sheets.Data, row, column string) sheets.Cell {
	for _, r := range d.Rows {
		if r.ID == row {
			return r.Cells[column]
		}
	}
	return sheets.Cell{V: "no such row"}
}

type typed = map[string]any

func cell(row, column string, value, seen any) typed {
	return typed{"row": row, "column": column, "value": value, "seen": seen}
}

// A budget typed in from its spreadsheet's tables (forge 83c-1)
func TestBudgetInASheet(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	now := time.Now().UTC()
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	day := func(d time.Time) string { return d.Format(time.DateOnly) }
	month := func(n int) string { return "m" + first.AddDate(0, n, 0).Format("2006-01") }
	plan := s.as(ana, "plan.set", id(), typed{"name": "Ours", "zone": "UTC", "opening": "1000", "openingDay": day(first.AddDate(0, 0, -1))})
	rent := s.as(ana, "line.set", id(), typed{"plan": plan, "name": "Rent", "kind": "bill", "amount": "1200", "every": "month", "start": day(first)})
	job := s.as(ana, "income.set", id(), typed{"plan": plan, "name": "Job", "kind": "hourly", "rate": "50", "every": "twoWeeks", "start": day(first), "payLag": 5})
	s.as(ana, "plan.share", plan, typed{"people": typed{"4": "edit"}})
	until(t, "bo sees the line", func() bool {
		d := s.table(bo, "sheetPlan", plan)
		return d != nil && at(d, rent, "every").V == "1200.00"
	})

	// Its month, by hand; bo typed over what he saw before that
	write := func(who uint64, w typed) { w["plan"] = plan; s.as(who, "sheet.plan", id(), w) }
	write(ana, typed{"changes": []any{cell(rent, month(2), 1250, "1200.00")}})
	d := s.table(bo, "sheetPlan", plan)
	if c := at(d, rent, month(2)); c.V != "1250.00" || c.K != sheets.Changed || c.Base != "1200.00" {
		t.Errorf("the month typed over: %+v", c)
	}
	s.refused(bo, "sheet.plan", id(), typed{"plan": plan, "changes": []any{cell(rent, month(3), 1, "1200.00"), cell(rent, month(2), 1300, "1200.00")}}, "Path:changes.1")
	s.refused(bo, "sheet.plan", id(), typed{"plan": plan, "changes": []any{cell(rent, month(2), 1300, "1200.00")}}, "Somebody made this 1250.00 meanwhile")
	if c := at(s.table(ana, "sheetPlan", plan), rent, month(3)); c.V != "1200.00" {
		t.Errorf("a refused gesture left %+v", c)
	}
	// Both at once: one is kept and the other told what it is, whichever it was
	for n := 4; n < 10; n++ {
		said := make(chan string, 2)
		for who, amount := range map[uint64]string{ana: "1100", bo: "1150"} {
			go func() {
				res := s.tryAs(person(who), "budget.sheet.plan", id(), typed{"plan": plan, "changes": []any{cell(rent, month(n), amount, "1200.00")}})
				if res.Common.Code < 300 {
					said <- "kept"
					return
				}
				said <- res.Common.Message
			}()
		}
		one, other := <-said, <-said
		now := at(s.table(ana, "sheetPlan", plan), rent, month(n)).V
		if want := fmt.Sprintf("Somebody made this %s meanwhile", now); (one != "kept" || other != want) && (other != "kept" || one != want) {
			t.Errorf("at once: %q and %q, it is %v", one, other, now)
		}
	}
	// Every month, and a month put back
	write(bo, typed{"changes": []any{cell(rent, "every", "1300", "1200"), cell(rent, month(2), nil, "1250"), cell(job, "name", "Work", "Job")}})
	d = s.table(ana, "sheetPlan", plan)
	if at(d, rent, "every").V != "1300.00" || at(d, rent, month(2)).V != "1300.00" || at(d, job, "name").V != "Work" {
		t.Errorf("rent %+v %+v, job %+v", at(d, rent, "every"), at(d, rent, month(2)), at(d, job, "name"))
	}
	// Three lines pasted, taken back and pasted again
	paste := []any{}
	for _, k := range []string{"n1", "n2", "n3"} {
		paste = append(paste, typed{"key": k, "row": "_new", "cells": typed{"name": k, "every": "10", month(1): "20"}})
	}
	for range 2 {
		write(ana, typed{"add": paste})
		d = s.table(ana, "sheetPlan", plan)
		ids := []string{}
		for _, r := range d.Rows {
			ids = append(ids, r.ID)
		}
		if i := slices.Index(ids, rent); !slices.Equal(ids[i:i+5], []string{rent, "n1", "n2", "n3", "_new"}) || at(d, "n2", month(1)).V != "20.00" || at(d, "n2", month(2)).V != "10.00" {
			t.Fatalf("pasted: %v %+v", ids, at(d, "n2", month(1)))
		}
		write(ana, typed{"remove": []any{"n1", "n2", "n3"}})
		if d = s.table(ana, "sheetPlan", plan); at(d, "n2", "name").V != "no such row" {
			t.Fatal("the lines are still there")
		}
	}

	// A paycheck's hours
	pays := s.table(ana, "sheetPaydays", plan)
	pay := pays.Rows[2]
	s.as(ana, "sheet.paydays", id(), typed{"plan": plan, "changes": []any{cell(pay.ID, "hours", "60", pay.Cells["hours"].V)}})
	if c := at(s.table(bo, "sheetPaydays", plan), pay.ID, "amount"); c.V != "3000.00" {
		t.Errorf("60 hours at 50 are %+v", c)
	}
	s.refused(ana, "sheet.paydays", id(), typed{"plan": plan, "changes": []any{cell(pay.ID, "gross", 1, "3000")}}, "Only the hours")
	s.as(ana, "sheet.paydays", id(), typed{"plan": plan, "changes": []any{cell(pay.ID, "hours", nil, "60")}})
	if c := at(s.table(bo, "sheetPaydays", plan), pay.ID, "hours"); c.K != sheets.Worked {
		t.Errorf("put back: %+v", c)
	}

	// Nobody else, and AI only when it is open
	s.refused(owner, "sheet.plan", id(), typed{"plan": plan, "changes": []any{cell(rent, "every", 1, 1300)}}, "there is no such budget")
	if d := s.table(owner, "sheetPlan", plan); d != nil {
		t.Error("the tenant's Owner reads the table")
	}
	model := func() (*sheets.Data, error) {
		v, _, failed := s.subs.Once(person(ana), "budget.sheetPlan", json.RawMessage(`{"plan":"`+plan+`"}`))
		if failed != nil {
			t.Fatal(failed.Message)
		}
		return budgetsheet.ForModel(v)
	}
	if d, err := model(); err == nil || d != nil {
		t.Error("a budget closed to AI is given to one")
	}
	s.as(ana, "plan.set", plan, typed{"ai": true})
	if d, err := model(); err != nil || at(d, rent, "every").V != "1300.00" {
		t.Errorf("opened to AI: %v", err)
	}
	var choices sheets.Choices
	s.ask(bo, "sheetPlans", typed{}, &choices)
	if len(choices.Tables) != 1 || choices.Tables[0].Name != "Plan" || !strings.Contains(string(choices.Tables[0].Params), plan) {
		t.Errorf("choices %+v", choices)
	}
	if s.ask(owner, "sheetPlans", typed{}, &choices); len(choices.Tables) != 0 {
		t.Errorf("the tenant's Owner is offered %+v", choices)
	}
}

// The budget's own spreadsheet follows the budget: whom it is shared with,
// and when it goes.
func TestTheBudgetsSheet(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	plan := s.as(ana, "plan.set", id(), typed{"name": "Ours", "zone": "UTC", "opening": "1000", "openingDay": "2027-01-10"})
	var got *struct {
		ID      string
		Changes bool
	}
	if s.ask(ana, "sheet", typed{"plan": plan}, &got); got == nil || got.ID != "" || !got.Changes {
		t.Fatalf("before there is one: %+v", got)
	}
	s.refused(bo, "sheet.make", plan, nil, "there is no such budget")
	s.refused(bo, "sheet.make", plan+"0", nil, "there is no such budget")
	s.as(ana, "sheet.make", plan, nil)
	s.refused(ana, "sheet.make", plan, nil, "already")
	if s.ask(ana, "sheet", typed{"plan": plan}, &got); got == nil || got.ID != plan {
		t.Fatalf("made: %+v", got)
	}
	read := func(who uint64) map[string]any {
		raw, _ := json.Marshal(typed{"entity": "budgetSheet", "id": plan})
		v, _, failed := s.subs.Once(person(who), "records.get", raw)
		if failed != nil {
			return nil
		}
		b, _ := json.Marshal(v)
		var r map[string]any
		_ = json.Unmarshal(b, &r)
		return r
	}
	book := read(ana)["book"]
	if raw, _ := json.Marshal(book); !strings.Contains(string(raw), `"table":"budget.plan"`) {
		t.Fatalf("the workbook: %s", raw)
	}
	if read(owner) != nil || read(bo) != nil {
		t.Error("somebody else reads the workbook")
	}
	own := func(name string) typed {
		return typed{"format": 1, "sheets": []any{typed{"id": "x", "name": name, "rows": []any{"1"}, "cols": []any{"1"}}}}
	}
	set := func(who uint64, values typed) uint16 {
		return s.tryAs(person(who), "record.update", plan, typed{"entity": "budgetSheet", "set": values}).Common.Code
	}
	if code := set(ana, typed{"book": own("Ana")}); code >= 300 {
		t.Errorf("the workbook is not saved: %d", code)
	}
	if code := set(ana, typed{"audience": []any{"3", "4"}}); code < 300 {
		t.Error("the workbook is shared apart from its budget")
	}
	if res := s.tryAs(person(bo), "record.create", "", typed{"entity": "budgetSheet", "values": typed{"plan": plan, "audience": []any{"4"}, "changers": []any{"4"}}}); res.Common.Code < 300 {
		t.Error("somebody makes a workbook by hand")
	}
	s.as(ana, "plan.share", plan, typed{"people": typed{"4": "read"}})
	until(t, "bo reads the workbook", func() bool { return read(bo) != nil })
	if code := set(bo, typed{"book": own("Bo")}); code < 300 {
		t.Error("a reader changes the workbook")
	}
	s.as(ana, "plan.share", plan, typed{"people": typed{"4": "none"}})
	until(t, "bo lost the workbook", func() bool { return read(bo) == nil })
	s.as(ana, "plan.delete", plan, nil)
	s.night(time.Now().AddDate(0, 0, 31))
	until(t, "the workbook is gone with its budget", func() bool { return read(ana) == nil })
}
