package impl

import (
	"context"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
)

// The seats a tenant's subscriptions hold, what one more costs, and adding
// it (forge 79b-1).
func TestTenantSeats(t *testing.T) {
	h := newShop(t)
	s := h.s.(*service)
	d := s.deps()
	shop := appcatalogservice.Shop{Currency: "usd", Manages: true, Bills: map[string]appcatalogservice.Bill{},
		Items: []appcatalogservice.SaleItem{{Item: "i-team", Name: "Team", Interval: "month", Rate: "18.00"}, {Item: "i-pro", Name: "Pro", Interval: "month", Rate: "149.00"}, {Item: "i-more", Name: "One more", Interval: "month", Rate: "49.00"}}}
	var asked []map[string]any
	d.Selling = func(context.Context, uint64) (appcatalogservice.Shop, error) { return shop, nil }
	d.Billing = func(_ context.Context, seller uint64, graph string, in map[string]any) (map[string]any, error) {
		in["graph"], in["seller"] = graph, seller
		asked = append(asked, in)
		return map[string]any{"changed": true, "link": map[string]any{"url": "https://pay.test/team"}}, nil
	}
	s.deps = func() Deps { return d }
	seats := func() catalog.TenantSeats {
		t.Helper()
		x, err := SeatsOf(s.db, 10, h.now)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	is := func(what string, limited bool, total, paid int) {
		t.Helper()
		if x := seats(); x != (catalog.TenantSeats{Limited: limited, Total: total, Paid: paid}) {
			t.Errorf("%s: %+v", what, x)
		}
	}
	price := func() appcatalogservice.SeatPriceResponse {
		t.Helper()
		r := h.s.SeatPrice(appcatalogservice.SeatPriceArgs{ServiceArgs: h.as(2, 10), TenantID: 10})
		h.ok(r.Common)
		return r
	}
	add := func(n int) appcatalogservice.AddSeatResponse {
		return h.s.AddSeat(appcatalogservice.AddSeatArgs{ServiceArgs: h.as(2, 10), TenantID: 10, Seats: n})
	}
	sale := func(a appcatalogservice.SetSaleArgs) string {
		a.ServiceArgs = h.as(1, 5)
		return h.s.SetSale(a).Common.ErrorCode
	}
	is("nobody sells", false, 0, 0)
	h.sells()
	until := h.now.AddDate(0, 1, 0)

	// An application's subscription is for the whole company until its item
	// says that its people are the members
	h.send("s-pro", active("acme", "i-pro", until))
	h.join("s-pro", 10)
	h.ok(h.s.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: h.as(1, 5), Item: "i-pro", App: "write", Seats: 3}).Common)
	is("three named users", false, 0, 0)
	if p := price(); p.Limited || p.Can {
		t.Errorf("a price without seats: %+v", p)
	}
	if c := add(0).Common.ErrorCode; c != "no_seats" {
		t.Errorf("a seat where none are counted: %q", c)
	}
	for what, a := range map[string]appcatalogservice.SetSaleArgs{
		"pro":  {Item: "i-pro", App: "write", Seats: 3, Members: true},
		"team": {Item: "i-team", Members: true},
		"more": {Item: "i-more", App: "write", Extra: true, Members: true},
	} {
		if c := sale(a); c != "" {
			t.Fatalf("%s: %s", what, c)
		}
	}
	if c := sale(appcatalogservice.SetSaleArgs{Item: "i-x", Members: true, Plan: true}); c != "bad_sale" {
		t.Errorf("a person's plan with seats: %q", c)
	}
	is("three members", true, 3, 3)

	// Nothing to add one to: the single seat that is sold, by a link
	p := price()
	if !p.Can || !p.Link || p.Item != "Team" || p.Rate != "18.00" || p.Seats != 3 || p.Currency != "usd" {
		t.Fatalf("the first single seat: %+v", p)
	}
	if r := add(3); r.Common.Code >= 300 || r.URL != "https://pay.test/team" || r.Seats != 3 || asked[0]["item"] != "i-team" || asked[0]["customer"] != "acme" {
		t.Fatalf("its link: %+v %v", r, asked)
	}
	// Once it is paid it is the customer's other tenant's by itself
	team := active("acme", "i-team", until)
	team["quantity"] = 2
	h.send("s-team", team)
	shop.Bills["s-team"] = appcatalogservice.Bill{Rate: "18.00", Interval: "month", Discount: "x", DiscountOff: 50, DiscountUntil: h.now.AddDate(0, 0, 20)}
	is("with two of Team", true, 5, 5)
	if p = price(); !p.Can || p.Link || p.DiscountOff != 50 || p.Seats != 5 {
		t.Fatalf("one more of Team: %+v", p)
	}
	if c := add(4).Common.ErrorCode; c != "seats_changed" {
		t.Errorf("another number than was seen: %q", c)
	}
	n := len(asked)
	if r := add(5); r.Common.Code >= 300 || r.Seats != 6 || r.URL != "" {
		t.Fatalf("a seat: %+v", r)
	}
	if in := asked[n]; len(asked) != n+1 || in["graph"] != "fn-billing-changeSubscription" || in["subscription"] != "s-team" || in["quantity"] != 3 || in["seller"] != uint64(5) {
		t.Fatalf("asked: %v", asked[n:])
	}
	if c := add(5).Common.ErrorCode; c != "seats_changed" || len(asked) != n+1 {
		t.Errorf("the same press again: %q", c)
	}
	team["quantity"] = 3
	h.send("s-team", team)
	is("after Stripe's event", true, 6, 6)

	// Only who may pay for the tenant asks
	for _, user := range []uint64{3} {
		if c := h.s.SeatPrice(appcatalogservice.SeatPriceArgs{ServiceArgs: h.as(user, 10), TenantID: 10}).Common.Code; c != 403 {
			t.Errorf("a viewer read the price: %d", c)
		}
		if c := h.s.AddSeat(appcatalogservice.AddSeatArgs{ServiceArgs: h.as(user, 10), TenantID: 10, Seats: 6}).Common.Code; c != 403 {
			t.Errorf("a viewer added a seat: %d", c)
		}
	}

	// A trial holds seats that nobody pays for
	trial := active("acme", "i-more", until)
	trial["status"] = "trialing"
	h.send("s-more", trial)
	is("with a trial", true, 7, 6)

	// Late: all as before for two weeks, and the seats are gone after
	late := active("acme", "i-team", until)
	late["status"], late["quantity"] = "pastDue", 3
	h.send("s-team", late)
	is("late", true, 7, 6)
	h.now = h.now.Add(catalog.Grace + time.Hour)
	is("stopped", true, 4, 3)
	h.send("s-more", map[string]any{"status": "canceled"})
	h.now = h.now.Add(catalog.Grace + time.Hour)
	is("the trial over", true, 3, 3)
	if p := price(); p.Can || p.Unpaid == "" || p.Why == "" {
		t.Errorf("with the bill unpaid: %+v", p)
	}
	if c := add(3).Common.ErrorCode; c != "no_seat_sold" {
		t.Errorf("a seat on an unpaid bill: %q", c)
	}
	if r := h.s.PayLink(appcatalogservice.PayLinkArgs{ServiceArgs: h.as(2, 10), TenantID: 10, Subscription: "s-team"}); r.URL != "portal:s-team" {
		t.Errorf("paying it: %+v", r)
	}
	var told bool
	for _, x := range h.s.Holds(appcatalogservice.HoldsArgs{ServiceArgs: h.server()}).Tell {
		told = told || x.Subscription == "s-team" && x.Members && x.Step == catalog.TellEnded
	}
	if !told {
		t.Error("nobody is told that the seats stopped")
	}
	h.send("s-pro", map[string]any{"status": "canceled"})
	h.now = h.now.Add(catalog.Grace + time.Hour)
	is("all ended", true, 0, 0)

	// A person's own plan is no seat, and an item said to hold none frees
	// everybody
	if err := s.db.Model(&catalog.Entitlement{}).Where("subscription = ?", "s-more").Updates(map[string]any{"stopped_at": nil, "status": "active", "user_id": 7}).Error; err != nil {
		t.Fatal(err)
	}
	is("one person's", true, 0, 0)
	for _, item := range []string{"i-pro", "i-more", "i-team"} {
		if c := sale(appcatalogservice.SetSaleArgs{Item: item}); c != "" {
			t.Fatal(c)
		}
	}
	is("no seats sold", false, 0, 0)
}
