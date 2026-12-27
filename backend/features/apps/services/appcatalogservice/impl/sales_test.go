package impl

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// shop is a deployment where tenant 5 sells two bundles that share an app:
// Write (docs, words) and Sell (docs, till), with user 1 its Super
// Administrator and user 2 the owner of tenant 10.
type shop struct {
	t   *testing.T
	s   appcatalogservice.Service
	now time.Time
	seq uint64
}

func newShop(t *testing.T) *shop {
	t.Helper()
	ctx := context.Background()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(authz.Models(), catalog.Models())...); err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	apps.ContributeAccess(reg)
	catalog.ContributeAccess(reg)
	for id, needs := range map[string][]string{"base": nil, "docs": {"base"}, "words": {"docs"}, "till": nil} {
		catalog.Packages.Register(reg, catalog.Package{Descriptor: extensions.Descriptor{ID: id}, Title: id, Kind: catalog.KindApp, Requires: needs})
	}
	catalog.Packages.Register(reg, catalog.Package{Descriptor: extensions.Descriptor{ID: "write"}, Title: "Write", Kind: catalog.KindBundle, Requires: []string{"docs", "words"}})
	catalog.Packages.Register(reg, catalog.Package{Descriptor: extensions.Descriptor{ID: "sell"}, Title: "Sell", Kind: catalog.KindBundle, Requires: []string{"docs", "till"}})
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	for _, g := range []authz.GrantArgs{{UserID: 1, RoleID: authz.RoleSuperAdmin, Resource: "app"}, {UserID: 2, RoleID: authz.RoleOwner, Resource: "tenant:10"}, {UserID: 3, RoleID: authz.RoleViewer, Resource: "tenant:10"}} {
		if _, err := pol.Grant(ctx, nil, g); err != nil {
			t.Fatal(err)
		}
	}
	in := func(id string) apps.Install {
		return apps.Install{App: id, Status: apps.InstallInstalled, Version: apps.Version{Version: 1}}
	}
	store := fakeStore{10: {"base": in("base"), "docs": in("docs"), "words": in("words")}}
	h := &shop{t: t, now: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)}
	deps := Deps{Projections: store, Registry: reg, Policy: pol, Always: []string{"base"}, Now: func() time.Time { return h.now },
		Tenant: func(_ context.Context, id uint64) (bool, error) { return id >= 5 && id < 20, nil },
		PayLink: func(_ context.Context, seller uint64, subscription, customer, item string, ended bool) (string, error) {
			if ended {
				return "new:" + customer + ":" + item, nil
			}
			return "portal:" + subscription, nil
		}}
	h.s = New(WithDB(gdb), WithDeps(func() Deps { return deps }))
	return h
}

func (h *shop) as(user, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: tenant}}
}

func (h *shop) server() features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(5)}
}

func (h *shop) ok(r features.ServiceResponse) {
	h.t.Helper()
	if r.Code >= 300 {
		h.t.Fatalf("%d %s: %s", r.Code, r.ErrorCode, r.Message)
	}
}

// event is the next event of a subscription in the seller's Billing.
func (h *shop) event(sub string, values map[string]any) appcatalogservice.SubscribedArgs {
	h.seq++
	raw := map[string]json.RawMessage{}
	for k, v := range values {
		raw[k], _ = json.Marshal(v)
	}
	return appcatalogservice.SubscribedArgs{ServiceArgs: h.server(), SellerID: 5, Subscription: sub, Values: raw, At: h.now, Seq: h.seq}
}

func (h *shop) send(sub string, values map[string]any) {
	h.t.Helper()
	h.ok(h.s.Subscribed(h.event(sub, values)).Common)
}

func (h *shop) sells() {
	h.t.Helper()
	h.ok(h.s.SetSeller(appcatalogservice.SetSellerArgs{ServiceArgs: h.as(1, 5), TenantID: 5}).Common)
	h.ok(h.s.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: h.as(1, 5), Item: "i-write", App: "write"}).Common)
	h.ok(h.s.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: h.as(1, 5), Item: "i-sell", App: "sell"}).Common)
}

func (h *shop) join(sub string, tenant uint64) {
	h.t.Helper()
	h.ok(h.s.JoinSubscription(appcatalogservice.JoinSubscriptionArgs{ServiceArgs: h.as(1, 5), Subscription: sub, TenantID: tenant}).Common)
}

func (h *shop) offered(app string, tenant uint64) bool {
	h.t.Helper()
	r := h.s.Offered(appcatalogservice.OfferedArgs{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(tenant)}, App: app, TenantID: tenant})
	h.ok(r.Common)
	return r.Offered
}

func (h *shop) holds() ([]string, []string) {
	h.t.Helper()
	r := h.s.Holds(appcatalogservice.HoldsArgs{ServiceArgs: h.server()})
	h.ok(r.Common)
	var held, tell []string
	for _, x := range r.Holds {
		if x.TenantID != 10 {
			h.t.Errorf("tenant %d is held", x.TenantID)
		}
		held = append(held, x.App)
	}
	for _, x := range r.Tell {
		tell = append(tell, x.Subscription+":"+x.Step)
		h.ok(h.s.Told(appcatalogservice.ToldArgs{ServiceArgs: h.server(), SellerID: r.Seller, Subscription: x.Subscription, Stopped: x.Stopped, Step: x.Step}).Common)
	}
	slices.Sort(held)
	return held, tell
}

func active(customer, item string, until time.Time) map[string]any {
	return map[string]any{"customer": customer, "item": item, "status": "active", "currentPeriodEnd": until, "cancelAtPeriodEnd": false}
}

// A paid subscription opens its bundle for the tenant it is joined to, and
// for no other; only a Super Administrator says so (forge 88j-2).
func TestPaidOpensBundle(t *testing.T) {
	h := newShop(t)
	until := h.now.AddDate(0, 1, 0)
	h.send("sub-1", active("acme", "i-write", until)) // before the seller is chosen
	if h.offered("write", 10) {
		t.Fatal("offered with nobody selling")
	}
	for _, r := range []features.ServiceResponse{
		h.s.SetSeller(appcatalogservice.SetSellerArgs{ServiceArgs: h.as(2, 10), TenantID: 10}).Common,
		h.s.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: h.as(2, 10), Item: "x", App: "write"}).Common,
		h.s.JoinSubscription(appcatalogservice.JoinSubscriptionArgs{ServiceArgs: h.as(2, 10), Subscription: "sub-1", TenantID: 10}).Common,
		h.s.Sales(appcatalogservice.SalesArgs{ServiceArgs: h.as(2, 10)}).Common,
		h.s.Subscribed(appcatalogservice.SubscribedArgs{ServiceArgs: h.as(1, 5), SellerID: 5, Subscription: "mine", Seq: 99}).Common,
		h.s.Told(appcatalogservice.ToldArgs{ServiceArgs: h.as(1, 5), SellerID: 5, Subscription: "sub-1"}).Common,
		h.s.Holds(appcatalogservice.HoldsArgs{ServiceArgs: h.as(1, 5)}).Common,
	} {
		if r.Code != 403 {
			t.Errorf("allowed: %+v", r)
		}
	}
	h.sells()
	if h.offered("write", 10) {
		t.Fatal("offered before it is joined to a tenant")
	}
	h.join("sub-1", 10)
	if !h.offered("write", 10) || !h.offered("docs", 10) || !h.offered("words", 10) || h.offered("till", 10) || h.offered("write", 11) {
		t.Fatal("the bundle is not open for tenant 10 alone")
	}

	// another tenant's Billing opens nothing, whatever it says it was paid
	e := h.event("sub-x", active("acme", "i-sell", until))
	e.SellerID = 11
	h.ok(h.s.Subscribed(e).Common)
	if h.offered("till", 10) || h.offered("till", 11) {
		t.Fatal("a tenant that sells nothing opened a bundle")
	}
	// the same customer's next one is for the same tenant
	h.send("sub-2", active("acme", "i-sell", until))
	if !h.offered("till", 10) {
		t.Error("the customer's second subscription waits to be joined")
	}

	list := h.s.List(appcatalogservice.ListArgs{ServiceArgs: h.as(2, 10), TenantID: 10})
	h.ok(list.Common)
	for _, it := range list.Apps {
		if it.App == "write" && (it.ByHand || it.Paid == nil || it.Paid.Standing != catalog.StandingPaid || !it.Paid.Until.Equal(until)) {
			t.Errorf("write is listed as %+v", it.Paid)
		}
	}
	sales := h.s.Sales(appcatalogservice.SalesArgs{ServiceArgs: h.as(1, 5)})
	h.ok(sales.Common)
	if sales.Seller != 5 || len(sales.Subscriptions) != 2 || sales.Subscriptions[0].TenantID != 10 {
		t.Errorf("sales: %+v", sales)
	}
	h.ok(h.s.SetSeller(appcatalogservice.SetSellerArgs{ServiceArgs: h.as(1, 5)}).Common)
	if h.offered("write", 10) {
		t.Error("still offered with nobody selling")
	}
}

// Events that come twice, late or to two processes at once make one
// entitlement that says what the last one said.
func TestSubscribedOnce(t *testing.T) {
	h := newShop(t)
	h.sells()
	first := h.event("sub-1", active("acme", "i-write", h.now.AddDate(0, 1, 0)))
	ended := h.event("sub-1", map[string]any{"status": "canceled"})
	paid := h.event("sub-1", map[string]any{"status": "active"})
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			for _, e := range []appcatalogservice.SubscribedArgs{first, first, ended, paid, ended, first} {
				if r := h.s.Subscribed(e); r.Common.Code >= 300 {
					t.Errorf("%+v", r.Common)
				}
			}
		})
	}
	wg.Wait()
	h.join("sub-1", 10)
	sales := h.s.Sales(appcatalogservice.SalesArgs{ServiceArgs: h.as(1, 5)})
	if len(sales.Subscriptions) != 1 || sales.Subscriptions[0].Status != "active" || !h.offered("words", 10) {
		t.Errorf("subscriptions: %+v", sales.Subscriptions)
	}
}

// When it stops, a tenant is told, has days of grace, then holds what only
// that subscription included, until it is paid again (forge 88j-3).
func TestStopping(t *testing.T) {
	h := newShop(t)
	h.sells()
	h.send("sub-1", active("acme", "i-write", h.now.AddDate(0, 1, 0)))
	h.join("sub-1", 10)
	if held, tell := h.holds(); held != nil || tell != nil {
		t.Fatalf("held %v, told %v while paid", held, tell)
	}
	// ending at the period's end is still paid
	h.send("sub-1", map[string]any{"cancelAtPeriodEnd": true})
	if held, tell := h.holds(); held != nil || tell != nil || !h.offered("write", 10) {
		t.Fatalf("held %v, told %v before it ended", held, tell)
	}
	steps := func(want ...string) {
		t.Helper()
		if _, tell := h.holds(); !slices.Equal(tell, want) {
			t.Errorf("%s: told %v, want %v", h.now.Format(time.DateOnly), tell, want)
		}
		if _, tell := h.holds(); tell != nil {
			t.Errorf("told again: %v", tell)
		}
	}
	h.send("sub-1", map[string]any{"status": "pastDue"})
	steps("sub-1:" + catalog.TellGrace)
	stands := h.s.Standing(appcatalogservice.StandingArgs{ServiceArgs: h.as(3, 10), TenantID: 10})
	h.ok(stands.Common)
	if len(stands.Stopped) != 1 || stands.MayPay || stands.Stopped[0].Paid.Standing != catalog.StandingGrace || !slices.Equal(stands.Stopped[0].Apps, []string{"docs", "words", "write"}) {
		t.Errorf("standing: %+v", stands)
	}
	h.now = h.now.Add(catalog.Grace - catalog.SoonBefore + time.Hour)
	steps("sub-1:" + catalog.TellSoon)
	if held, _ := h.holds(); held != nil || !h.offered("write", 10) {
		t.Fatalf("held in its days of grace: %v", held)
	}
	h.now = h.now.Add(catalog.SoonBefore)
	steps("sub-1:" + catalog.TellEnded)
	if held, _ := h.holds(); !slices.Equal(held, []string{"docs", "words", "write"}) || h.offered("write", 10) {
		t.Fatalf("held after its days of grace: %v", held)
	}
	pay := h.s.PayLink(appcatalogservice.PayLinkArgs{ServiceArgs: h.as(2, 10), TenantID: 10, Subscription: "sub-1"})
	h.ok(pay.Common)
	if pay.URL != "portal:sub-1" {
		t.Errorf("pay at %q", pay.URL)
	}
	if r := h.s.PayLink(appcatalogservice.PayLinkArgs{ServiceArgs: h.as(3, 10), TenantID: 10, Subscription: "sub-1"}); r.Common.Code != 403 {
		t.Errorf("a viewer pays: %+v", r)
	}

	// another live subscription, a person's offer or a payment lifts it
	h.send("sub-2", active("acme", "i-sell", h.now.AddDate(0, 1, 0)))
	if held, _ := h.holds(); !slices.Equal(held, []string{"words", "write"}) {
		t.Errorf("with the other bundle: %v", held)
	}
	h.ok(h.s.OfferTenant(appcatalogservice.OfferTenantArgs{ServiceArgs: h.as(1, 10), App: "words", TenantID: 10, Offered: true}).Common)
	if held, _ := h.holds(); !slices.Equal(held, []string{"write"}) || !h.offered("words", 10) {
		t.Errorf("with a person's offer: %v", held)
	}
	h.send("sub-1", map[string]any{"status": "active"})
	if held, tell := h.holds(); held != nil || tell != nil || !h.offered("write", 10) {
		t.Errorf("paid again: held %v, told %v", held, tell)
	}
	// one that ended for good is begun anew
	h.send("sub-1", map[string]any{"status": "canceled"})
	pay = h.s.PayLink(appcatalogservice.PayLinkArgs{ServiceArgs: h.as(2, 10), TenantID: 10, Subscription: "sub-1"})
	if pay.URL != "new:acme:i-write" {
		t.Errorf("begun anew at %q (%+v)", pay.URL, pay.Common)
	}
	if !h.offered("words", 10) {
		t.Error("a person's offer ended with the subscription")
	}
}

// Includes answers for an app several bundles hold, by whichever gives it.
func TestIncludes(t *testing.T) {
	h := newShop(t)
	h.sells()
	by := func(app string, tenant uint64) string {
		t.Helper()
		r := h.s.Includes(appcatalogservice.IncludesArgs{ServiceArgs: h.server(), App: app, TenantID: tenant})
		h.ok(r.Common)
		if r.Included != (r.By != "") {
			t.Errorf("%s: %+v", app, r)
		}
		return r.By
	}
	if by("docs", 10) != "" || by("words", 10) != "" {
		t.Fatal("included before anything was paid")
	}
	h.send("sub-1", active("acme", "i-write", h.now.AddDate(0, 1, 0)))
	h.send("sub-2", active("acme", "i-sell", h.now.AddDate(0, 1, 0)))
	h.join("sub-1", 10)
	if by("docs", 10) != appcatalogservice.BySubscription || by("words", 10) != appcatalogservice.BySubscription || by("docs", 11) != "" {
		t.Error("not included by the subscriptions")
	}
	h.send("sub-1", map[string]any{"status": "canceled"})
	h.now = h.now.Add(catalog.Grace)
	if by("docs", 10) != appcatalogservice.BySubscription || by("words", 10) != "" {
		t.Errorf("one ended: docs %q, words %q", by("docs", 10), by("words", 10))
	}
	h.ok(h.s.OfferTenant(appcatalogservice.OfferTenantArgs{ServiceArgs: h.as(1, 10), App: "write", TenantID: 10, Offered: true}).Common)
	if by("words", 10) != appcatalogservice.ByOffer {
		t.Error("a person's offer of the bundle does not include its app")
	}
}
