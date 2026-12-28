package budgetapp_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	budgetapp "github.com/SgtFlame/foundation/backend/features/budget/app"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Two members with no grant of their own; the tenant's Owner is owner.
const (
	ana = 3
	bo  = 4
	lee = 9 // no member: a guest, once let in
)

// ask reads one of the app's queries once as someone, into to.
func (s *stack) ask(as uint64, name string, params, to any) {
	s.t.Helper()
	raw, _ := json.Marshal(params)
	v, _, failed := s.subs.Once(person(as), "budget."+name, raw)
	if failed != nil {
		s.t.Fatalf("%s as %d: %s", name, as, failed.Message)
	}
	b, _ := json.Marshal(v)
	var wrapped map[string]json.RawMessage
	if json.Unmarshal(b, &wrapped) == nil && len(wrapped) == 1 && wrapped["result"] != nil {
		b = wrapped["result"]
	}
	if err := json.Unmarshal(b, to); err != nil {
		s.t.Fatalf("%s gave %s", name, b)
	}
}

// as sends one of the app's commands as someone, and fails when refused.
func (s *stack) as(who uint64, typ, target string, args any) string {
	s.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res := s.tryAs(person(who), "budget."+typ, target, args)
	if res.Common.Code >= 300 {
		s.t.Fatalf("%s %s as %d: %s %+v", typ, target, who, res.Common.Message, res.Problems)
	}
	return res.Target
}

// refused sends a command that must be refused, with a reason holding why.
func (s *stack) refused(who uint64, typ, target string, args any, why string) {
	s.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res := s.tryAs(person(who), "budget."+typ, target, args)
	said := res.Common.Message + fmt.Sprintf(" %+v", res.Problems)
	if res.Common.Code < 300 || !strings.Contains(said, why) {
		s.t.Errorf("%s %s as %d gave %d %s, want refused with %q", typ, target, who, res.Common.Code, said, why)
	}
}

func want(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

type o = map[string]any

type payday struct{ ID, Name, Day, From, Hours, Amount, Usual, Changed, Working string }
type month struct {
	Month, In, Out, Saved, Left, Closing string
	Lines                                []struct{ ID, Amount, Usual string }
}
type ahead struct {
	Name, Today, Problem string
	Changes              bool
	Forecast             struct {
		From, To, Closing, OffCost string
		Days                       []struct{ Day, Balance string }
		Months                     []month
		Paydays                    []payday
		DaysOff                    []struct{ Day, Name, Cost string }
	}
}
type whole struct {
	Plan struct {
		ID, Name, Opening string
		Mine, Changes, AI bool
		Readers, Editors  []string
		Guests            []string
	}
	Categories, Lines, Incomes, DaysOff []struct{ ID, Name, Day, Category, Until string }
	Paychecks, Months                   []struct{ ID, Hours, Amount, Note string }
}
type budgets struct {
	Plans, Deleted []struct {
		ID, Name          string
		Mine, Changes, AI bool
	}
}

func id() string { return fmt.Sprint(features.NewTSID()) }

// job is a budget of somebody's with an hourly income: 80 hours every two
// weeks at 50, a quarter of it (24 percent) kept back, from 4 January 2027.
func (s *stack) job(who uint64) (plan, income string) {
	s.t.Helper()
	plan = s.as(who, "plan.set", id(), o{"name": "Home", "zone": "America/Chicago", "opening": "1000", "openingDay": "2027-01-01"})
	income = s.as(who, "income.set", id(), o{"plan": plan, "name": "Job", "kind": "hourly", "rate": "50", "every": "twoWeeks", "start": "2027-01-04", "from": "2027-01-04", "payLag": 5, "keptPercent": "24"})
	return plan, income
}

func (s *stack) ahead(who uint64, plan string) ahead {
	s.t.Helper()
	var out ahead
	s.ask(who, "forecast", o{"plan": plan, "from": "2027-01-01", "to": "2027-12-31"}, &out)
	if out.Problem != "" {
		s.t.Fatalf("the budget has a problem: %s", out.Problem)
	}
	return out
}

func (a ahead) pay(period string) payday {
	i := slices.IndexFunc(a.Forecast.Paydays, func(p payday) bool { return p.From == period })
	if i < 0 {
		return payday{}
	}
	return a.Forecast.Paydays[i]
}

func (a ahead) month(m string) month {
	return a.Forecast.Months[slices.IndexFunc(a.Forecast.Months, func(x month) bool { return x.Month == m })]
}

func (s *stack) read(who uint64, plan string) *whole {
	s.t.Helper()
	var out *whole
	s.ask(who, "plan", o{"id": plan}, &out)
	return out
}

func (s *stack) plans(who uint64) string {
	s.t.Helper()
	var out budgets
	s.ask(who, "plans", o{}, &out)
	var n []string
	for _, p := range out.Plans {
		n = append(n, p.Name)
	}
	for _, p := range out.Deleted {
		n = append(n, "("+p.Name+")")
	}
	return strings.Join(n, ", ")
}

// The manifest names only parts the app holds, and every part is used.
func TestDocument(t *testing.T) {
	d, err := budgetapp.Document()
	if err != nil {
		t.Fatal(err)
	}
	var graphs []string
	need := []string{"budget-dropUpload", "fn-budget-bringFile"} // the pages' (Forge's budgetapp) call these
	for _, g := range d.Parts.Graphs {
		graphs = append(graphs, g.ID)
		if g.Graph.Owner != "app:"+budgetapp.AppID {
			t.Errorf("graph %s is owned by %q", g.ID, g.Graph.Owner)
		}
		for _, n := range g.Graph.Nodes {
			if n.Type == "jobs.enqueue" || n.Type == "flow.callGraph" {
				var c struct{ Graph string }
				_ = json.Unmarshal(n.Config, &c)
				need = append(need, c.Graph)
			}
		}
	}
	m := d.Manifest
	for _, c := range m.Commands {
		need = append(need, c.Graph)
	}
	for _, c := range m.Queries {
		need = append(need, c.Graph)
	}
	for _, c := range m.Tools {
		need = append(need, c.Graph)
	}
	for _, c := range m.Triggers {
		need = append(need, c.Graph)
	}
	slices.Sort(graphs)
	slices.Sort(need)
	need = slices.Compact(need)
	if !slices.Equal(graphs, need) {
		t.Errorf("the graphs are %v, the manifest names %v", graphs, need)
	}
	var types []string
	for _, e := range d.Parts.Entities {
		types = append(types, e.ID)
		if e.Entity.Access.Read == "" || len(e.Entity.Access.Commands) == 0 {
			t.Errorf("%s has no read rule, or any command writes it", e.ID)
		}
	}
	slices.Sort(types)
	owned := slices.Sorted(slices.Values(m.Entities))
	if !slices.Equal(types, owned) {
		t.Errorf("the types are %v, the manifest names %v", types, owned)
	}
}

// Pay follows the rate, the hours and the days off, but for what was typed.
func TestPay(t *testing.T) {
	s := newStack(t)
	plan, income := s.job(ana)
	a := s.ahead(ana, plan)
	want(t, "a usual paycheck", a.pay("2027-01-18").Amount, "3040.00")
	want(t, "today is a day", fmt.Sprint(len(a.Today)), "10")

	s.as(ana, "dayOff.set", plan, o{"days": []any{o{"day": "2027-01-18", "name": "A holiday"}, o{"day": "2027-02-02", "hours": "4"}}})
	a = s.ahead(ana, plan)
	want(t, "with a day off", a.pay("2027-01-18").Amount, "2736.00")
	want(t, "with a morning off", a.pay("2027-02-01").Amount, "2888.00")
	want(t, "what they cost", a.Forecast.OffCost, "456.00")
	want(t, "the days off", fmt.Sprint(len(a.Forecast.DaysOff)), "2")
	s.as(ana, "dayOff.set", plan, o{"days": []any{o{"day": "2027-01-18", "paid": true}}})
	want(t, "with a paid day off", s.ahead(ana, plan).pay("2027-01-18").Amount, "3040.00")
	want(t, "its name is gone, since the day was replaced", s.read(ana, plan).DaysOff[0].Name, "")
	s.as(ana, "dayOff.remove", plan, o{"days": []any{"2027-01-18", "2027-02-02"}})
	want(t, "no days off", fmt.Sprint(len(s.read(ana, plan).DaysOff)), "0")
	s.refused(ana, "dayOff.remove", plan, o{"days": []any{"2027-01-18"}}, "none of these days")
	s.refused(ana, "dayOff.set", plan, o{"days": []any{o{"day": "2027-01-18"}, o{"day": "2027-01-18"}}}, "named twice")
	s.refused(ana, "dayOff.set", plan, o{"days": []any{o{"day": "2027-02-30"}}}, "not a day")

	// One typed over stays when the rate changes, and follows once cleared
	check := o{"income": income, "period": "2027-01-18", "hours": "60"}
	s.as(ana, "paycheck.set", plan, check)
	want(t, "60 hours typed", s.ahead(ana, plan).pay("2027-01-18").Amount, "2280.00")
	s.as(ana, "paycheck.set", plan, o{"income": income, "period": "2027-01-18", "amount": "2000", "note": "Late", "seen": o{"hours": "60.00"}})
	s.as(ana, "income.set", income, o{"rate": "60"})
	a = s.ahead(ana, plan)
	want(t, "what was typed stays", a.pay("2027-01-18").Amount, "2000.00")
	want(t, "and says what it would be", a.pay("2027-01-18").Usual, "3648.00")
	want(t, "the rest follow the rate", a.pay("2027-02-01").Amount, "3648.00")
	s.refused(ana, "paycheck.set", plan, o{"income": income, "period": "2027-01-18", "hours": "1", "seen": o{}}, "somebody changed")
	s.refused(ana, "paycheck.set", plan, o{"income": income, "period": "2027-01-19", "hours": "1"}, "no pay period")
	s.refused(ana, "paycheck.set", plan, o{"income": "none", "period": "2027-01-18", "hours": "1"}, "no such income")
	s.as(ana, "paycheck.set", plan, o{"income": income, "period": "2027-01-18"})
	want(t, "cleared, it follows too", s.ahead(ana, plan).pay("2027-01-18").Amount, "3648.00")

	// A field is cleared by an empty text; what is wrong is never kept
	s.as(ana, "income.set", income, o{"until": "2027-06-30"})
	s.as(ana, "income.set", income, o{"until": ""})
	want(t, "it goes on", s.read(ana, plan).Incomes[0].Until, "")
	s.refused(ana, "income.set", income, o{"rate": "-1"}, "below zero")
	s.refused(ana, "income.set", income, o{"start": ""}, "pay periods begins")
	s.refused(ana, "income.set", id(), o{"plan": plan, "name": "Gift", "kind": "once", "rate": "5"}, "which day")
	s.as(ana, "paycheck.set", plan, check)
	s.as(ana, "income.remove", income, nil)
	b := s.read(ana, plan)
	want(t, "its paychecks went with it", fmt.Sprint(len(b.Incomes), len(b.Paychecks)), "0 0")
}

// Lines come in order, months are typed over, and categories hold them.
func TestLines(t *testing.T) {
	s := newStack(t)
	plan, _ := s.job(ana)
	b := s.read(ana, plan)
	want(t, "categories to begin with", fmt.Sprintf("%d %s %s", len(b.Categories), b.Categories[0].Name, b.Categories[9].Name), "10 Home Other")
	home := b.Categories[0].ID
	line := func(name, kind, amount, every string) string {
		return s.as(ana, "line.set", id(), o{"plan": plan, "name": name, "kind": kind, "amount": amount, "every": every, "start": "2027-01-01", "category": home})
	}
	rent, food, save := line("Rent", "bill", "1200", "month"), line("Food", "spending", "150", "week"), line("Trip", "saving", "100", "month")
	names := func() string {
		var out []string
		for _, l := range s.read(ana, plan).Lines {
			out = append(out, l.Name)
		}
		return strings.Join(out, ", ")
	}
	want(t, "in the order made", names(), "Rent, Food, Trip")
	s.as(ana, "line.move", save, o{"before": rent})
	want(t, "moved to the front", names(), "Trip, Rent, Food")
	s.as(ana, "line.move", save, o{"after": rent})
	want(t, "moved after", names(), "Rent, Trip, Food")
	s.as(ana, "line.move", rent, nil)
	want(t, "moved to the end", names(), "Trip, Food, Rent")
	want(t, "what is put aside is not spent", s.ahead(ana, plan).month("2027-02").Saved, "100.00")

	s.as(ana, "month.set", plan, o{"months": []any{o{"line": rent, "month": "2027-06", "amount": "1300", "note": "New lease"}, o{"line": food, "month": "2027-06", "amount": "0"}}})
	want(t, "June as typed", s.ahead(ana, plan).month("2027-06").Out, "1300.00")
	s.as(ana, "line.set", rent, o{"amount": "1250"})
	want(t, "June stays", s.ahead(ana, plan).month("2027-06").Out, "1300.00")
	s.as(ana, "month.set", plan, o{"months": []any{o{"line": rent, "month": "2027-06", "amount": "", "seen": "1300"}}})
	want(t, "June as usual again", s.ahead(ana, plan).month("2027-06").Out, "1250.00")
	s.refused(ana, "month.set", plan, o{"months": []any{o{"line": rent, "month": "2027-06", "amount": ""}}}, "as usual already")
	s.refused(ana, "month.set", plan, o{"months": []any{o{"line": "none", "month": "2027-06", "amount": "1"}}}, "no such line")
	s.refused(ana, "month.set", plan, o{"months": []any{o{"line": rent, "month": "June", "amount": "1"}}}, "not a month")
	s.refused(ana, "line.set", rent, o{"amount": "-5"}, "without a minus")

	s.as(ana, "category.set", home, o{"name": "The house"})
	s.refused(ana, "category.set", home, o{"name": " "}, "needs a name")
	s.as(ana, "category.remove", home, nil)
	b = s.read(ana, plan)
	want(t, "its lines stay, in none", fmt.Sprintf("%d %d %s", len(b.Categories), len(b.Lines), b.Lines[0].Category), "9 3 ")
	s.as(ana, "line.remove", food, nil)
	want(t, "its months went with it", fmt.Sprint(len(s.read(ana, plan).Months)), "0")
}

// Nobody reads a budget it is not shared with, whatever role they hold.
func TestWhoReads(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	plan, income := s.job(ana)
	rent := s.as(ana, "line.set", id(), o{"plan": plan, "name": "Rentword", "kind": "bill", "amount": "1200", "every": "month", "start": "2027-01-01"})
	for _, who := range []uint64{owner, bo} {
		want(t, "another's budgets", s.plans(who), "")
		if s.read(who, plan) != nil {
			t.Errorf("%d reads another's budget", who)
		}
		var none *ahead
		if s.ask(who, "forecast", o{"plan": plan}, &none); none != nil {
			t.Errorf("%d reads another's forecast", who)
		}
		for _, e := range []string{"budgetPlan", "budgetIncome", "budgetLine", "budgetCategory"} {
			res, err := data.Find(person(who), s.data, data.Query{Entity: e})
			if err != nil || len(res.Records) > 0 {
				t.Errorf("%d reads %d of %s: %v", who, len(res.Records), e, err)
			}
		}
		s.refused(who, "line.set", rent, o{"amount": "1"}, "no such")
		s.refused(who, "line.set", id(), o{"plan": plan, "name": "Mine", "kind": "bill", "amount": "1", "every": "month", "start": "2027-01-01"}, "no such budget")
		s.refused(who, "dayOff.set", plan, o{"days": []any{o{"day": "2027-01-18"}}}, "no such budget")
		s.refused(who, "plan.share", plan, o{"people": o{fmt.Sprint(who): "edit"}}, "of yours")
		s.refused(who, "plan.set", plan, o{"name": "Mine"}, "no such budget")
		s.refused(who, "reach.apply", plan, nil, "only the app")
	}

	// Read only, then to change, then not at all
	rows := func(who uint64) int {
		res, err := data.Find(person(who), s.data, data.Query{Entity: "budgetLine"})
		if err != nil {
			t.Fatal(err)
		}
		return len(res.Records)
	}
	s.as(ana, "plan.share", plan, o{"people": o{fmt.Sprint(bo): "read"}})
	until(t, "what is in it is shared too", func() bool { return rows(bo) == 1 })
	want(t, "shared to read", s.plans(bo), "Home")
	want(t, "the same figures", s.ahead(bo, plan).pay("2027-01-18").Amount, "3040.00")
	s.refused(bo, "line.set", rent, o{"amount": "1"}, "not change it")
	s.refused(bo, "plan.set", plan, o{"name": "Mine"}, "not change it")
	s.as(ana, "plan.share", plan, o{"people": o{fmt.Sprint(bo): "edit"}})
	until(t, "bo may change what is in it", func() bool {
		return s.tryAs(person(bo), "budget.line.set", rent, o{"amount": "1100"}).Common.Code < 300
	})
	want(t, "ana sees it", s.ahead(ana, plan).month("2027-02").Out, "1100.00")

	// Two people at once: other months are both kept, the same one is not
	june := func(m, amount, seen string) o {
		return o{"months": []any{o{"line": rent, "month": m, "amount": amount, "seen": seen}}}
	}
	s.as(ana, "month.set", plan, june("2027-06", "900", ""))
	s.as(bo, "month.set", plan, june("2027-07", "800", ""))
	s.refused(bo, "month.set", plan, june("2027-06", "700", ""), "it is 900.00 now")
	s.refused(bo, "plan.set", plan, o{"ai": true}, "only its owner")
	s.refused(bo, "plan.delete", plan, nil, "of yours")
	s.as(ana, "plan.share", plan, o{"people": o{fmt.Sprint(bo): "none"}})
	want(t, "at once no longer", s.plans(bo), "")
	until(t, "nor what is in it", func() bool { return rows(bo) == 0 })

	// Deleted, brought back, and gone after 30 days with all that was in it
	s.as(ana, "plan.share", plan, o{"people": o{fmt.Sprint(bo): "read"}})
	s.as(ana, "plan.delete", plan, nil)
	want(t, "deleted", s.plans(ana), "(Home)")
	want(t, "deleted for bo", s.plans(bo), "")
	s.refused(ana, "income.set", income, o{"rate": "1"}, "no such budget")
	s.as(ana, "plan.restore", plan, nil)
	want(t, "back, shared as it was", s.plans(bo), "Home")
	s.as(ana, "plan.delete", plan, nil)
	s.night(time.Now().Add(29 * 24 * time.Hour))
	want(t, "kept 29 days", s.plans(ana), "(Home)")
	s.night(time.Now().Add(31 * 24 * time.Hour))
	want(t, "gone", s.plans(ana), "")
	until(t, "what was in it is gone", func() bool {
		n := 0
		for _, e := range []string{"budgetIncome", "budgetLine", "budgetMonth", "budgetCategory"} {
			res, err := data.Find(s.args(), s.data, data.Query{Entity: e})
			if err != nil {
				t.Fatal(err)
			}
			n += len(res.Records)
		}
		return n == 0
	})
	if kept := s.kept(); strings.Contains(kept, "Rentword") {
		t.Error("a trace keeps what a budget says")
	}
}

// AI reads a budget only when its owner opened it.
func TestAI(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	plan, _ := s.job(ana)
	open := func() int {
		n := 0
		for _, e := range []string{"budgetPlan", "budgetIncome", "budgetCategory"} {
			f, ok := data.OpenToAI(person(ana), s.data, e, nil)
			if !ok {
				t.Fatalf("%s is closed whole", e)
			}
			res, err := data.Find(person(ana), s.data, data.Query{Entity: e, Filter: f})
			if err != nil {
				t.Fatal(err)
			}
			n += len(res.Records)
		}
		return n
	}
	out := s.callAs(person(ana), "fn-budget-forecast", cognition.Values{})
	if msg, _ := out["error"].(string); !strings.Contains(msg, "No budget is open to AI") || strings.Contains(fmt.Sprint(out), "Home") {
		t.Errorf("a closed budget gave %v", out)
	}
	want(t, "what a model may read", fmt.Sprint(open()), "0")
	s.as(ana, "plan.set", plan, o{"ai": true})
	until(t, "all of it is open", func() bool { return open() == 12 })
	out = s.callAs(person(ana), "fn-budget-forecast", cognition.Values{"from": "2027-01-01", "to": "2027-03-31"})
	raw, _ := json.Marshal(out)
	if !strings.Contains(string(raw), `"amount":"3040.00"`) || !strings.Contains(string(raw), "80 h") {
		t.Errorf("looking ahead gave %s", raw)
	}
	out = s.callAs(person(ana), "fn-budget-addDayOff", cognition.Values{"day": "2027-01-18", "until": "2027-01-19", "name": "Away", "plan": "home"})
	raw, _ = json.Marshal(out)
	if !strings.Contains(string(raw), `"cost":"608.00"`) {
		t.Errorf("two days off gave %s", raw)
	}
	out = s.callAs(person(ana), "fn-budget-addDayOff", cognition.Values{"day": "Friday"})
	if msg, _ := out["error"].(string); !strings.Contains(msg, "not a day") {
		t.Errorf("a day that is none gave %v", out)
	}
	if out = s.callAs(person(bo), "fn-budget-forecast", cognition.Values{}); !strings.Contains(fmt.Sprint(out["error"]), "No budget is open") {
		t.Errorf("another's budget gave %v", out)
	}
	s.as(ana, "plan.set", plan, o{"ai": false})
	until(t, "all of it is closed again", func() bool { return open() == 0 })
}
