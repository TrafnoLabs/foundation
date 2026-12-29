package budgetapp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	budgetapp "github.com/SgtFlame/foundation/backend/features/budget/app"
	budgetshare "github.com/SgtFlame/foundation/backend/features/budget/share"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest/home"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	collabimpl "github.com/SgtFlame/foundation/backend/features/kb/services/collabservice/impl"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// shareDeps are what the wiring gives, over the stack's own list of guests.
func (s *stack) shareDeps() budgetshare.Deps {
	return budgetshare.Deps{
		Plan: func(args features.ServiceArgs, id string) (*budgetshare.Plan, error) {
			r, _, err := data.Get(args, s.data, budgetshare.PlanEntity, id)
			if err != nil || r == nil {
				return nil, err
			}
			raw, _ := json.Marshal(r)
			var p budgetshare.Plan
			return &p, json.Unmarshal(raw, &p)
		},
		GuestEmail: func(_ context.Context, _, user uint64) string {
			if _, is := s.guests.Load(user); is {
				return "lee@example.com"
			}
			return ""
		},
		UserName: func(context.Context, uint64) string { return "Ana" },
		Hosts:    func(context.Context) []string { return []string{"chat.example.com"} },
		Send: func(_ context.Context, _ uint64, m budgetshare.Mail) error {
			select {
			case s.mails <- m:
				return nil
			default:
				return errors.New("no room")
			}
		},
		Leave: func(_ context.Context, _, user uint64) (bool, error) {
			held, err := s.pol.GrantsOf(user)
			if err != nil || len(held) > 0 {
				return false, err
			}
			_, was := s.guests.LoadAndDelete(user)
			return was, nil
		},
	}
}

// tell runs the node that mails a guest, as somebody.
func (s *stack) tell(who uint64, plan, user string) cognition.Values {
	s.t.Helper()
	g := cognition.Graph{ID: "tell", Kind: "server.action", Nodes: []cognition.Node{
		{ID: "event", Type: "event.call", Config: json.RawMessage(`{"outputs":[{"id":"plan","type":"string"},{"id":"user","type":"string"}]}`)},
		{ID: "mail", Type: budgetshare.MailID},
		{ID: "ret", Type: "flow.return", Config: json.RawMessage(`{"outputs":[{"id":"link","type":"string"},{"id":"error","type":"string"}]}`)},
	}, Edges: []cognition.Edge{}}
	for _, e := range []string{"event.then mail.then", "event.plan mail.plan", "event.user mail.user", "mail.then ret.then", "mail.failed ret.then", "mail.link ret.link", "mail.error ret.error"} {
		from, to, _ := strings.Cut(e, " ")
		fn, fp, _ := strings.Cut(from, ".")
		tn, tp, _ := strings.Cut(to, ".")
		g.Edges = append(g.Edges, cognition.Edge{From: cognition.PinRef{Node: fn, Pin: fp}, To: cognition.PinRef{Node: tn, Pin: tp}})
	}
	res, err := s.eng.Run(engine.RunArgs{ServiceArgs: person(who), Graph: &g, Event: "event.call", Inputs: cognition.Values{"plan": plan, "user": user}})
	if err != nil {
		s.t.Fatal(err)
	}
	return res.Outputs
}

// Somebody from outside has the budget shared with them, and nothing else
// of the tenant (forge 83d-1).
func TestGuestOfABudget(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	plan, income := s.job(ana)
	other := s.as(ana, "plan.set", id(), o{"name": "Hers alone", "zone": "UTC", "opening": "5", "openingDay": "2027-01-01"})
	rent := s.as(ana, "line.set", id(), o{"plan": plan, "name": "Rent", "kind": "bill", "amount": "1200", "every": "month", "start": "2027-01-01"})
	hidden := s.as(ana, "line.set", id(), o{"plan": other, "name": "Hidden", "kind": "bill", "amount": "1", "every": "month", "start": "2027-01-01"})
	s.as(ana, "sheet.make", plan, nil)
	s.as(ana, "sheet.make", other, nil)
	user := fmt.Sprint(lee)
	grants := func() int {
		held, err := s.pol.GrantsOf(lee)
		if err != nil {
			t.Fatal(err)
		}
		return len(held)
	}

	// Named but no guest here: nothing is given
	s.as(ana, "plan.share", plan, o{"people": o{user: "read"}})
	s.as(ana, "plan.share", plan, o{"people": o{user: "none"}})
	want(t, "nobody is told before it is shared", fmt.Sprint(s.tell(ana, plan, user)["error"]), "only its owner tells somebody of a budget, once it is shared with them")

	// Let in, to look
	s.guests.Store(uint64(lee), true)
	s.as(ana, "plan.share", plan, o{"people": o{user: "read"}})
	until(t, "lee is let in", func() bool { return len(s.read(ana, plan).Plan.Guests) == 1 })
	want(t, "the budget and no other", s.plans(lee), "Home")
	want(t, "the same figures", s.ahead(lee, plan).pay("2027-01-18").Amount, "3040.00")
	if s.read(lee, other) != nil {
		t.Error("a guest reads a budget not shared with them")
	}
	if d := s.table(lee, "sheetPlan", plan); d == nil || at(d, rent, "every").V != "1200.00" {
		t.Error("a guest does not read the budget's table")
	}
	out := s.tell(ana, plan, user)
	link := "https://chat.example.com/1/-/budget:" + plan
	want(t, "where it opens", fmt.Sprint(out["link"], out["error"]), link)
	if m := <-s.mails; m.To != "lee@example.com" || m.Subject != "Ana shared the budget Home with you" || !strings.Contains(m.Body, link) || !strings.Contains(m.Body, "You can look at it.") {
		t.Errorf("the mail: %+v", m)
	}
	want(t, "only the owner tells", fmt.Sprint(s.tell(bo, plan, user)["error"]), "only its owner tells somebody of a budget, once it is shared with them")
	s.refused(lee, "line.set", rent, o{"amount": "1"}, "not change it")

	// To change it as well
	s.as(ana, "plan.share", plan, o{"people": o{user: "edit"}})
	until(t, "lee may change what is in it", func() bool {
		return s.tryAs(person(lee), "budget.line.set", rent, o{"amount": "1100"}).Common.Code < 300
	})
	want(t, "ana sees it", s.ahead(ana, plan).month("2027-02").Out, "1100.00")
	s.as(lee, "plan.set", plan, o{"name": "Ours"})
	line := s.as(lee, "line.set", id(), o{"plan": plan, "name": "Food", "kind": "bill", "amount": "10", "every": "month", "start": "2027-01-01"})
	s.as(lee, "line.remove", line, nil)
	s.refused(lee, "plan.set", plan, o{"ai": true}, "only its owner")
	s.refused(lee, "line.set", hidden, o{"amount": "9"}, "no such")
	s.refused(lee, "line.set", id(), o{"plan": other, "name": "In", "kind": "bill", "amount": "1", "every": "month", "start": "2027-01-01"}, "no such budget")
	s.refused(lee, "plan.set", id(), o{"name": "My own", "zone": "UTC", "opening": "1", "openingDay": "2027-01-01"}, "")
	if got := s.plans(lee); got != "Ours" {
		t.Errorf("a guest's budgets are %q", got)
	}

	// Everything the app does and the tenant has: only what is in the budget
	d, err := budgetapp.Document()
	if err != nil {
		t.Fatal(err)
	}
	inside := map[string]bool{"budgetIncome": true, "budgetDayOff": true, "budgetPaycheck": true, "budgetLine": true, "budgetMonth": true, "budgetCategory": true, "budgetSheet": true}
	for _, c := range d.Manifest.Commands {
		res := s.tryAs(person(lee), "budget."+c.Type, other, o{"plan": other, "name": "x"})
		if res.Common.Code < 300 {
			t.Errorf("a guest did %s to another budget", c.Type)
		}
		entity, _, _ := strings.Cut(strings.TrimPrefix(c.Action, "entity:"), ".")
		if open := c.Type == "plan.set" || inside[entity]; res.Common.ErrorCode == "not_for_guests" == open {
			t.Errorf("%s is open to guests: %v, want %v (%s)", c.Type, !open, open, res.Common.Message)
		}
	}
	for _, c := range live.Commands.All(s.reg) {
		if res := s.tryAs(person(lee), c.ID, plan, o{"entity": "budgetPlan", "set": o{"name": "x"}}); res.Common.Code < 300 {
			t.Errorf("a guest sent %s", c.ID)
		}
	}
	for _, q := range live.Queries.All(s.reg) {
		if q.Guests {
			continue
		}
		if _, _, failed := s.subs.Once(person(lee), q.ID, json.RawMessage(`{"entity":"budgetPlan","id":"`+plan+`"}`)); failed == nil {
			t.Errorf("a guest read %s", q.ID)
		}
	}
	for _, e := range []string{"budgetBank", "budgetAccount", "budgetTransaction", "budgetRule", "budgetFile"} {
		p := person(lee).Principal
		if rules, only := authz.RowRules(context.Background(), p, "record.read", "tenant:1/app:budget/entity:"+e, e); !only || fmt.Sprint(rules) != "[false]" {
			t.Errorf("%s for a guest: %v %v", e, rules, only)
		}
	}
	for _, e := range d.Manifest.Entities {
		res, err := data.Find(person(lee), s.data, data.Query{Entity: e})
		if err != nil {
			t.Errorf("%s: %v", e, err)
			continue
		}
		for _, r := range res.Records {
			if string(r["plan"]) != `"`+plan+`"` && string(r["_id"]) != `"`+plan+`"` {
				t.Errorf("a guest reads a %s of another budget: %s", e, r["_id"])
			}
		}
	}

	// The spreadsheet's room, and no other
	kinds := extensions.NewRegistry()
	data.ContributeCollab(kinds, func() data.Deps { return s.data })
	kind := collabservice.DocumentKinds.All(kinds)[0]
	rooms := collabimpl.New(collabimpl.WithDocumentKinds(func(string) (collabservice.DocumentKind, bool) { return kind, true }))
	room := func(entity, id, field string) collabservice.OpenFileResponse {
		return rooms.OpenDoc(collabservice.OpenDocArgs{ServiceArgs: person(lee), Kind: data.DocumentKind, Ref: json.RawMessage(`{"entity":"` + entity + `","id":"` + id + `","field":"` + field + `"}`)})
	}
	if r := room("budgetSheet", plan, "book"); r.Common.Code >= 300 || r.ReadOnly {
		t.Errorf("the budget's spreadsheet: %+v", r)
	}
	doc, failed := kind.Open(person(lee), json.RawMessage(`{"entity":"budgetSheet","id":"`+plan+`","field":"book"}`))
	if failed != nil {
		t.Fatal(failed.Message)
	}
	if err := doc.Save(person(lee), `{"format":1,"sheets":[{"id":"x","name":"Lee","rows":["1"],"cols":["1"]}]}`); err != nil {
		t.Errorf("what a guest types there is not kept: %v", err)
	}
	if r := room("budgetSheet", other, "book"); r.Common.Code < 300 {
		t.Error("a guest opens another budget's spreadsheet")
	}
	if r := room("budgetPlan", plan, "name"); r.Common.ErrorCode != "not_for_guests" {
		t.Errorf("a text field's room: %+v", r.Common)
	}

	// Their home names it (forge 68d-2)
	var at atomic.Pointer[home.Result]
	tenants := func(context.Context, uint64) ([]identity.GuestTenant, error) {
		return []identity.GuestTenant{{ID: 1, Name: "Ana's"}}, nil
	}
	home.Contribute(s.reg, func() home.Deps {
		return home.Deps{Subscriptions: s.subs, Tenants: tenants, Refresh: 200 * time.Millisecond, Settle: 10 * time.Millisecond}
	})
	outside := person(lee)
	outside.Principal.TenantID = 0
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	outside.Ctx = ctx
	home.Follow(s.subs, outside, home.Query, nil, func(v any, ok bool) {
		raw, _ := json.Marshal(v)
		var r home.Result
		if json.Unmarshal(raw, &r) == nil && ok {
			at.Store(&r)
		}
	})
	shared := func() string {
		r := at.Load()
		if r == nil || len(r.Tenants) != 1 {
			return ""
		}
		return fmt.Sprint(r.Tenants[0].Shared)
	}
	until(t, "it is on lee's home", func() bool { return shared() == "[{budget "+plan+" Ours true}]" })

	// A second one, deleted and back, and taken off both
	s.as(ana, "plan.share", other, o{"people": o{user: "read"}})
	until(t, "the second too", func() bool { return s.plans(lee) == "Hers alone, Ours" })
	s.as(ana, "plan.delete", other, nil)
	want(t, "deleted for lee", s.plans(lee), "Ours")
	s.as(ana, "plan.restore", other, nil)
	want(t, "and back", s.plans(lee), "Hers alone, Ours")
	s.as(ana, "plan.share", plan, o{"people": o{user: "none"}})
	want(t, "at once no longer", s.plans(lee), "Hers alone")
	s.refused(lee, "line.set", rent, o{"amount": "7"}, "no such")
	until(t, "the spreadsheet is closed", func() bool { return room("budgetSheet", plan, "book").Common.Code >= 300 })
	until(t, "off lee's home", func() bool { return shared() == "[{budget "+other+" Hers alone false}]" })
	until(t, "one role went", func() bool { return grants() == 1 })
	until(t, "ana sees nobody there", func() bool { return len(s.read(ana, plan).Plan.Guests) == 0 })
	if _, is := s.guests.Load(uint64(lee)); !is {
		t.Error("lee was taken out of the tenant with a budget still shared")
	}
	s.as(ana, "plan.share", other, o{"people": o{user: "none"}})
	until(t, "lee is no guest any more", func() bool { _, is := s.guests.Load(uint64(lee)); return !is && grants() == 0 })
	s.as(ana, "income.set", income, o{"rate": "51"})
}
