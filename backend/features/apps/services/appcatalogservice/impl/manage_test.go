package impl

import (
	"context"
	"errors"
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
