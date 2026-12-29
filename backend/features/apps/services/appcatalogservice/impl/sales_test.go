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
	"github.com/SgtFlame/foundation/backend/features/identity"
)

// shop is a deployment where tenant 5 sells two bundles that share an app:
// Write (docs, words) and Sell (docs, till), with user 1 its Super
// Administrator and user 2 the owner of tenant 10.
type shop struct {
	t   *testing.T
	s   appcatalogservice.Service
	now time.Time
	seq uint64
	// covered are the personal tenants the Personal plan is paid for in
	covered map[uint64]bool
}

func newShop(t *testing.T) *shop {
	t.Helper()
	ctx := context.Background()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(authz.Models(), identity.Models(), catalog.Models())...); err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	apps.ContributeAccess(reg)
	identity.ContributeAccess(reg)
	catalog.ContributeAccess(reg)
	for id, needs := range map[string][]string{"base": nil, "docs": {"base"}, "words": {"docs"}, "till": nil} {
		catalog.Packages.Register(reg, catalog.Package{Descriptor: extensions.Descriptor{ID: id}, Title: id, Kind: catalog.KindApp, Requires: needs})
	}
	catalog.Packages.Register(reg, catalog.Package{Descriptor: extensions.Descriptor{ID: "write"}, Title: "Write", Kind: catalog.KindBundle, Requires: []string{"docs", "words"}})
	catalog.Packages.Register(reg, catalog.Package{Descriptor: extensions.Descriptor{ID: "sell"}, Title: "Sell", Kind: catalog.KindBundle, Requires: []string{"docs", "till"}})
	catalog.Packages.Register(reg, catalog.Package{Descriptor: extensions.Descriptor{ID: catalog.PersonalPlan}, Title: "Personal", Kind: catalog.KindBundle, Requires: []string{"docs", "till"}})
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
	h := &shop{t: t, now: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC), covered: map[uint64]bool{}}
	deps := Deps{Projections: store, Registry: reg, Policy: pol, Always: []string{"base"}, Now: func() time.Time { return h.now },
		Covered: func(_ context.Context, tenant uint64) (bool, error) { return h.covered[tenant], nil },
		Tenant:  func(_ context.Context, id uint64) (bool, error) { return id >= 5 && id < 20, nil },
		// tenants 15 on are made from the test's clock on
		TenantMade: func(_ context.Context, id uint64) (time.Time, error) {
			return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC).AddDate(0, int(id)-15, 0), nil
		},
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

// Where the Personal plan is paid for, its applications may be installed,
// are included and are not held for another subscription that stopped; once
// it is not, what a person offered stays (forge 79b-2).
func TestPersonalPlan(t *testing.T) {
	h := newShop(t)
	h.sells()
	by := func(app string) string {
		t.Helper()
		r := h.s.Includes(appcatalogservice.IncludesArgs{ServiceArgs: h.server(), App: app, TenantID: 10})
		h.ok(r.Common)
		return r.By
	}
	if h.offered("docs", 10) || by("docs") != "" {
		t.Fatal("offered before it is covered")
	}
	h.covered[10] = true
	if !h.offered(catalog.PersonalPlan, 10) || !h.offered("docs", 10) || h.offered("words", 10) || h.offered("docs", 11) {
		t.Error("the plan is not what is offered")
	}
	if by("docs") != appcatalogservice.ByPersonal || by("words") != "" {
		t.Errorf("included: docs %q, words %q", by("docs"), by("words"))
	}
	l := h.s.List(appcatalogservice.ListArgs{ServiceArgs: h.as(2, 10), TenantID: 10})
	h.ok(l.Common)
	for _, it := range l.Apps {
		if want := it.App == "docs" || it.App == "till" || it.App == catalog.PersonalPlan; it.Personal != want || it.ByHand {
			t.Errorf("listed: %+v", it)
		}
	}

	h.send("sub-1", active("ana", "i-write", h.now.AddDate(0, 1, 0)))
	h.join("sub-1", 10)
	if by("docs") != appcatalogservice.BySubscription {
		t.Errorf("paid for beside it: %q", by("docs"))
	}
	h.send("sub-1", map[string]any{"status": "canceled"})
	h.now = h.now.Add(catalog.Grace + time.Hour)
	if held, _ := h.holds(); !slices.Equal(held, []string{"words", "write"}) || by("docs") != appcatalogservice.ByPersonal {
		t.Errorf("held %v beside the plan, docs by %q", held, by("docs"))
	}
	h.ok(h.s.OfferTenant(appcatalogservice.OfferTenantArgs{ServiceArgs: h.as(1, 10), App: "till", TenantID: 10, Offered: true}).Common)
	h.covered[10] = false
	if h.offered("docs", 10) || !h.offered("till", 10) {
		t.Error("only what a person offered stays offered")
	}
}

// A subscription includes so many named users of an application; an extra
// item adds to them, and those named first keep it when it includes fewer.
func TestSeats(t *testing.T) {
	h := newShop(t)
	members := []uint64{2, 3, 4, 6, 7}
	s := h.s.(*service)
	d := s.deps()
	d.Member = func(_ context.Context, tenant, user uint64) (bool, error) {
		return tenant == 10 && slices.Contains(members, user), nil
	}
	s.deps = func() Deps { return d }
	authz.ResourceTypes.Register(d.Registry, authz.ResourceType{Descriptor: extensions.Descriptor{ID: "novel"}, Parent: "tenant",
		Actions: []authz.Action{{Name: "write", Class: authz.ClassWrite, Seat: "words"}}})
	name := func(by, user uint64, given bool) features.ServiceResponse {
		return h.s.SetSeat(appcatalogservice.SetSeatArgs{ServiceArgs: h.as(by, 10), App: "words", TenantID: 10, UserID: user, Given: given}).Common
	}
	seated := func() []uint64 {
		t.Helper()
		r := h.s.Holds(appcatalogservice.HoldsArgs{ServiceArgs: h.server()})
		h.ok(r.Common)
		if len(r.Seats) == 0 {
			return nil
		}
		if len(r.Seats) != 1 || r.Seats[0].App != "words" || r.Seats[0].TenantID != 10 {
			t.Fatalf("seats %+v", r.Seats)
		}
		return r.Seats[0].Users
	}
	item := func() appcatalogservice.Seats {
		t.Helper()
		r := h.s.List(appcatalogservice.ListArgs{ServiceArgs: h.as(2, 10), TenantID: 10})
		h.ok(r.Common)
		var out *appcatalogservice.Seats
		for _, it := range r.Apps {
			if (it.Seats != nil) != (it.App == "words") {
				t.Errorf("%s has seats %v", it.App, it.Seats)
			}
			if it.App == "words" {
				out = it.Seats
			}
		}
		return *out
	}
	if r := h.s.Offers(appcatalogservice.OffersArgs{ServiceArgs: h.as(1, 5)}); r.Common.Code >= 300 || slices.ContainsFunc(r.Apps, func(a appcatalogservice.OfferItem) bool {
		return a.Named != (a.App == "words" || a.App == "write")
	}) {
		t.Errorf("which are only for named people: %+v", r.Apps)
	}
	h.sells()
	sale := func(item, app string, seats int, extra bool) {
		t.Helper()
		h.ok(h.s.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: h.as(1, 5), Item: item, App: app, Seats: seats, Extra: extra}).Common)
	}
	sale("i-write", "write", 2, false)
	sale("i-more", "write", 9, true)
	until := h.now.AddDate(0, 1, 0)
	h.send("sub-1", active("acme", "i-write", until))
	h.join("sub-1", 10)

	if r := name(3, 3, true); r.Code != 403 {
		t.Errorf("a viewer named somebody: %+v", r)
	}
	if r := name(2, 9, true); r.ErrorCode != "not_a_member" {
		t.Errorf("a stranger was named: %+v", r)
	}
	if r := h.s.SetSeat(appcatalogservice.SetSeatArgs{ServiceArgs: h.as(2, 10), App: "docs", TenantID: 10, UserID: 3, Given: true}).Common; r.ErrorCode != "no_seats" {
		t.Errorf("a user was named for an app everyone may use: %+v", r)
	}
	h.ok(name(2, 3, true))
	h.ok(name(2, 3, true)) // twice is once
	h.ok(name(2, 2, true))
	if r := name(2, 4, true); r.ErrorCode != "no_seat_left" {
		t.Errorf("a third was named of two: %+v", r)
	}
	if got := item(); got.Limit != 2 || len(got.Users) != 2 || got.Users[0] != (appcatalogservice.SeatUser{UserID: 3, Covered: true}) {
		t.Errorf("listed %+v", got)
	}

	// Two more, by the item that only adds people; it opens nothing alone
	extra := active("acme", "i-more", until)
	extra["quantity"] = 2
	h.send("sub-2", extra)
	h.ok(name(2, 4, true))
	h.ok(name(2, 6, true))
	if r := name(2, 7, true); r.ErrorCode != "no_seat_left" {
		t.Errorf("a fifth was named of four: %+v", r)
	}
	if got := seated(); !slices.Equal(got, []uint64{3, 2, 4, 6}) {
		t.Errorf("seated %v", got)
	}
	h.join("sub-2", 11)
	if h.offered("write", 11) {
		t.Error("the item that adds people opened the bundle")
	}
	h.join("sub-2", 10)

	// Fewer again: those named first keep it, and one who left makes room
	extra["quantity"] = 1
	h.send("sub-2", extra)
	if got := seated(); !slices.Equal(got, []uint64{3, 2, 4}) {
		t.Errorf("seated of three %v", got)
	}
	if got := item(); got.Limit != 3 || len(got.Users) != 4 || got.Users[3].Covered {
		t.Errorf("listed %+v", got)
	}
	members = []uint64{2, 4, 6, 7}
	if got := seated(); !slices.Equal(got, []uint64{2, 4, 6}) {
		t.Errorf("seated once one left %v", got)
	}
	h.ok(name(2, 2, false))
	if got := seated(); !slices.Equal(got, []uint64{4, 6}) {
		t.Errorf("seated once one was taken off %v", got)
	}

	// Offered by a person, there is no limit
	h.ok(h.s.OfferTenant(appcatalogservice.OfferTenantArgs{ServiceArgs: h.as(1, 5), App: "write", TenantID: 10, Offered: true}).Common)
	for _, u := range []uint64{2, 7} {
		h.ok(name(2, u, true))
	}
	if got := item(); got.Limit != 0 || len(got.Users) != 4 {
		t.Errorf("offered by hand: %+v", got)
	}

	// Installing it names whoever does, while nobody is
	if err := s.db.Where("1 = 1").Delete(&catalog.Seat{}).Error; err != nil {
		t.Fatal(err)
	}
	s.firstSeat(h.as(2, 10), 10, "words")
	s.firstSeat(h.as(4, 10), 10, "words")
	s.firstSeat(h.as(2, 10), 10, "docs")
	if got := seated(); !slices.Equal(got, []uint64{2}) {
		t.Errorf("seated after installing %v", got)
	}
}
