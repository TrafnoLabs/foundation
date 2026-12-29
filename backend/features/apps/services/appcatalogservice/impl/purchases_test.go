package impl

import (
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
)

func (h *shop) reserve(args appcatalogservice.ReserveArgs) string {
	args.ServiceArgs = h.server()
	if args.Until.IsZero() {
		args.Until = h.now.Add(2 * time.Hour)
	}
	return h.s.Reserve(args).Common.ErrorCode
}

func (h *shop) bought(key, sub, item string, tenant uint64, more ...func(*appcatalogservice.JoinPurchaseArgs)) string {
	args := appcatalogservice.JoinPurchaseArgs{ServiceArgs: h.server(), Key: key, Subscription: sub, Item: item, Status: "trialing", PaidUntil: h.now.AddDate(0, 0, 30), TenantID: tenant}
	for _, f := range more {
		f(&args)
	}
	return h.s.JoinPurchase(args).Common.ErrorCode
}

func (h *shop) of(sub string) appcatalogservice.Subscription {
	h.t.Helper()
	r := h.s.Sales(appcatalogservice.SalesArgs{ServiceArgs: h.as(1, 5)})
	h.ok(r.Common)
	for _, x := range r.Subscriptions {
		if x.Subscription == sub {
			return x
		}
	}
	return appcatalogservice.Subscription{}
}

// What was reserved is joined by what Stripe said, before or after Billing
// heard of it, once.
func TestAPurchaseJoinsItsTenant(t *testing.T) {
	h := newShop(t)
	h.sells()
	in := appcatalogservice.ReserveArgs{Key: "a", Item: "i-write", Customer: "c9"}
	for range 2 {
		if e := h.reserve(in); e != "" {
			t.Fatalf("cannot reserve: %s", e)
		}
	}
	if h.offered("docs", 15) {
		t.Fatal("reserving opened it")
	}
	for range 2 {
		if e := h.bought("a", "s1", "i-write", 15); e != "" {
			t.Fatalf("not joined: %s", e)
		}
	}
	if !h.offered("docs", 15) || h.offered("till", 15) {
		t.Fatal("the tenant does not have what was bought for it, and that alone")
	}
	// Billing's events go on from there
	h.send("s1", map[string]any{"customer": "c9", "item": "i-write", "status": "active", "quantity": 1})
	if x := h.of("s1"); x.TenantID != 15 || x.Status != "active" {
		t.Fatalf("after the event: %+v", x)
	}
	// a second one of the same person's, whose event comes first
	in.Key, in.Item, in.Personal = "b", "i-sell", true
	if e := h.reserve(in); e != "" {
		t.Fatal(e)
	}
	h.send("s2", map[string]any{"customer": "c9", "item": "i-sell", "status": "active", "quantity": 1})
	if x := h.of("s2"); x.TenantID != 0 {
		t.Fatalf("it was joined by whose it is while it was being bought: %+v", x)
	}
	if e := h.bought("b", "s2", "i-sell", 15); e != "purchase_differs" {
		t.Fatalf("a purchase for a person was joined for nobody: %q", e)
	}
	if e := h.bought("b", "s2", "i-sell", 15, func(a *appcatalogservice.JoinPurchaseArgs) { a.UserID = 7 }); e != "" {
		t.Fatal(e)
	}
	if x := h.of("s2"); x.TenantID != 15 {
		t.Fatalf("not joined: %+v", x)
	}
	// what this customer buys later without a purchase goes with the rest
	h.send("s3", map[string]any{"customer": "c9", "item": "i-sell", "status": "active", "quantity": 1})
	if x := h.of("s3"); x.TenantID != 15 {
		t.Fatalf("not joined with its others: %+v", x)
	}
}

func TestAPurchaseJoinsNothingElse(t *testing.T) {
	h := newShop(t)
	h.sells()
	if c := h.s.Reserve(appcatalogservice.ReserveArgs{ServiceArgs: h.as(1, 5), Key: "x", Item: "i-write", Until: h.now.Add(time.Hour)}).Common.ErrorCode; c != "services_only" {
		t.Fatalf("a person reserved: %q", c)
	}
	if c := h.s.JoinPurchase(appcatalogservice.JoinPurchaseArgs{ServiceArgs: h.as(1, 5), Key: "x", Subscription: "s", TenantID: 10}).Common.ErrorCode; c != "services_only" {
		t.Fatalf("a person joined: %q", c)
	}
	want := func(what, got, code string) {
		t.Helper()
		if got != code {
			t.Errorf("%s: %q, not %q", what, got, code)
		}
	}
	h.reserve(appcatalogservice.ReserveArgs{Key: "a", Item: "i-write"})
	want("never reserved", h.bought("nothing", "s1", "i-write", 15), "purchase_not_found")
	want("a tenant that was there", h.bought("a", "s1", "i-write", 10), "purchase_differs")
	want("another item", h.bought("a", "s1", "i-sell", 15), "purchase_differs")
	want("more of it", h.bought("a", "s1", "i-write", 15, func(a *appcatalogservice.JoinPurchaseArgs) { a.Quantity = 3 }), "purchase_differs")
	want("reserved again for something else", h.reserve(appcatalogservice.ReserveArgs{Key: "a", Item: "i-sell"}), "purchase_differs")
	want("for nobody's tenant", h.reserve(appcatalogservice.ReserveArgs{Key: "t", Item: "i-sell", TenantID: 99}), "tenant_not_found")
	h.reserve(appcatalogservice.ReserveArgs{Key: "seats", Item: "i-sell", TenantID: 10, By: 2, Quantity: 3})
	want("a purchase for another tenant", h.bought("seats", "s9", "i-sell", 15, func(a *appcatalogservice.JoinPurchaseArgs) { a.Quantity = 3 }), "purchase_differs")
	want("its own", h.bought("seats", "s9", "i-sell", 10, func(a *appcatalogservice.JoinPurchaseArgs) { a.Quantity = 3 }), "")

	want("it", h.bought("a", "s1", "i-write", 15), "")
	want("a second subscription for it", h.bought("a", "s2", "i-write", 15), "purchase_used")
	h.reserve(appcatalogservice.ReserveArgs{Key: "b", Item: "i-write"})
	want("one that is another's", h.bought("b", "s1", "i-write", 16), "subscription_joined")

	h.reserve(appcatalogservice.ReserveArgs{Key: "late", Item: "i-write", Customer: "c1"})
	h.now = h.now.Add(3 * time.Hour)
	want("too late", h.bought("late", "s5", "i-write", 15), "purchase_late")
	if x := h.of("s5"); x.TenantID != 0 {
		t.Errorf("a late one was joined: %+v", x)
	}
}

// Two processes at once, and Billing's event between them.
func TestAPurchaseJoinedByTwoAtOnce(t *testing.T) {
	h := newShop(t)
	h.sells()
	h.reserve(appcatalogservice.ReserveArgs{Key: "a", Item: "i-write", Customer: "c9"})
	ev := h.event("s1", map[string]any{"customer": "c9", "item": "i-write", "status": "trialing", "quantity": 1})
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() {
			if i == 3 {
				if r := h.s.Subscribed(ev); r.Common.Code >= 300 {
					t.Errorf("the event: %s", r.Common.Message)
				}
				return
			}
			if e := h.bought("a", "s1", "i-write", 15); e != "" {
				t.Errorf("a join: %s", e)
			}
		})
	}
	wg.Wait()
	r := h.s.Sales(appcatalogservice.SalesArgs{ServiceArgs: h.as(1, 5)})
	if len(r.Subscriptions) != 1 || r.Subscriptions[0].TenantID != 15 {
		t.Fatalf("%+v", r.Subscriptions)
	}
}
