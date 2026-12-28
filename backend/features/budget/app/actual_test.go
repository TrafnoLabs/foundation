package budgetapp_test

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

type compared struct {
	Month, Problem string
	Changes        bool
	Rules          []struct{ ID, Says, Category, Since string }
	Comparison     *struct {
		AsOf, Planned, Spent, Expected, Came string
		Categories                           []struct{ ID, Name, Planned, Spent, Left string }
		Items, Waiting                       []struct{ Ref, Kind, Name, Day, Amount, Came, State string }
		Lines                                []struct {
			ID, Day, Name, Amount, Category, By, Planned, PlannedName, How, Said, Like string
		}
		Offers []struct{ Line, Name, Day, Ref, Kind, As string }
	}
}

type joined struct {
	Problem  string
	Forecast struct {
		AsOf, Balance string
		Past          []struct{ Day, Balance string }
		Days          []struct{ Day, Balance string }
		Paydays       []struct{ ID, Day, Amount, Came, CameDay string }
	}
}

func (b *theBank) compare(as uint64, month string) compared {
	b.t.Helper()
	var out compared
	b.ask(as, "compare", o{"plan": b.plan, "month": month}, &out)
	if out.Problem != "" {
		b.t.Fatal(out.Problem)
	}
	return out
}

func (b *theBank) forecast(as uint64) joined {
	b.t.Helper()
	var out joined
	b.ask(as, "forecast", o{"plan": b.plan}, &out)
	if out.Problem != "" {
		b.t.Fatal(out.Problem)
	}
	return out
}

// The plan beside what a bank gave: it goes on from the bank's balance,
// lines that look planned are asked about, and what a person says of one
// line, or of all like it, is kept, taken back, and gone with the bank.
func TestPlanAgainstTheBank(t *testing.T) {
	b := bankOf(t)
	b.runTriggers()
	ago := func(n int) string { return time.Now().UTC().AddDate(0, 0, -n).Format(time.DateOnly) }
	food, fun := id(), id()
	b.as(owner, "category.set", food, o{"plan": b.plan, "name": "Food"})
	b.as(owner, "category.set", fun, o{"plan": b.plan, "name": "Fun"})
	b.as(owner, "income.set", id(), o{"plan": b.plan, "name": "Studio", "kind": "fixed", "rate": "1500", "every": "twoWeeks", "start": ago(46), "from": ago(46), "weekend": "same"})
	rent := b.as(owner, "line.set", id(), o{"plan": b.plan, "name": "Rent", "kind": "bill", "amount": "1150", "every": "month", "start": ago(31)})
	if f := b.forecast(owner); f.Forecast.AsOf != "" || b.compare(owner, "").Comparison != nil {
		t.Errorf("without a bank: %+v", f.Forecast.AsOf)
	}
	b.as(owner, "bank.connect", b.id, o{"plan": b.plan})
	b.settled("")

	// The forecast goes on from what the everyday account holds, a pending
	// line taken off; the savings are apart
	f := b.forecast(owner)
	want(t, "the balance", f.Forecast.Balance, "2280.42")
	if n := len(f.Forecast.Past); n == 0 || f.Forecast.Past[n-1].Balance != "2280.42" {
		t.Errorf("the past ends otherwise: %+v", f.Forecast.Past)
	}
	c := b.compare(owner, ago(5)[:7])
	pay, ok := b.payroll(ago(5))
	i := slices.IndexFunc(c.Comparison.Offers, func(x struct{ Line, Name, Day, Ref, Kind, As string }) bool { return x.Line == pay })
	if !ok || i < 0 || c.Comparison.Offers[i].As != "Studio" {
		t.Fatalf("the paycheck is not asked about: %+v", c.Comparison.Offers)
	}

	if j := slices.IndexFunc(b.compare(owner, ago(31)[:7]).Comparison.Items, func(x struct{ Ref, Kind, Name, Day, Amount, Came, State string }) bool {
		return x.Ref == "line:"+rent+"_"+ago(31) && x.State == "offered"
	}); j < 0 {
		t.Error("the rent is not asked about")
	}

	// Said, the paycheck has come; those after it are known by themselves
	ref := c.Comparison.Offers[i].Ref
	b.as(owner, "actual.say", b.plan, o{"lines": []o{{"id": pay, "planned": ref}}})
	came := func() (n int) {
		for _, p := range b.forecast(owner).Forecast.Paydays {
			if p.Came != "" {
				n++
			}
		}
		return
	}
	c = b.compare(owner, ago(5)[:7])
	at := slices.IndexFunc(c.Comparison.Lines, func(l struct {
		ID, Day, Name, Amount, Category, By, Planned, PlannedName, How, Said, Like string
	}) bool {
		return l.ID == pay
	})
	if l := c.Comparison.Lines[at]; l.Planned != ref || l.PlannedName != "Studio" || l.How != "you" {
		t.Errorf("%+v", l)
	}

	// A category for one line and all like it, older ones too
	shop, _ := b.find("GROCERY")
	if shop.ID == "" {
		ls := b.lines(owner)
		at := slices.IndexFunc(ls, func(l line) bool { return l.Category == "Food and drink" && l.Merchant != "" })
		shop = ls[at]
	}
	b.as(owner, "actual.say", b.plan, o{"lines": []o{{"id": shop.ID, "category": fun}}, "rule": o{"says": shop.Merchant, "category": fun, "before": true}})
	c = b.compare(owner, shop.Day[:7])
	if len(c.Rules) != 1 || c.Rules[0].Since != "" || c.Rules[0].Says != shop.Merchant {
		t.Fatalf("%+v", c.Rules)
	}
	b.as(owner, "actual.say", b.plan, o{"lines": []o{{"id": shop.ID, "category": ""}}, "rule": o{"says": shop.Merchant, "category": food}})
	if c = b.compare(owner, shop.Day[:7]); len(c.Rules) != 1 || c.Rules[0].Category != food || c.Rules[0].Since != shop.Day {
		t.Errorf("the rule said again: %+v", c.Rules)
	}
	for _, l := range c.Comparison.Lines {
		if l.ID == shop.ID && (l.By != "rule" || l.Category != food || l.Said != "") {
			t.Errorf("sorted by the rule: %+v", l)
		}
	}

	// All or none, and only what there is
	say := func(line o) o { return o{"lines": []o{{"id": shop.ID, "category": fun}, line}} }
	b.refused(owner, "actual.say", b.plan, say(o{"id": id(), "category": fun}), "no such bank line")
	b.refused(owner, "actual.say", b.plan, say(o{"id": pay, "category": id()}), "no such category")
	b.refused(owner, "actual.say", b.plan, say(o{"id": pay, "planned": "drop table"}), "no such planned")
	b.refused(owner, "actual.say", b.plan, o{"lines": []o{{"id": pay}}, "rule": o{"says": "12 34", "category": fun}}, "needs words")
	for _, l := range b.compare(owner, shop.Day[:7]).Comparison.Lines {
		if l.Said != "" {
			t.Errorf("kept from a refused one: %+v", l)
		}
	}

	// What a person said stays when the bank is read again
	n := came()
	b.control("post", o{"amount": "-3.00", "description": "KITE CAFE"})
	b.read()
	if came() != n || n == 0 {
		t.Errorf("%d paychecks came, then %d", n, came())
	}

	// Savings counted in, and apart again
	savings := b.banks(owner).Banks[0].Accounts[1]
	alone := b.forecast(owner).Forecast.Balance
	b.as(owner, "account.use", savings.ID, o{"apart": false})
	if f := b.forecast(owner); f.Forecast.Balance == alone {
		t.Error("the savings are not counted in")
	}
	b.as(owner, "account.use", savings.ID, o{"apart": true})
	want(t, "with the savings apart again", b.forecast(owner).Forecast.Balance, alone)

	// Someone else who may change the budget, without a second step
	b.as(owner, "plan.share", b.plan, o{"people": o{fmt.Sprint(ana): "edit"}})
	until(t, "ana reads the budget", func() bool { return len(b.banks(ana).Banks) == 1 })
	if c := b.compare(ana, ""); c.Comparison != nil || len(c.Rules) != 0 || b.forecast(ana).Forecast.AsOf != "" {
		t.Errorf("without a second step: %+v", c)
	}
	b.refused(ana, "actual.say", b.plan, o{"lines": []o{{"id": pay, "planned": "-"}}}, "")
	b.refused(ana, "rule.set", id(), o{"plan": b.plan, "says": "x", "category": food}, "")
	b.refused(ana, "account.use", savings.ID, o{"apart": false}, "")

	// Taken away: the plan stands alone again and the rules stay
	b.as(owner, "bank.remove", b.id, nil)
	until(t, "the bank is gone", func() bool { return len(b.banks(owner).Banks) == 0 })
	c = b.compare(owner, "")
	if c.Comparison != nil || len(c.Rules) != 1 {
		t.Errorf("without its bank: %+v", c)
	}
	b.as(owner, "rule.remove", c.Rules[0].ID, nil)
	if len(b.compare(owner, "").Rules) != 0 {
		t.Error("the rule is still there")
	}
}

// payroll is the line of the pay that came on a day.
func (b *theBank) payroll(on string) (string, bool) {
	for _, l := range b.lines(owner) {
		if l.Merchant == "Maple Street Studio" && l.Day[:10] == on {
			return l.ID, true
		}
	}
	return "", false
}
