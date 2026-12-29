package gtmsignups

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2027, 6, 15, 12, 0, 0, 0, time.UTC)

func day(s string) string { return s + "T10:00:00Z" }

func sub(id, company, status string, more Rec) Rec {
	r := Rec{"_id": id, "company": company, "status": status, "item": "shop", "name": "Shop", "interval": "month", "currency": "usd",
		"mrr": "0.00", "monthly": "39.00", "paidTotal": "0.00", "trialStartedAt": day("2027-05-01"), "trialEndsAt": day("2027-05-31"), "lastEventAt": day("2027-05-31")}
	for k, v := range more {
		r[k] = v
	}
	return r
}

func rowOf(t *testing.T, in Input, id string) *Row {
	t.Helper()
	for _, r := range Rows(in, now) {
		if r.Subscription == id || r.ID == id {
			return r
		}
	}
	t.Fatalf("no row %s", id)
	return nil
}

// Every state a subscription can be in gives one state and one outcome.
func TestStates(t *testing.T) {
	paid := Rec{"firstPaidAt": day("2027-05-31"), "paidTotal": "39.00", "mrr": "39.00"}
	with := func(a, b Rec) Rec {
		out := Rec{}
		for k, v := range a {
			out[k] = v
		}
		for k, v := range b {
			out[k] = v
		}
		return out
	}
	for name, c := range map[string]struct {
		status            string
		more              Rec
		state, trial, why string
	}{
		"on trial":                   {"trialing", Rec{"trialEndsAt": day("2027-06-20")}, StateTrial, TrialRunning, ""},
		"canceled on day 5":          {"trialing", Rec{"trialEndsAt": day("2027-06-20"), "canceling": true}, StateTrialCanceled, TrialRunning, "Canceled"},
		"canceled and over":          {"canceled", Rec{"canceledAt": day("2027-05-05"), "endedAt": day("2027-05-31")}, StateLeftTrial, TrialCanceled, "Canceled"},
		"paid":                       {"active", paid, StatePaying, TrialPaid, ""},
		"active, nothing paid yet":   {"active", nil, StateFirstPayment, TrialUndecided, ""},
		"first payment refused":      {"pastDue", Rec{"trialEndsAt": day("2027-06-10")}, StatePaymentFailed, TrialUndecided, ""},
		"refused for more than 14 d": {"pastDue", nil, StatePaymentFailed, TrialCardFailed, "Card failed"},
		"refused and given up":       {"canceled", Rec{"endedAt": day("2027-06-14")}, StateLeftTrial, TrialCardFailed, "Card failed"},
		"late payment, refused now":  {"pastDue", paid, StatePaymentFailed, TrialPaid, ""},
		"left after paying":          {"canceled", with(paid, Rec{"endedAt": day("2027-06-14")}), StateLeftPaying, TrialPaid, ""},
		"no trial, never paid":       {"incompleteExpired", Rec{"trialStartedAt": "", "trialEndsAt": ""}, StateStoppedAtCard, "", ""},
		"no trial, paying":           {"active", with(paid, Rec{"trialStartedAt": "", "trialEndsAt": ""}), StatePaying, "", ""},
	} {
		r := rowOf(t, Input{Subscriptions: []Rec{sub("s1", "c1", c.status, c.more)}}, "s1")
		if r.State != c.state || r.Trial != c.trial || r.Why != c.why {
			t.Errorf("%s: %s, %s, %q; want %s, %s, %q", name, r.State, r.Trial, r.Why, c.state, c.trial, c.why)
		}
	}
}

func TestWork(t *testing.T) {
	in := Input{
		Companies: []Rec{{"_id": "c1", "name": "Rosa Bakes"}, {"_id": "c2", "name": "Ben's Bikes"}, {"_id": "c3", "name": "A friend"}},
		Contacts:  []Rec{{"_id": "p1", "company": "c1", "source": "Bluesky"}, {"_id": "p2", "company": "c2"}},
		Touches: []Rec{{"contact": "p1", "campaign": "k2", "at": day("2027-04-20")}, {"contact": "p1", "campaign": "k1", "at": day("2027-04-10")},
			{"contact": "p2", "at": day("2027-04-10")}},
		Campaigns: []Rec{{"_id": "k1", "name": "Spring makers"}, {"_id": "k2", "name": "Late"}},
		Signups: []Rec{
			{"_id": "u1", "company": "c1", "contact": "p1", "email": "rosa@example.com", "item": "shop", "itemName": "Shop", "source": "Bluesky", "subscription": "s1", "confirmedAt": day("2027-04-30"), "cardAt": day("2027-04-30")},
			{"_id": "u2", "email": "nora@example.com", "name": "Nora", "confirmedAt": day("2027-06-10"), "cardAt": day("2027-06-10")},
			{"_id": "u3", "email": "Nora@example.com", "name": "Nora", "confirmedAt": day("2027-06-11")},
			{"_id": "sub-s3", "leftOut": true, "leftOutWhy": "A gift"},
		},
		Subscriptions: []Rec{
			sub("s1", "c1", "active", Rec{"firstPaidAt": day("2027-05-01"), "paidTotal": "78.00", "mrr": "39.00"}),
			sub("s2", "c1", "active", Rec{"item": "ideas", "name": "Ideas", "firstPaidAt": day("2027-05-31"), "paidTotal": "12.00", "mrr": "12.00"}),
			sub("s3", "c3", "active", Rec{"firstPaidAt": day("2027-05-31"), "paidTotal": "39.00", "mrr": "39.00"}),
			sub("s4", "c2", "canceled", Rec{"canceledAt": day("2027-05-05"), "endedAt": day("2027-05-31")}),
		},
	}
	rep := Work(in, Filter{}, now)
	f := rep.Figures
	if len(rep.Rows) != 6 || f.LeftOut != 1 || f.Signups != 3 {
		t.Fatalf("%d rows, %d left out, %d people", len(rep.Rows), f.LeftOut, f.Signups)
	}
	if f.Paying != 1 || f.Subscriptions != 2 || f.MRR != "51.00" || f.Paid != "90.00" {
		t.Errorf("paying: %+v", f)
	}
	if f.TrialsStarted != 3 || f.TrialToPaid.Count != 2 || f.TrialToPaid.Of != 3 || f.TrialToPaid.Share != "" || f.TrialToPaid.Text != "2 of 3" || f.DroppedCancel != 1 {
		t.Errorf("trials: %+v", f)
	}
	if f.Kept1.Text != "1 of 1" || f.Kept3.Of != 0 {
		t.Errorf("kept: %+v %+v", f.Kept1, f.Kept3)
	}
	if r := rowOf(t, in, "s2"); r.CampaignName != "Spring makers" || r.Source != "Bluesky" || r.Customer != "Rosa Bakes" {
		t.Errorf("origin: %+v", r)
	}
	if r := rowOf(t, in, "u2"); r.State != StateStoppedAtCard {
		t.Errorf("u2 is %s", r.State)
	}
	if r := rowOf(t, in, "u3"); r.State != StateWaiting {
		t.Errorf("u3 is %s", r.State)
	}
	if got := Work(in, Filter{Bundle: "ideas"}, now); got.Figures.MRR != "12.00" || len(got.Rows) != 1 || len(got.Bundles) != 2 {
		t.Errorf("one bundle: %+v", got)
	}
	if got := Work(in, Filter{From: "2027-06-11", To: "2027-06-11"}, now); len(got.Rows) != 1 {
		t.Errorf("one day: %d rows", len(got.Rows))
	}
	june := rep.Months[0]
	if june.Month != "2027-06" || june.Signups != 1 || june.Lost.Text != "0 of 1" {
		t.Errorf("june: %+v", june)
	}
	raw, _ := json.Marshal(rep.Quiet(now))
	for _, no := range []string{"Rosa", "Ben's", "Nora", "nora@", "Spring makers", "c1", "s1", "A gift"} {
		if strings.Contains(string(raw), no) {
			t.Errorf("the totals name %q: %s", no, raw)
		}
	}
}

// A bundle and the plan of the person who signed up are two subscriptions of
// one sign-up: one row, both amounts (forge 88k-3).
func TestPlanBesideABundle(t *testing.T) {
	paid := Rec{"firstPaidAt": day("2027-05-31")}
	bundle, plan := sub("s1", "c1", "active", paid), sub("s2", "c1", "active", paid)
	bundle["mrr"], bundle["paidTotal"], plan["mrr"], plan["monthly"], plan["paidTotal"] = "12.00", "12.00", "5.00", "5.00", "5.00"
	in := Input{Subscriptions: []Rec{plan, bundle},
		Signups: []Rec{{"_id": "u1", "company": "c1", "email": "ana@example.com", "item": "shop", "subscription": "s1", "planSubscription": "s2", "confirmedAt": day("2027-05-01"), "cardAt": day("2027-05-01")}}}
	rep := Work(in, Filter{}, now)
	if f := rep.Figures; len(rep.Rows) != 1 || f.TrialsStarted != 1 || f.Paying != 1 || f.MRR != "17.00" || f.Paid != "17.00" {
		t.Errorf("%d rows, %+v", len(rep.Rows), f)
	}
	if r := rowOf(t, in, "u1"); r.Monthly != "44.00" || r.Subscription != "s1" {
		t.Errorf("%+v", r)
	}
}

// A share is said from ten on, and a group is named from five people on.
func TestQuietGroups(t *testing.T) {
	in := Input{}
	for i := 0; i < 12; i++ {
		s := sub(fmt.Sprint("s", i), fmt.Sprint("c", i), "active", Rec{"firstPaidAt": day("2027-05-31"), "mrr": "39.00", "paidTotal": "39.00"})
		if i > 8 {
			s["item"], s["name"] = "ideas", "Ideas"
			s["status"], s["endedAt"] = "canceled", day("2027-05-31")
			delete(s, "firstPaidAt")
			s["mrr"] = "0.00"
		}
		in.Subscriptions = append(in.Subscriptions, s)
	}
	rep := Work(in, Filter{}, now)
	if rep.Figures.TrialToPaid.Text != "75% (9 of 12)" || rep.Figures.MRR != "351.00" {
		t.Errorf("%+v", rep.Figures)
	}
	q := rep.Quiet(now)
	if len(q.ByBundle) != 2 || q.ByBundle[0].Name != "Shop" || q.ByBundle[1].Name != "Other" || q.ByBundle[1].Signups != 3 {
		t.Errorf("%+v", q.ByBundle)
	}
}

func TestAddMonths(t *testing.T) {
	jan := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	if got := addMonths(jan, 1); got.Format("2006-01-02") != "2027-02-28" {
		t.Error(got)
	}
}
