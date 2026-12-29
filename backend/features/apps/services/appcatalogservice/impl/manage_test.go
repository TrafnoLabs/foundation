package impl

import (
	"context"
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"slices"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// What subscribers pay, with their extra people, those named and their
// discounts (forge 88m).
func TestSalesFigures(t *testing.T) {
	h := newShop(t)
	s := h.s.(*service)
	d := s.deps()
	bills := map[string]appcatalogservice.Bill{
		"sub-1": {Rate: "39.00", Interval: "month", Discount: "half", DiscountName: "Holidays", DiscountOff: 50, DiscountUntil: h.now.AddDate(0, 2, 0)},
		"sub-2": {Rate: "31.00", Interval: "month"},
		"sub-3": {Rate: "390.00", Interval: "year"},
		"sub-4": {Rate: "39.00", Interval: "month"},
	}
	d.Selling = func(context.Context, uint64) (appcatalogservice.Shop, error) {
		return appcatalogservice.Shop{Items: []appcatalogservice.SaleItem{{Item: "i-write", Name: "Write", Interval: "month"}}, Bills: bills, Currency: "usd", Manages: true}, nil
	}
	s.deps = func() Deps { return d }
	authz.ResourceTypes.Register(d.Registry, authz.ResourceType{Descriptor: extensions.Descriptor{ID: "novel"}, Parent: "tenant",
		Actions: []authz.Action{{Name: "write", Class: authz.ClassWrite, Seat: "words"}}})
	h.sells()
	h.ok(h.s.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: h.as(1, 5), Item: "i-write", App: "write", Seats: 3}).Common)
	h.ok(h.s.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: h.as(1, 5), Item: "i-more", App: "write", Extra: true}).Common)
	until := h.now.AddDate(0, 1, 0)
	h.send("sub-1", active("acme", "i-write", until))
	h.join("sub-1", 10)
	more := active("acme", "i-more", until)
	more["quantity"] = 2
	h.send("sub-2", more)
	h.send("sub-3", active("mill", "i-sell", until))
	trial := active("new", "i-write", until)
	trial["status"] = "trialing"
	h.send("sub-4", trial)
	h.ok(h.s.SetSeat(appcatalogservice.SetSeatArgs{ServiceArgs: h.as(2, 10), App: "words", TenantID: 10, UserID: 2, Given: true}).Common)

	read := func() map[string]appcatalogservice.Subscription {
		t.Helper()
		r := h.s.Sales(appcatalogservice.SalesArgs{ServiceArgs: h.as(1, 5)})
		h.ok(r.Common)
		if !r.Manages || r.Currency != "usd" || len(r.Named) != 1 || r.Named[0] != (appcatalogservice.NamedOf{TenantID: 10, App: "words", Name: "words", Named: 1, Limit: 5}) {
			t.Fatalf("sales: %+v", r)
		}
		out := map[string]appcatalogservice.Subscription{}
		for _, x := range r.Subscriptions {
			out[x.Subscription] = x
		}
		return out
	}
	got := read()
	for id, cents := range map[string]int64{"sub-1": 1950, "sub-2": 6200, "sub-3": 3250, "sub-4": 0} {
		if got[id].Monthly != cents {
			t.Errorf("%s brings %d a month, want %d", id, got[id].Monthly, cents)
		}
	}
	if x := got["sub-1"]; x.People != 3 || x.DiscountOff != 50 || x.Extra {
		t.Errorf("sub-1: %+v", x)
	}
	if x := got["sub-2"]; x.People != 0 || x.Quantity != 2 || !x.Extra || x.TenantID != 10 {
		t.Errorf("sub-2: %+v", x)
	}
	// Once it ends, the discount is not shown and the price is whole
	h.now = h.now.AddDate(0, 2, 1)
	if x := read()["sub-1"]; x.Discount != "" || x.Monthly != 3900 {
		t.Errorf("after the discount: %+v", x)
	}
}

// Only a Super Administrator changes what is billed, through the seller's
// Billing; what Billing refuses is told as it is.
func TestManageSubscriptions(t *testing.T) {
	h := newShop(t)
	s := h.s.(*service)
	d := s.deps()
	var asked []string
	var inputs map[string]any
	answer, wrong := map[string]any{}, error(nil)
	d.Billing = func(_ context.Context, seller uint64, graph string, in map[string]any) (map[string]any, error) {
		if seller != 5 {
			t.Errorf("asked of %d", seller)
		}
		asked, inputs = append(asked, graph), in
		return answer, wrong
	}
	s.deps = func() Deps { return d }
	change := appcatalogservice.ChangeSubscriptionArgs{ServiceArgs: h.as(1, 5), Subscription: "sub-1", Quantity: 4}
	if r := h.s.ChangeSubscription(change); r.Common.ErrorCode != "no_seller" {
		t.Errorf("with nobody selling: %+v", r.Common)
	}
	h.sells()
	owner := h.as(2, 10)
	for _, r := range []features.ServiceResponse{
		h.s.ChangeSubscription(appcatalogservice.ChangeSubscriptionArgs{ServiceArgs: owner, Subscription: "sub-1", Discount: "all"}).Common,
		h.s.SaveDiscount(appcatalogservice.SaveDiscountArgs{ServiceArgs: owner, Name: "Mine", Percent: 100, Months: 36}).Common,
		h.s.StopDiscount(appcatalogservice.StopDiscountArgs{ServiceArgs: owner, ID: "d"}).Common,
		h.s.SubscribeLink(appcatalogservice.SubscribeLinkArgs{ServiceArgs: owner, TenantID: 10, Item: "i-sell"}).Common,
	} {
		if r.Code != 403 {
			t.Errorf("allowed: %+v", r)
		}
	}
	if len(asked) != 0 {
		t.Fatalf("Billing was asked %v", asked)
	}

	answer = map[string]any{"changed": true, "error": ""}
	if r := h.s.ChangeSubscription(change); r.Common.Code >= 300 || !r.Changed || inputs["quantity"] != 4 || inputs["subscription"] != "sub-1" {
		t.Errorf("changed: %+v %v", r, inputs)
	}
	from := time.Date(2027, 1, 2, 0, 0, 0, 0, time.FixedZone("", -6*3600))
	if r := h.s.SaveDiscount(appcatalogservice.SaveDiscountArgs{ServiceArgs: h.as(1, 5), Name: "Launch", Percent: 100, Lasts: appcatalogservice.LastsForever, Offered: true, From: from}); r.Common.Code >= 300 || inputs["lasts"] != "forever" || r.ID == "" || inputs["id"] != r.ID || inputs["from"] != "2027-01-02T06:00:00Z" || inputs["until"] != "" {
		t.Errorf("saved: %+v %v", r, inputs)
	}
	wrong = &Refused{Why: "the subscription has ended or never began"}
	if r := h.s.ChangeSubscription(change).Common; r.Code != 409 || r.Message != "the subscription has ended or never began" {
		t.Errorf("refused: %+v", r)
	}
	wrong = errors.New("the key is sk_live_x")
	if r := h.s.ChangeSubscription(change).Common; r.Code != 500 || r.Message == wrong.Error() {
		t.Errorf("failed: %+v", r)
	}
	wrong = nil

	// A link is for whoever pays for the tenant already
	link := appcatalogservice.SubscribeLinkArgs{ServiceArgs: h.as(1, 5), TenantID: 10, Item: "i-sell"}
	if r := h.s.SubscribeLink(link).Common; r.ErrorCode != "no_customer" {
		t.Errorf("a link for nobody: %+v", r)
	}
	h.send("sub-1", active("acme", "i-write", h.now.AddDate(0, 1, 0)))
	h.join("sub-1", 10)
	answer = map[string]any{"link": map[string]any{"url": "https://pay.test/1", "discount": "Free for the first month (Launch)"}}
	if r := h.s.SubscribeLink(link); r.Common.Code >= 300 || r.URL != "https://pay.test/1" || r.Discount == "" || inputs["customer"] != "acme" || inputs["quantity"] != 1 {
		t.Errorf("link: %+v %v", r, inputs)
	}
}

// A trial is shown with what it will charge, to who may pay, and ended by a
// person of the tenant alone, the bundle's subscription and the plan's
// together (forge 88k-5b).
func TestStartNow(t *testing.T) {
	h := newShop(t)
	s := h.s.(*service)
	d := s.deps()
	d.Selling = func(context.Context, uint64) (appcatalogservice.Shop, error) {
		return appcatalogservice.Shop{Items: []appcatalogservice.SaleItem{{Item: "i-write", Name: "Write"}, {Item: "i-me", Name: "Personal"}}, Currency: "usd",
			Bills: map[string]appcatalogservice.Bill{"sub-1": {Rate: "39.00", Interval: "month", Discount: "half", DiscountOff: 50}, "sub-2": {Rate: "5.00", Interval: "month"}}}, nil
	}
	var asked []string
	changed := true
	d.Billing = func(_ context.Context, seller uint64, graph string, in map[string]any) (map[string]any, error) {
		if seller != 5 || graph != "fn-billing-changeSubscription" || in["start"] != true || in["ends"] != "no" {
			t.Errorf("asked %d %s %v", seller, graph, in)
		}
		asked = append(asked, in["subscription"].(string))
		return map[string]any{"changed": changed}, nil
	}
	s.deps = func() Deps { return d }
	h.sells()
	until := h.now.AddDate(0, 0, 20)
	trialing := func(customer, item string) map[string]any {
		v := active(customer, item, until)
		v["status"] = "trialing"
		return v
	}
	h.send("sub-2", trialing("acme", "i-me"))
	h.send("sub-1", trialing("acme", "i-write"))
	h.join("sub-1", 10)
	if err := s.db.Model(&catalog.Entitlement{}).Where("subscription = ?", "sub-2").Update("tenant_id", 10).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.db.Create(&catalog.Sale{SellerID: 5, Item: "i-me", Plan: true}).Error; err != nil {
		t.Fatal(err)
	}
	trial.Set(map[uint64]trial.Limits{10: {Members: 3}})
	t.Cleanup(func() { trial.Set(nil) })
	stand := func(user uint64) *appcatalogservice.Trial {
		t.Helper()
		r := h.s.Standing(appcatalogservice.StandingArgs{ServiceArgs: h.as(user, 10), TenantID: 10})
		h.ok(r.Common)
		return r.Trial
	}
	got := stand(2)
	if got == nil || !got.Until.Equal(until) || got.Ends || got.Total != "24.50" || got.Currency != "usd" || got.Limits == nil || got.Limits.Members != 3 ||
		len(got.Charges) != 2 || got.Charges[0] != (appcatalogservice.Charge{Name: "Write", Amount: "19.50", Interval: "month"}) || got.Charges[1].Name != "Personal" {
		t.Fatalf("the trial: %+v", got)
	}
	if v := stand(3); v == nil || v.Total != "" || len(v.Charges) != 0 {
		t.Errorf("what whoever may not pay sees: %+v", v)
	}
	if r := h.s.StartNow(appcatalogservice.StartNowArgs{ServiceArgs: h.as(3, 10), TenantID: 10}); r.Common.Code != 403 {
		t.Errorf("by a member: %+v", r.Common)
	}
	if r := h.s.StartNow(appcatalogservice.StartNowArgs{ServiceArgs: h.as(2, 10), TenantID: 11}); r.Common.Code != 403 {
		t.Errorf("another tenant's: %+v", r.Common)
	}
	server := features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(10)}
	if r := h.s.StartNow(appcatalogservice.StartNowArgs{ServiceArgs: server, TenantID: 10}); r.Common.Code != 403 || len(asked) != 0 {
		t.Errorf("by the server: %+v, asked %v", r.Common, asked)
	}
	h.ok(h.s.StartNow(appcatalogservice.StartNowArgs{ServiceArgs: h.as(2, 10), TenantID: 10}).Common)
	if len(asked) != 2 || asked[0] != "sub-1" || asked[1] != "sub-2" {
		t.Errorf("started %v", asked)
	}
	// On Stripe's own page the bundle alone is canceled: the plan goes on, is
	// charged, and is all that starting now charges
	h.send("sub-1", map[string]any{"cancelAtPeriodEnd": true})
	if v := stand(2); v.Ends || !slices.Equal(v.Stops, []string{"Write"}) || v.Total != "5.00" || len(v.Charges) != 1 || v.Charges[0].Name != "Personal" {
		t.Errorf("half canceled: %+v", v)
	}
	asked = nil
	h.ok(h.s.StartNow(appcatalogservice.StartNowArgs{ServiceArgs: h.as(2, 10), TenantID: 10}).Common)
	if !slices.Equal(asked, []string{"sub-2"}) {
		t.Errorf("started %v, the canceled one too", asked)
	}
	h.send("sub-2", map[string]any{"cancelAtPeriodEnd": true})
	if v := stand(2); !v.Ends || len(v.Stops) != 0 || v.Total != "24.50" {
		t.Errorf("all canceled: %+v", v)
	}
	changed = false
	if r := h.s.StartNow(appcatalogservice.StartNowArgs{ServiceArgs: h.as(2, 10), TenantID: 10}); r.Common.ErrorCode != "no_trial" {
		t.Errorf("once begun: %+v", r.Common)
	}
	h.send("sub-1", active("acme", "i-write", until))
	h.send("sub-2", active("acme", "i-me", until))
	if v := stand(2); v != nil {
		t.Errorf("still a trial: %+v", v)
	}
}

// A trial is canceled by who may pay or by the server for them, kept again,
// and, canceled, is over on its last day without days of grace (forge
// 88k-4a).
func TestCancelTrial(t *testing.T) {
	h := newShop(t)
	s := h.s.(*service)
	d := s.deps()
	var asked, left []string
	d.Billing = func(_ context.Context, _ uint64, graph string, in map[string]any) (map[string]any, error) {
		sub, ends := in["subscription"].(string), in["ends"].(string)
		if graph != "fn-billing-changeSubscription" || in["start"] != nil {
			t.Errorf("asked %s %v", graph, in)
		}
		asked = append(asked, sub+" "+ends)
		h.send(sub, map[string]any{"cancelAtPeriodEnd": ends == "yes"})
		return map[string]any{"changed": true}, nil
	}
	d.Left = func(_ context.Context, tenant uint64, reason, text string) error {
		left = append(left, fmt.Sprint(tenant, " ", reason, " ", text))
		return nil
	}
	s.deps = func() Deps { return d }
	h.sells()
	v := active("acme", "i-write", h.now.AddDate(0, 0, 20))
	v["status"] = "trialing"
	h.send("sub-1", v)
	h.join("sub-1", 10)
	cancel := func(as features.ServiceArgs, tenant uint64, keep bool, reason string) features.ServiceResponse {
		return h.s.CancelTrial(appcatalogservice.CancelTrialArgs{ServiceArgs: as, TenantID: tenant, Keep: keep, Reason: reason}).Common
	}
	server := features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(10)}
	app := features.ServiceArgs{Ctx: context.Background(), Principal: features.AppPrincipal(10, "write")}
	if a, b, c := cancel(h.as(3, 10), 10, false, ""), cancel(h.as(2, 10), 11, false, ""), cancel(app, 10, false, ""); a.Code != 403 || b.Code != 403 || c.Code != 403 || len(asked) != 0 {
		t.Fatalf("by who may not: %d %d %d, asked %v", a.Code, b.Code, c.Code, asked)
	}
	h.ok(cancel(server, 10, false, "price"))
	h.ok(cancel(h.as(2, 10), 10, true, "price"))
	h.ok(cancel(h.as(2, 10), 10, false, ""))
	if !slices.Equal(asked, []string{"sub-1 yes", "sub-1 no", "sub-1 yes"}) || !slices.Equal(left, []string{"10 price "}) {
		t.Errorf("asked %v, left %v", asked, left)
	}
	if held, tell := h.holds(); held != nil || tell != nil {
		t.Errorf("held %v, told %v while it runs", held, tell)
	}
	h.now = h.now.AddDate(0, 0, 20)
	h.send("sub-1", map[string]any{"status": "canceled"})
	if held, tell := h.holds(); !slices.Equal(held, []string{"docs", "words", "write"}) || !slices.Equal(tell, []string{"sub-1:" + catalog.TellEnded}) {
		t.Errorf("held %v, told %v on its last day", held, tell)
	}
	st := h.s.Standing(appcatalogservice.StandingArgs{ServiceArgs: h.as(2, 10), TenantID: 10})
	if len(st.Stopped) != 1 || !st.Stopped[0].Paid.Trial || st.Stopped[0].Paid.Standing != catalog.StandingStopped {
		t.Errorf("standing %+v", st)
	}
	if r := cancel(h.as(2, 10), 10, false, ""); r.ErrorCode != "no_trial" {
		t.Errorf("once over: %+v", r)
	}
	h.send("sub-1", map[string]any{"status": "active"})
	if held, _ := h.holds(); held != nil {
		t.Errorf("paid after all: %v", held)
	}
	h.send("sub-1", map[string]any{"status": "canceled"}) // now it was paid for, so there are days of grace
	if held, _ := h.holds(); held != nil {
		t.Errorf("held at once after paying: %v", held)
	}
}
