package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/payments"
	"gorm.io/gorm"
)

// home is a shop that sells the Personal plan by the month, with a personal
// tenant of user 21's with 22 and 23 in it, and a Stripe that remembers.
type home struct {
	*shop
	db       *gorm.DB
	id       uint64
	sessions map[string]*payments.Session
	subs     map[string]*payments.Subscription
	quantity map[string]int64 // by session, then subscription
	calls    []string         // what was done, with its key
	changed  []string         // what Billing was asked to change
	mail     map[uint64][]string
	down     bool
	noMail   bool
	ended    []uint64
}

const plan = "i-mine"

func newHome(t *testing.T) *home {
	t.Helper()
	h := &home{shop: newShop(t), sessions: map[string]*payments.Session{}, subs: map[string]*payments.Subscription{}, quantity: map[string]int64{}, mail: map[uint64][]string{}}
	s := h.s.(*service)
	h.db = s.db
	identity.SetPersonalOn(func(context.Context) bool { return true })
	identity.SetPaysPersonal(func(tx *gorm.DB, user uint64) (bool, error) { return PersonalPays(tx, user, h.now) })
	t.Cleanup(func() { identity.SetPersonalOn(nil); identity.SetPaysPersonal(nil) })
	d := s.deps()
	d.TenantMade = func(context.Context, uint64) (time.Time, error) { return h.now, nil }
	d.Tenant = func(context.Context, uint64) (bool, error) { return true, nil }
	d.Base = func() string { return "https://axiom.test" }
	d.Selling = func(context.Context, uint64) (appcatalogservice.Shop, error) {
		return appcatalogservice.Shop{Currency: "usd", Manages: true, Bills: map[string]appcatalogservice.Bill{}, Items: []appcatalogservice.SaleItem{{Item: plan, Name: "Personal", Interval: "month", Rate: "5.00"}}}, nil
	}
	d.Billing = h.billing
	d.Till = Till{Stripe: h.stripe}
	d.Tell = func(_ context.Context, users []uint64, subject, _ string) {
		for _, u := range users {
			h.mail[u] = append(h.mail[u], subject)
		}
	}
	d.Reach = func(_ context.Context, users []uint64, subject, _ string) int {
		if h.noMail {
			return 0
		}
		for _, u := range users {
			h.mail[u] = append(h.mail[u], subject)
		}
		return len(users)
	}
	d.End = func(_ context.Context, tenant uint64) error {
		h.ended = append(h.ended, tenant)
		return h.db.Delete(&identity.Tenant{}, tenant).Error
	}
	s.deps = func() Deps { return d }
	h.ok(h.s.SetSeller(appcatalogservice.SetSellerArgs{ServiceArgs: h.as(1, 5), TenantID: 5}).Common)
	h.ok(h.s.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: h.as(1, 5), Item: plan, Plan: true}).Common)
	for id := uint64(21); id <= 25; id++ {
		u := identity.User{Username: fmt.Sprint("u", id), DisplayName: fmt.Sprint("U", id), PasswordHash: "x"}
		u.ID = id
		h.make(&u)
		h.make(&identity.PrivateAddress{UserID: id, Address: fmt.Sprintf("u%d@home.test", id)})
	}
	home := identity.Tenant{Name: "Home", Kind: identity.TenantPersonal, PersonalOf: 21}
	h.make(&home)
	h.id = home.ID
	for id := uint64(21); id <= 23; id++ {
		h.joins(h.id, id)
	}
	return h
}

func (h *home) make(x any) {
	h.t.Helper()
	if err := h.db.Create(x).Error; err != nil {
		h.t.Fatal(err)
	}
}

func (h *home) joins(tenant, user uint64) {
	h.t.Helper()
	if err := identity.Agreed(h.db).Create(&identity.Membership{TenantID: tenant, UserID: user, Kind: identity.KindMember}).Error; err != nil {
		h.t.Fatal(err)
	}
}

func (h *home) billing(_ context.Context, _ uint64, graph string, in map[string]any) (map[string]any, error) {
	if h.down {
		return nil, fmt.Errorf("Billing is down")
	}
	if graph == "fn-billing-signUpCustomer" {
		return map[string]any{"customer": "c-" + in["id"].(string), "shop": map[string]any{"connection": "stripe1", "currency": "usd", "prices": []any{map[string]any{"item": plan, "price": "price1", "rate": "5.00", "interval": "month"}}}}, nil
	}
	id := in["subscription"].(string)
	if n := in["quantity"].(int); n > 0 {
		h.quantity[id] = int64(n)
	}
	if e := in["ends"].(string); e != "" {
		h.subs[id].CancelAtPeriodEnd = e == "yes"
	}
	h.changed = append(h.changed, fmt.Sprintf("%s %d %s", id, in["quantity"], in["ends"]))
	return map[string]any{"changed": true}, nil
}

func (h *home) stripe(_ context.Context, _ uint64, connection, operation string, args any) (json.RawMessage, *connectors.Error) {
	raw, _ := json.Marshal(args)
	var in struct{ Key, ID, PaymentIntent string }
	_ = json.Unmarshal(raw, &in)
	if connection != "stripe1" {
		h.t.Errorf("%s on connection %q", operation, connection)
	}
	var out any
	switch operation {
	case "checkout.create":
		a := args.(payments.CheckoutArgs)
		id := fmt.Sprint("cs", len(h.sessions)+1)
		h.sessions[id] = &payments.Session{ID: id, URL: "https://stripe.test/" + id, Status: "open"}
		h.quantity[id] = a.Lines[0].Quantity
		out = h.sessions[id]
	case "checkout.get":
		out = h.sessions[in.ID]
	case "checkout.expire":
		h.sessions[in.ID].Status = "expired"
		out = h.sessions[in.ID]
	case "subscription.get":
		out = h.subs[in.ID]
	case "subscription.cancel":
		h.subs[in.ID].Status = "canceled"
		h.calls = append(h.calls, "cancel "+in.ID)
		out = h.subs[in.ID]
	case "invoice.payment":
		out = map[string]any{"payment": "pi-" + in.ID}
	case "refund.create":
		h.calls = append(h.calls, "refund "+in.PaymentIntent)
		out = payments.Refund{ID: "re"}
	default:
		h.t.Fatalf("Stripe was asked %s", operation)
	}
	raw, _ = json.Marshal(out)
	return raw, nil
}

func (h *home) press(user, tenant uint64) (string, string) {
	r := h.s.PayPersonal(appcatalogservice.PayPersonalArgs{ServiceArgs: h.as(user, 10), TenantID: tenant, Item: plan})
	return r.URL, r.Common.ErrorCode
}

// pays has the person pay on the page that is open for the address.
func (h *home) pays(url string) string {
	h.t.Helper()
	id := strings.TrimPrefix(url, "https://stripe.test/")
	c := h.sessions[id]
	if c == nil || c.Status != "open" {
		h.t.Fatalf("no page is open at %q", url)
	}
	sub := "sub-" + id
	h.subs[sub] = &payments.Subscription{ID: sub, Status: "active", Invoice: "in-" + id, CurrentPeriodEnd: h.now.AddDate(0, 1, 0).Format(time.RFC3339)}
	c.Status, c.Subscription, h.quantity[sub] = "complete", sub, h.quantity[id]
	return sub
}

// buys is a person paying in a tenant, to the end.
func (h *home) buys(user, tenant uint64) string {
	h.t.Helper()
	url, code := h.press(user, tenant)
	if code != "" {
		h.t.Fatalf("%d cannot pay: %s", user, code)
	}
	sub := h.pays(url)
	h.keep()
	return sub
}

func (h *home) keep() {
	h.t.Helper()
	h.ok(h.s.KeepPersonal(appcatalogservice.KeepPersonalArgs{ServiceArgs: h.server()}).Common)
}

func (h *home) do(user uint64, what string, from uint64) string {
	return h.s.SetPersonalBill(appcatalogservice.SetPersonalBillArgs{ServiceArgs: h.as(user, 10), TenantID: h.id, Do: what, From: from}).Common.ErrorCode
}

func (h *home) must(user uint64, what string, from uint64) {
	h.t.Helper()
	if c := h.do(user, what, from); c != "" {
		h.t.Fatalf("%d: %s: %s", user, what, c)
	}
}

func (h *home) sees(user uint64) appcatalogservice.PersonalPlansResponse {
	h.t.Helper()
	r := h.s.PersonalPlans(appcatalogservice.PersonalPlansArgs{ServiceArgs: h.as(user, 10)})
	h.ok(r.Common)
	return r
}

func (h *home) by(user uint64) string {
	h.t.Helper()
	r := h.sees(user)
	if len(r.Tenants) != 1 {
		h.t.Fatalf("%d is in %d", user, len(r.Tenants))
	}
	return r.Tenants[0].By
}

// goes on is the event of Stripe's about a subscription, as it is now.
func (h *home) event(sub, status string, until time.Time) {
	h.t.Helper()
	x := h.subs[sub]
	x.Status = status
	h.send(sub, map[string]any{"customer": "c", "item": plan, "status": status, "currentPeriodEnd": until, "cancelAtPeriodEnd": x.CancelAtPeriodEnd, "quantity": h.quantity[sub]})
}

func (h *home) is(what string, got, want any) {
	h.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		h.t.Errorf("%s: %v, not %v", what, got, want)
	}
}

func (h *home) sponsor(user uint64) uint64 {
	h.t.Helper()
	t := identity.Tenant{Name: "Work", Sponsors: true}
	h.make(&t)
	h.joins(t.ID, user)
	return t.ID
}

// Paying for oneself is joined once, whoever asks first and however often,
// and covers the tenant (forge 79b-3).
func TestPersonalPaidOnce(t *testing.T) {
	h := newHome(t)
	covered := func() bool {
		ok, err := identity.PersonalCovered(h.db, h.id)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	h.is("before", covered(), false)
	url, code := h.press(21, h.id)
	h.is("the page", code, "")
	if again, _ := h.press(21, h.id); again != url {
		t.Errorf("a second press opened %q beside %q", again, url)
	}
	h.is("nothing is paid", h.sees(21).Tenants[0].Finishing, false)
	sub := h.pays(url)
	for range 3 {
		h.sees(21)
		h.keep()
	}
	var n int64
	h.db.Model(&catalog.Entitlement{}).Where("tenant_id = ? AND user_id = 21", h.id).Count(&n)
	h.is("joined", n, 1)
	h.is("covered", covered(), true)
	h.is("who pays", h.by(21), "self")
	h.is("the other is not paid for", h.by(22), "")
	h.event(sub, "active", h.now.AddDate(0, 1, 0))
	if _, code := h.press(21, h.id); code != "paid_already" {
		t.Errorf("paid twice: %q", code)
	}
	if _, code := h.press(24, h.id); code != "tenant_not_found" {
		t.Errorf("somebody outside: %q", code)
	}
	h.is("Stripe was asked nothing more", h.calls, []string{})
}

// A page that is closed without paying, or runs out, leaves nothing.
func TestPersonalPageRunsOut(t *testing.T) {
	h := newHome(t)
	h.press(21, h.id)
	h.sessions["cs1"].Status = "expired"
	h.keep()
	url, code := h.press(21, h.id)
	h.is("a new page", url+code, "https://stripe.test/cs2")
	h.is("nobody pays", h.by(21), "")
}

// What is paid for a tenant that is gone, or that one left meanwhile, is
// canceled and paid back, once.
func TestPersonalPaidForNothing(t *testing.T) {
	for what, spoil := range map[string]func(h *home){
		"left": func(h *home) { h.db.Where("tenant_id = ? AND user_id = 22", h.id).Delete(&identity.Membership{}) },
		"gone": func(h *home) { h.db.Where("id = ?", h.id).Delete(&identity.Tenant{}) },
		"paid": func(h *home) {
			h.make(&catalog.Entitlement{SellerID: 5, Subscription: "other", Item: plan, TenantID: h.id, UserID: 22, Status: "active", PaidUntil: &h.now, Quantity: 1, Seq: 99})
		},
	} {
		t.Run(what, func(t *testing.T) {
			h := newHome(t)
			url, _ := h.press(22, h.id)
			sub := h.pays(url)
			spoil(h)
			h.keep()
			h.sees(22)
			h.keep()
			h.is("given back", h.calls, []string{"cancel " + sub, "refund pi-in-cs1"})
			h.is("told once", len(h.mail[22]), 1)
			var e catalog.Entitlement
			h.db.Where("subscription = ?", sub).Find(&e)
			h.is("nobody's", []uint64{e.TenantID, e.UserID}, []uint64{0, 0})
			h.event(sub, "canceled", h.now)
			h.db.Where("subscription = ?", sub).Find(&e)
			h.is("nobody's after Billing heard", []uint64{e.TenantID, e.UserID}, []uint64{0, 0})
		})
	}
}

// Somebody without a personal tenant pays first, and gets it made once.
func TestPersonalMadeByPaying(t *testing.T) {
	h := newHome(t)
	h.is("it is offered", h.sees(24).New, true)
	h.is("not to who has one", h.sees(21).New, false)
	h.buys(24, 0)
	h.keep()
	var all []identity.Tenant
	h.db.Where("personal_of = 24").Find(&all)
	if len(all) != 1 {
		t.Fatalf("%d were made", len(all))
	}
	if ok, _ := identity.PersonalCovered(h.db, all[0].ID); !ok {
		t.Error("it is not covered")
	}
	h.is("they own it", authz.Check(context.Background(), h.as(24, all[0].ID).Principal, "app.install", authz.Resource("tenant", all[0].ID)).Allowed, true)
	// its applications cannot be installed here: tried for an hour, and then
	// left to its Owner
	h.is("being put in place", h.sees(24).Tenants[0].Finishing, true)
	h.now = h.now.Add(2 * giveUp)
	h.keep()
	h.is("no longer", h.sees(24).Tenants[0].Finishing, false)
	if _, code := h.press(24, 0); code != "personal_exists" && code != "has_one" {
		t.Errorf("a second: %q", code)
	}
	h.sponsor(25)
	if _, code := h.press(25, 0); code != "costs_nothing" {
		t.Errorf("who has it for nothing: %q", code)
	}
}

// One bill for three, and what changes it.
func TestPersonalOneBill(t *testing.T) {
	h := newHome(t)
	h.must(21, "all", 0)
	h.is("two may not", h.do(22, "all", 0), "payer_exists")
	h.is("told", []int{len(h.mail[22]), len(h.mail[23])}, []int{1, 1})
	h.is("no other's offer", h.do(22, "yes", 23), "offer_over")
	h.must(22, "yes", 21)
	h.is("it waits", h.by(22), "waits")
	sub := h.buys(21, h.id)
	h.is("two on the bill", h.quantity[sub], 2)
	h.is("paid for", h.by(22), "other")
	if _, code := h.press(22, h.id); code != "paid_for" {
		t.Errorf("paid twice: %q", code)
	}
	h.must(23, "yes", 21)
	h.is("three", h.quantity[sub], 3)

	// a business pays for one of them: one less, and nobody hears why
	before := len(h.mail[21])
	h.sponsor(23)
	h.keep()
	h.keep()
	h.is("two again", h.quantity[sub], 2)
	h.is("told once", h.mail[21][before:], []string{"What you pay for in Home changed"})
	raw, _ := json.Marshal(h.sees(21))
	if strings.Contains(string(raw), "lsewhere") {
		t.Errorf("the payer is shown why: %s", raw)
	}
	h.is("they know", h.by(23), "elsewhere")

	// who leaves is on it no longer
	h.db.Where("tenant_id = ? AND user_id = 22", h.id).Delete(&identity.Membership{})
	h.keep()
	h.is("one", h.quantity[sub], 1)
	h.is("nothing ended", h.subs[sub].CancelAtPeriodEnd, false)
}

// Three bills become one and three again; nobody pays twice for a day, or is
// left without one.
func TestPersonalBillsBecomeOne(t *testing.T) {
	h := newHome(t)
	until := h.now.AddDate(0, 1, 0)
	a, b := h.buys(21, h.id), h.buys(22, h.id)
	h.event(a, "active", until)
	h.event(b, "active", until)
	h.must(21, "all", 0)
	h.must(22, "yes", 21)
	h.is("their own ends", h.subs[b].CancelAtPeriodEnd, true)
	h.is("and is not billed before", h.quantity[a], 1)
	h.is("their days", h.by(22), "self")
	h.now = until.Add(time.Hour)
	h.event(a, "active", until.AddDate(0, 1, 0))
	h.event(b, "canceled", until)
	h.keep()
	h.is("then on the one bill", h.quantity[a], 2)
	h.is("paid for", h.by(22), "other")

	// back again
	h.must(22, "no", 21)
	h.is("one", h.quantity[a], 1)
	c := h.buys(22, h.id)
	h.is("each their own", []int64{h.quantity[a], h.quantity[c]}, []int64{1, 1})
	h.is("self", h.by(22), "self")
}

// The payer stops: their days are kept, the others hear until when, and pay
// themselves then.
func TestPersonalPayerStops(t *testing.T) {
	h := newHome(t)
	h.must(21, "all", 0)
	h.must(22, "yes", 21)
	sub := h.buys(21, h.id)
	until := h.now.AddDate(0, 1, 0)
	h.event(sub, "active", until)
	before := len(h.mail[22])
	h.must(21, "stop", 0)
	h.keep()
	h.is("it ends", h.subs[sub].CancelAtPeriodEnd, true)
	h.is("told", len(h.mail[22])-before, 1)
	h.is("still paid for", h.by(22), "other")
	h.is("a late yes", h.do(23, "yes", 21), "offer_over")
	h.must(21, "keep", 0)
	h.is("it goes on", h.subs[sub].CancelAtPeriodEnd, false)
	h.must(21, "stop", 0)
	h.now = until.Add(time.Hour)
	h.event(sub, "canceled", until)
	h.keep()
	h.is("the offer is over", h.sees(22).Tenants[0].Payer == nil, true)
	// nobody begins what another paid for again, on that one's card
	again := h.s.Again(appcatalogservice.AgainArgs{ServiceArgs: features.ServiceArgs{Ctx: t.Context(), Principal: features.ServicePrincipal(h.id)}, TenantID: h.id, Subscription: sub})
	h.is("again", again.Common.ErrorCode, "subscription_not_found")

	h.buys(22, h.id)
	h.is("self", h.by(22), "self")
	// and another may take the bill over
	h.must(22, "all", 0)
}

// A plan nobody needs ends by itself, and goes on when it is needed; an end
// of the person's own stands. One of three whose card fails loses only their
// own.
func TestPersonalUnneeded(t *testing.T) {
	h := newHome(t)
	a, b := h.buys(21, h.id), h.buys(22, h.id)
	until := h.now.AddDate(0, 1, 0)
	work := h.sponsor(21)
	h.keep()
	h.is("it ends", h.subs[a].CancelAtPeriodEnd, true)
	h.is("they see why", h.sees(21).Tenants[0].Subscription.Unneeded, true)
	h.db.Where("tenant_id = ?", work).Delete(&identity.Membership{})
	h.keep()
	h.is("it goes on", h.subs[a].CancelAtPeriodEnd, false)
	h.must(21, "stop", 0)
	h.keep()
	h.is("their own end stands", h.subs[a].CancelAtPeriodEnd, true)

	n := len(h.changed)
	h.now = until.Add(time.Hour)
	h.event(b, "pastDue", until)
	h.keep()
	h.is("nothing is changed for it", len(h.changed), n)
	h.is("unpaid", h.sees(22).Tenants[0].Subscription.Unpaid, true)
	if url, code := h.press(22, h.id); url != "portal:"+b {
		t.Errorf("a failed card: %q %q", url, code)
	}
}

// Whom a business pays for may pay for the others only.
func TestPersonalSponsoredPays(t *testing.T) {
	h := newHome(t)
	h.sponsor(21)
	if _, code := h.press(21, h.id); code != "nobody_to_pay" {
		t.Errorf("for nobody: %q", code)
	}
	h.must(21, "all", 0)
	h.must(22, "yes", 21)
	sub := h.buys(21, h.id)
	h.is("one, not two", h.quantity[sub], 1)
	h.must(22, "no", 21)
	h.is("nobody is left", h.subs[sub].CancelAtPeriodEnd, true)
	h.must(23, "yes", 21)
	h.is("somebody again", h.subs[sub].CancelAtPeriodEnd, false)
	h.is("one", h.quantity[sub], 1)
}

// Two processes at once, and a Billing that is down for a while.
func TestPersonalInStep(t *testing.T) {
	h := newHome(t)
	h.must(21, "all", 0)
	sub := h.buys(21, h.id)
	h.down = true
	h.must(22, "yes", 21) // it is said, and billed later
	h.is("not yet", h.quantity[sub], 1)
	h.down = false
	h.keep()
	h.keep()
	h.is("later", h.quantity[sub], 2)
	h.is("told once", len(h.mail[21]), 1)
	h.must(21, "mine", 0)
	h.is("for themselves", h.quantity[sub], 1)
	h.is("released", h.by(22), "")
	h.is("its bills", slices.Sorted(maps.Keys(h.subs)), []string{sub})
}
