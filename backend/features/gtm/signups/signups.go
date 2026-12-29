// Package gtmsignups works out who signed up for the business's
// subscriptions, where each one stands and what became of them (forge
// 88k-7): a row for each sign-up and subscription, and the figures over
// them. It reads and keeps nothing: the Go to market app's graphs give it
// their records, and the same records always give the same answer.
package gtmsignups

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/decimal"
)

// The states a sign-up is in. Each row has exactly one.
const (
	StateWaiting       = "waiting"       // on the trial waiting list, or not yet asked for a card
	StateStoppedAtCard = "stoppedAtCard" // was asked for a card and gave none that worked
	StateTrial         = "trial"
	StateTrialCanceled = "trialCanceled" // still in the trial, and it will not go on
	StateFirstPayment  = "firstPayment"  // subscribed, the first payment not made yet and not refused
	StatePaying        = "paying"
	StatePaymentFailed = "paymentFailed"
	StateLeftTrial     = "leftTrial"  // ended without a payment
	StateLeftPaying    = "leftPaying" // ended after paying
)

// Outcomes of a trial.
const (
	TrialRunning    = "running"
	TrialPaid       = "paid"
	TrialCanceled   = "canceled"
	TrialCardFailed = "cardFailed"
	TrialUndecided  = "undecided" // over, and its first payment still being tried
)

const (
	// grace is how long a refused first payment is still being tried
	// (forge 88j-3 keeps the application open as long).
	grace = 14 * 24 * time.Hour
	// cardWait is how long somebody at the card form is still at it.
	cardWait = 24 * time.Hour
	// FewestShares is the fewest a share of is said as a percentage: under
	// it, one person more or less moves it by a tenth or more.
	FewestShares = 10
	// FewestPeople is the fewest people a group of the totals names.
	FewestPeople = 5
	// markPrefix starts the id of a sign-up record that only says a
	// subscription is left out of the figures.
	markPrefix = "sub-"
)

// Filter is which rows are asked for: signed up from From to To (days,
// inclusive, either empty), of one bundle, from one source.
type Filter struct {
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Bundle string `json:"bundle,omitempty"`
	Source string `json:"source,omitempty"`
}

// Input is what the rows are made of, as records.
type Input struct {
	Signups       []Rec `json:"signups"`
	Subscriptions []Rec `json:"subscriptions"` // gtmMrr
	Companies     []Rec `json:"companies"`
	Contacts      []Rec `json:"contacts"`
	Profiles      []Rec `json:"profiles"`
	Touches       []Rec `json:"touches"` // oldest first
	Campaigns     []Rec `json:"campaigns"`
}

// Rec is a record by field.
type Rec map[string]any

func (r Rec) str(k string) string {
	switch v := r[k].(type) {
	case nil:
		return ""
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}
func (r Rec) id() string        { return r.str("_id") }
func (r Rec) yes(k string) bool { b, _ := r[k].(bool); return b }
func (r Rec) at(k string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, r.str(k))
	return t.UTC()
}

// Row is one sign-up, or a subscription nobody signed up for on the page.
type Row struct {
	ID             string `json:"id"`
	Customer       string `json:"customer"`
	Company        string `json:"company"`
	Contact        string `json:"contact"`
	Email          string `json:"email"`
	Bundle         string `json:"bundle"`     // the billing item's id
	BundleName     string `json:"bundleName"` // its name
	Plan           string `json:"plan"`       // month, year, week or day
	Source         string `json:"source"`
	Campaign       string `json:"campaign"`
	CampaignName   string `json:"campaignName"`
	SignedUpAt     string `json:"signedUpAt"`
	TrialStartedAt string `json:"trialStartedAt"`
	TrialEndsAt    string `json:"trialEndsAt"`
	State          string `json:"state"`
	Trial          string `json:"trial"` // its trial's outcome, empty without one
	FirstPaidAt    string `json:"firstPaidAt"`
	Monthly        string `json:"monthly"` // its price a month
	MRR            string `json:"mrr"`
	Currency       string `json:"currency"`
	Paid           string `json:"paid"`
	EndedAt        string `json:"endedAt"`
	Why            string `json:"why"`
	LeftOut        bool   `json:"leftOut"`
	LeftOutWhy     string `json:"leftOutWhy"`
	Subscription   string `json:"subscription"`

	signedUp, firstPaid, ended time.Time
	started                    bool
}

// person is who a row counts as: one customer with two bundles is one.
func (r *Row) person() string {
	for _, k := range []string{r.Company, r.Contact, strings.ToLower(r.Email)} {
		if k != "" {
			return k
		}
	}
	return r.ID
}

func (r *Row) paying() bool { return !r.firstPaid.IsZero() && r.ended.IsZero() }

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func first(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func firstTime(ts ...time.Time) time.Time {
	for _, t := range ts {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

// Rows are every sign-up and subscription, the newest first.
func Rows(in Input, now time.Time) []*Row {
	companies, campaigns := byID(in.Companies), byID(in.Campaigns)
	profiles := byID(in.Profiles)
	contacts := byID(in.Contacts)
	ofCompany := map[string][]Rec{}
	for _, c := range in.Contacts {
		if co := c.str("company"); co != "" {
			ofCompany[co] = append(ofCompany[co], c)
		}
	}
	// The first campaign to reach a contact, as cost per customer credits it
	campaignOf, touchedAt := map[string]string{}, map[string]string{}
	for _, t := range in.Touches {
		c, camp := t.str("contact"), t.str("campaign")
		if c == "" || camp == "" {
			continue
		}
		if _, ok := campaignOf[c]; !ok || t.str("at") < touchedAt[c] {
			campaignOf[c], touchedAt[c] = camp, t.str("at")
		}
	}
	subs := byID(in.Subscriptions)
	marks, taken := map[string]Rec{}, map[string]bool{}
	var rows []*Row
	origin := func(r *Row) {
		people := ofCompany[r.Company]
		if c := contacts[r.Contact]; c != nil {
			people = append([]Rec{c}, people...)
		}
		best := ""
		for _, c := range people {
			id := c.id()
			if camp := campaignOf[id]; camp != "" && r.Campaign == "" && (best == "" || touchedAt[id] < touchedAt[best]) {
				best = id
			}
			r.Contact, r.Email = first(r.Contact, id), first(r.Email, c.str("email"))
			if r.Source == "" {
				r.Source = strings.TrimSpace(first(profiles[id].str("source"), c.str("source")))
			}
		}
		if best != "" {
			r.Campaign = campaignOf[best]
		}
		if r.Campaign != "" {
			r.CampaignName = first(campaigns[r.Campaign].str("name"), r.Campaign)
		}
		if r.Source == "" {
			r.Source = "unknown"
		}
	}
	for _, s := range in.Signups {
		if strings.HasPrefix(s.id(), markPrefix) {
			marks[strings.TrimPrefix(s.id(), markPrefix)] = s
			continue
		}
		r := &Row{ID: s.id(), Company: s.str("company"), Contact: s.str("contact"), Email: s.str("email"), Bundle: s.str("item"),
			BundleName: s.str("itemName"), Plan: s.str("plan"), Source: s.str("source"), Campaign: s.str("campaign"),
			LeftOut: s.yes("leftOut"), LeftOutWhy: s.str("leftOutWhy"), Subscription: s.str("subscription"),
			signedUp: firstTime(s.at("confirmedAt"), s.at("_createdAt"))}
		sub := subs[r.Subscription]
		if sub != nil {
			taken[r.Subscription] = true
		}
		r.stand(sub, now)
		if plan := subs[s.str("planSubscription")]; plan != nil { // one person's two bills are one sign-up
			taken[plan.id()] = true
			if sub != nil {
				r.add(plan)
			}
		}
		if sub == nil {
			r.State = StateWaiting
			if at := s.at("cardAt"); !at.IsZero() && now.Sub(at) >= cardWait {
				r.State = StateStoppedAtCard
			}
		}
		stays := r.State == StateTrial || r.State == StatePaying || r.State == StateFirstPayment || r.State == StatePaymentFailed
		if why := first(s.str("reasonText"), Reasons[s.str("reason")]); why != "" && !stays { // who canceled and then kept it has left for no reason
			r.Why = why
		}
		r.Customer = first(companies[r.Company].str("name"), s.str("name"), r.Email, r.ID)
		origin(r)
		rows = append(rows, r)
	}
	for _, sub := range in.Subscriptions {
		if taken[sub.id()] {
			continue
		}
		r := &Row{ID: markPrefix + sub.id(), Subscription: sub.id(),
			signedUp: firstTime(sub.at("trialStartedAt"), sub.at("firstPaidAt"), sub.at("firstCountedAt"), sub.at("_createdAt"))}
		r.stand(sub, now)
		r.Customer = first(companies[r.Company].str("name"), sub.str("name"), sub.id())
		origin(r)
		rows = append(rows, r)
	}
	for _, r := range rows {
		if m := marks[r.Subscription]; r.Subscription != "" && m != nil && m.yes("leftOut") {
			r.LeftOut, r.LeftOutWhy = true, first(m.str("leftOutWhy"), r.LeftOutWhy)
		}
		r.SignedUpAt, r.FirstPaidAt, r.EndedAt = stamp(r.signedUp), stamp(r.firstPaid), stamp(r.ended)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if !rows[i].signedUp.Equal(rows[j].signedUp) {
			return rows[i].signedUp.After(rows[j].signedUp)
		}
		return rows[i].ID < rows[j].ID
	})
	return rows
}

// Reasons are why somebody left, as asked when they cancel.
var Reasons = map[string]string{
	"price": "Too expensive", "missing": "Something was missing", "hard": "Too hard to use",
	"unused": "Did not use it enough", "other": "Another reason",
}

// stand works out where the row is from its subscription.
func (r *Row) stand(sub Rec, now time.Time) {
	r.Monthly, r.MRR, r.Paid = "0.00", "0.00", "0.00"
	if sub == nil {
		return
	}
	r.Company = first(r.Company, sub.str("company"))
	r.Bundle = first(sub.str("item"), r.Bundle)
	r.BundleName = first(sub.str("name"), r.BundleName)
	r.Plan = first(sub.str("interval"), r.Plan)
	r.Currency = first(sub.str("currency"), "usd")
	r.MRR = first(sub.str("mrr"), "0.00")
	r.Monthly = first(sub.str("monthly"), sub.str("mrr"), "0.00")
	r.Paid = first(sub.str("paidTotal"), "0.00")
	r.firstPaid = sub.at("firstPaidAt")
	status := sub.str("status")
	over := status == "canceled" || status == "incompleteExpired"
	if over {
		r.ended = firstTime(sub.at("endedAt"), sub.at("churnedAt"), sub.at("lastEventAt"))
	}
	r.TrialStartedAt = stamp(sub.at("trialStartedAt"))
	trialEnd := firstTime(sub.at("trialEndsAt"), sub.at("trialEndedAt"))
	r.TrialEndsAt = stamp(trialEnd)
	r.started = r.TrialStartedAt != "" || r.TrialEndsAt != ""
	canceling := sub.yes("canceling")
	refused := status == "pastDue" || status == "unpaid" || status == "incomplete" || status == "paused"
	switch {
	case over && !r.firstPaid.IsZero():
		r.State = StateLeftPaying
	case over && r.started:
		r.State = StateLeftTrial
	case over:
		r.State = StateStoppedAtCard
	case status == "trialing" && canceling:
		r.State = StateTrialCanceled
	case status == "trialing":
		r.State = StateTrial
	case refused:
		r.State = StatePaymentFailed
	case r.firstPaid.IsZero():
		r.State = StateFirstPayment
	default:
		r.State = StatePaying
	}
	if !r.started {
		return
	}
	switch {
	case !r.firstPaid.IsZero():
		r.Trial = TrialPaid
	case status == "trialing":
		r.Trial = TrialRunning
	case over && (canceling || !sub.at("canceledAt").IsZero() || !trialEnd.IsZero() && r.ended.Before(trialEnd)):
		r.Trial = TrialCanceled
	case over || status == "unpaid":
		r.Trial = TrialCardFailed
	case refused && now.Sub(trialEnd) >= grace:
		r.Trial = TrialCardFailed
	default:
		r.Trial = TrialUndecided
	}
	switch {
	case r.Why != "":
	case r.State == StateTrialCanceled, r.Trial == TrialCanceled:
		r.Why = "Canceled"
	case r.Trial == TrialCardFailed:
		r.Why = "Card failed"
	}
}

// add counts another subscription's money in the row.
func (r *Row) add(sub Rec) {
	if first(sub.str("currency"), "usd") != r.Currency {
		return
	}
	mrr := first(sub.str("mrr"), "0.00")
	r.MRR, r.Monthly, r.Paid = add(r.MRR, mrr), add(r.Monthly, first(sub.str("monthly"), mrr)), add(r.Paid, first(sub.str("paidTotal"), "0.00"))
}

func byID(rs []Rec) map[string]Rec {
	out := make(map[string]Rec, len(rs))
	for _, r := range rs {
		out[r.id()] = r
	}
	return out
}

// Matches says whether the filter takes the row.
func (f Filter) Matches(r *Row) bool {
	day := ""
	if len(r.SignedUpAt) >= 10 {
		day = r.SignedUpAt[:10]
	}
	return (f.From == "" || day >= f.From) && (f.To == "" || day <= f.To && day != "") &&
		(f.Bundle == "" || r.Bundle == f.Bundle) && (f.Source == "" || r.Source == f.Source)
}

// Share is so many of so many. Share is the part, and empty under
// FewestShares: the count alone is said then.
type Share struct {
	Count int    `json:"count"`
	Of    int    `json:"of"`
	Share string `json:"share"`
	Text  string `json:"text"`
}

func share(n, of int) Share {
	s := Share{Count: n, Of: of, Text: fmt.Sprintf("%d of %d", n, of)}
	if of == 0 {
		s.Text = "None yet"
	}
	if of >= FewestShares {
		s.Share = fmt.Sprintf("%.4f", float64(n)/float64(of))
		s.Text = fmt.Sprintf("%.0f%% (%d of %d)", 100*float64(n)/float64(of), n, of)
	}
	return s
}

// Figures are the totals over some rows.
type Figures struct {
	Signups       int    `json:"signups"`
	TrialsStarted int    `json:"trialsStarted"`
	OnTrial       int    `json:"onTrial"`
	OnTrialEnding int    `json:"onTrialCanceled"`
	TrialToPaid   Share  `json:"trialToPaid"`
	Undecided     int    `json:"undecided"`
	Dropped       int    `json:"dropped"`
	DroppedCancel int    `json:"droppedCanceled"`
	DroppedCard   int    `json:"droppedCardFailed"`
	Paying        int    `json:"paying"`        // customers
	Subscriptions int    `json:"subscriptions"` // what they pay for
	MRR           string `json:"mrr"`
	Currency      string `json:"currency"`
	OtherCurrency bool   `json:"otherCurrencies"` // some MRR is in another currency, and not in MRR
	Paid          string `json:"paid"`
	Kept1         Share  `json:"kept1"`
	Kept3         Share  `json:"kept3"`
	Kept6         Share  `json:"kept6"`
	NoCampaign    Share  `json:"noCampaign"`
	LeftOut       int    `json:"leftOut"`
}

// Month is the sign-ups of one month, or what was lost in it.
type Month struct {
	Month   string `json:"month"`
	Signups int    `json:"signups"`
	Trials  int    `json:"trials"`
	Paid    int    `json:"paid"` // of these sign-ups, paid at least once
	Kept1   Share  `json:"kept1"`
	Kept3   Share  `json:"kept3"`
	Kept6   Share  `json:"kept6"`
	Lost    Share  `json:"lost"` // paying customers who ended in the month, of those paying when it began
}

// Group is the figures of one bundle, source or campaign.
type Group struct {
	Key           string `json:"key"`
	Name          string `json:"name"`
	Signups       int    `json:"signups"`
	TrialsStarted int    `json:"trialsStarted"`
	TrialToPaid   Share  `json:"trialToPaid"`
	Paying        int    `json:"paying"`
	MRR           string `json:"mrr"`
}

// Report is the rows a filter takes and the figures over them.
type Report struct {
	Rows       []*Row  `json:"rows"`
	Figures    Figures `json:"figures"`
	Months     []Month `json:"months"` // the newest first
	ByBundle   []Group `json:"byBundle"`
	BySource   []Group `json:"bySource"`
	ByCampaign []Group `json:"byCampaign"`
	Bundles    []Named `json:"bundles"` // every one there is, to filter by
	Sources    []Named `json:"sources"`
}

// Named is something to choose.
type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// people counts the persons among the rows a test takes.
func people(rows []*Row, ok func(*Row) bool) int {
	seen := map[string]bool{}
	for _, r := range rows {
		if ok(r) {
			seen[r.person()] = true
		}
	}
	return len(seen)
}

func count(rows []*Row, ok func(*Row) bool) int {
	n := 0
	for _, r := range rows {
		if ok(r) {
			n++
		}
	}
	return n
}

func add(a, b string) string {
	x, err := decimal.Parse(a)
	if err != nil {
		return b
	}
	y, err := decimal.Parse(b)
	if err != nil {
		return a
	}
	return decimal.String(new(big.Rat).Add(x, y), 2)
}

func currencyOf(rows []*Row) (string, bool) {
	n := map[string]int{}
	for _, r := range rows {
		if r.MRR != "0.00" || r.Paid != "0.00" {
			n[r.Currency]++
		}
	}
	best := ""
	for c, k := range n {
		if best == "" || k > n[best] || k == n[best] && c < best {
			best = c
		}
	}
	return first(best, "usd"), len(n) > 1
}

// kept is how many of the customers who first paid n months ago or more
// were still paying n months after that.
func kept(cs []customer, n int, now time.Time) Share {
	k, of := 0, 0
	for _, c := range cs {
		at := addMonths(c.paid, n)
		if at.After(now) {
			continue
		}
		of++
		if c.ended.IsZero() || !c.ended.Before(at) {
			k++
		}
	}
	return share(k, of)
}

// addMonths is the same day n months on, or the last of a shorter month.
func addMonths(t time.Time, n int) time.Time {
	u := t.AddDate(0, n, 0)
	if u.Day() != t.Day() {
		u = u.AddDate(0, 0, -u.Day())
	}
	return u
}

// customer is a person who has paid: from their first payment to the end of
// their last subscription, zero while one goes on.
type customer struct{ paid, ended time.Time }

func customers(rows []*Row) []customer {
	at := map[string]*customer{}
	open := map[string]bool{}
	var order []string
	for _, r := range rows {
		if r.firstPaid.IsZero() {
			continue
		}
		p := r.person()
		c := at[p]
		if c == nil {
			c = &customer{paid: r.firstPaid}
			at[p] = c
			order = append(order, p)
		}
		if r.firstPaid.Before(c.paid) {
			c.paid = r.firstPaid
		}
		if r.ended.IsZero() {
			open[p] = true
		} else if r.ended.After(c.ended) {
			c.ended = r.ended
		}
	}
	out := make([]customer, 0, len(order))
	for _, p := range order {
		if open[p] {
			at[p].ended = time.Time{}
		}
		out = append(out, *at[p])
	}
	return out
}

func trialToPaid(rows []*Row) Share {
	paid := count(rows, func(r *Row) bool { return r.Trial == TrialPaid })
	dropped := count(rows, func(r *Row) bool { return r.Trial == TrialCanceled || r.Trial == TrialCardFailed })
	return share(paid, paid+dropped)
}

func signedUp(*Row) bool { return true }

func figures(rows []*Row, now time.Time) Figures {
	trial := func(outcome string) int { return count(rows, func(r *Row) bool { return r.Trial == outcome }) }
	cs := customers(rows)
	f := Figures{
		Signups:       people(rows, signedUp),
		TrialsStarted: count(rows, func(r *Row) bool { return r.started }),
		OnTrial:       trial(TrialRunning),
		OnTrialEnding: count(rows, func(r *Row) bool { return r.State == StateTrialCanceled }),
		TrialToPaid:   trialToPaid(rows),
		Undecided:     trial(TrialUndecided),
		DroppedCancel: trial(TrialCanceled),
		DroppedCard:   trial(TrialCardFailed),
		Paying:        people(rows, (*Row).paying),
		Subscriptions: count(rows, (*Row).paying),
		Kept1:         kept(cs, 1, now), Kept3: kept(cs, 3, now), Kept6: kept(cs, 6, now),
		NoCampaign: share(count(rows, func(r *Row) bool { return r.Campaign == "" }), len(rows)),
		MRR:        "0.00", Paid: "0.00",
	}
	f.Dropped = f.DroppedCancel + f.DroppedCard
	f.Currency, f.OtherCurrency = currencyOf(rows)
	for _, r := range rows {
		if r.Currency == f.Currency {
			f.MRR, f.Paid = add(f.MRR, r.MRR), add(f.Paid, r.Paid)
		}
	}
	return f
}

func months(rows []*Row, now time.Time) []Month {
	of := map[string][]*Row{}
	oldest := now
	for _, r := range rows {
		if r.signedUp.IsZero() {
			continue
		}
		of[r.SignedUpAt[:7]] = append(of[r.SignedUpAt[:7]], r)
		if r.signedUp.Before(oldest) {
			oldest = r.signedUp
		}
	}
	all := customers(rows)
	var out []Month
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 24; i++ {
		from := start.AddDate(0, -i, 0)
		to := from.AddDate(0, 1, 0)
		if !oldest.Before(to) {
			break
		}
		m := from.Format("2006-01")
		mine := of[m]
		cs := customers(mine)
		had, lost := 0, 0
		for _, c := range all {
			if c.paid.Before(from) && (c.ended.IsZero() || !c.ended.Before(from)) {
				had++
				if !c.ended.IsZero() && c.ended.Before(to) {
					lost++
				}
			}
		}
		out = append(out, Month{Month: m, Signups: people(mine, signedUp), Trials: count(mine, func(r *Row) bool { return r.started }),
			Paid: len(cs), Kept1: kept(cs, 1, now), Kept3: kept(cs, 3, now), Kept6: kept(cs, 6, now), Lost: share(lost, had)})
	}
	return out
}

func groups(rows []*Row, currency string, key func(*Row) Named) []Group {
	of := map[string][]*Row{}
	names := map[string]string{}
	var keys []string
	for _, r := range rows {
		k := key(r)
		if _, ok := of[k.ID]; !ok {
			keys = append(keys, k.ID)
		}
		of[k.ID] = append(of[k.ID], r)
		names[k.ID] = first(names[k.ID], k.Name)
	}
	out := make([]Group, 0, len(keys))
	for _, k := range keys {
		g := Group{Key: k, Name: names[k], Signups: people(of[k], signedUp), TrialsStarted: count(of[k], func(r *Row) bool { return r.started }),
			TrialToPaid: trialToPaid(of[k]), Paying: people(of[k], (*Row).paying), MRR: "0.00"}
		for _, r := range of[k] {
			if r.Currency == currency {
				g.MRR = add(g.MRR, r.MRR)
			}
		}
		out = append(out, g)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Signups != out[j].Signups {
			return out[i].Signups > out[j].Signups
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func bundleOf(r *Row) Named {
	return Named{ID: r.Bundle, Name: first(r.BundleName, r.Bundle, "Not chosen yet")}
}
func sourceOf(r *Row) Named { return Named{ID: r.Source, Name: r.Source} }
func campaignOf(r *Row) Named {
	return Named{ID: r.Campaign, Name: first(r.CampaignName, "No campaign")}
}

func choices(rows []*Row, key func(*Row) Named) []Named {
	seen := map[string]bool{}
	out := []Named{}
	for _, r := range rows {
		if k := key(r); k.ID != "" && !seen[k.ID] {
			seen[k.ID] = true
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Work gives the rows a filter takes and the figures over them. Rows left
// out are in the rows and in no figure.
func Work(in Input, f Filter, now time.Time) Report {
	now = now.UTC()
	all := Rows(in, now)
	rows, counted := []*Row{}, []*Row{}
	for _, r := range all {
		if !f.Matches(r) {
			continue
		}
		rows = append(rows, r)
		if !r.LeftOut {
			counted = append(counted, r)
		}
	}
	fig := figures(counted, now)
	fig.LeftOut = len(rows) - len(counted)
	return Report{Rows: rows, Figures: fig, Months: months(counted, now),
		ByBundle: groups(counted, fig.Currency, bundleOf), BySource: groups(counted, fig.Currency, sourceOf), ByCampaign: groups(counted, fig.Currency, campaignOf),
		Bundles: choices(all, bundleOf), Sources: choices(all, sourceOf)}
}

// Totals are the figures with nobody in them: no name, address, company or
// id, nor what anybody typed. A group of fewer than FewestPeople is counted
// under Other.
type Totals struct {
	AsOf       string            `json:"asOf"`
	Figures    Figures           `json:"figures"`
	Meaning    map[string]string `json:"meaning"`
	Months     []Month           `json:"months"`
	ByBundle   []Group           `json:"byBundle"`
	BySource   []Group           `json:"bySource"`
	ByCampaign []Group           `json:"byCampaign"`
}

// Meaning says what each figure counts, for whoever quotes it.
var Meaning = map[string]string{
	"signups":       "People who signed up or subscribed, once each",
	"trialsStarted": "Trials that began: a card was accepted",
	"onTrial":       "Trials running now, those already canceled included",
	"trialToPaid":   "Of the trials that are over and decided, those whose first payment went through; running and undecided ones are counted beside it",
	"undecided":     "Trials that are over and whose first payment is still being tried",
	"dropped":       "Trials that ended without a payment: canceled, or the card failed",
	"paying":        "Customers with a subscription paid at least once and not ended",
	"subscriptions": "Subscriptions those customers pay for",
	"mrr":           "Monthly recurring revenue at full price, of subscriptions paid at least once",
	"kept":          "Of the customers who first paid at least so many months ago, those still paying that long after",
	"lost":          "Of the customers paying when the month began, those who ended in it",
	"noCampaign":    "Sign-ups no campaign is known for",
	"leftOut":       "Rows left out of every figure: gifts, tests and the business's own",
}

// Quiet makes the totals of a report.
func (r Report) Quiet(now time.Time) Totals {
	now = now.UTC()
	var counted []*Row
	for _, x := range r.Rows {
		if !x.LeftOut {
			counted = append(counted, x)
		}
	}
	few := func(key func(*Row) Named) []Group {
		n := map[string]map[string]bool{}
		for _, x := range counted {
			k := key(x).ID
			if n[k] == nil {
				n[k] = map[string]bool{}
			}
			n[k][x.person()] = true
		}
		gs := groups(counted, r.Figures.Currency, func(x *Row) Named {
			if k := key(x); len(n[k.ID]) >= FewestPeople {
				return k
			}
			return Named{ID: "other", Name: "Other"}
		})
		for i := range gs {
			gs[i].Key = gs[i].Name
		}
		return gs
	}
	return Totals{AsOf: stamp(now), Figures: r.Figures, Meaning: Meaning, Months: r.Months,
		ByBundle: few(bundleOf), BySource: few(sourceOf), ByCampaign: few(campaignOf)}
}
