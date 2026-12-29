package impl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/payments"
)

// changer is a Stripe with tenant 10's subscription s1 to Write, 12.00 a
// month, and its plan s2 beside it; Sell costs 39.00 a month and either a
// year's ten.
type changer struct {
	*shop
	sub     payments.Subscription
	due     int64
	no      map[string]*connectors.Error // by operation
	calls   []map[string]any
	ended   []string
	left    []string
	discs   []appcatalogservice.Discount
	bill    appcatalogservice.Bill
	missing bool // the event of a change does not come
}

func newChanger(t *testing.T, status string) *changer {
	h := &changer{shop: newShop(t), due: 1523, no: map[string]*connectors.Error{}, bill: appcatalogservice.Bill{Rate: "12.00", Interval: "month"}}
	was := SettleFor
	SettleFor = 0
	t.Cleanup(func() { SettleFor = was })
	s := h.s.(*service)
	d := s.deps()
	items := []appcatalogservice.SaleItem{}
	for _, x := range [][3]string{{"i-write", "12.00", "month"}, {"i-write-y", "120.00", "year"}, {"i-sell", "39.00", "month"}, {"i-sell-y", "390.00", "year"}, {"i-me", "5.00", "month"}, {"i-more", "7.00", "month"}} {
		items = append(items, appcatalogservice.SaleItem{Item: x[0], Name: x[0], Rate: x[1], Interval: x[2]})
	}
	d.Selling = func(context.Context, uint64) (appcatalogservice.Shop, error) {
		return appcatalogservice.Shop{Currency: "usd", Manages: true, Items: items, Discounts: h.discs, Bills: map[string]appcatalogservice.Bill{"s1": h.bill, "s2": {Rate: "5.00", Interval: "month"}, "s3": {Rate: "7.00", Interval: "month"}}}, nil
	}
	d.Till = Till{Stripe: h.call, Prices: func(_ context.Context, items []appcatalogservice.SaleItem) (string, map[string]string, error) {
		out := map[string]string{}
		for _, it := range items {
			out[it.Item] = "price-" + it.Item
		}
		return "c1", out, nil
	}, Connection: func(_ context.Context, item string) (string, error) {
		if item == "" { // Billing refuses to be asked about nothing
			return "", errors.New("nothing was chosen")
		}
		return "c1", nil
	}}
	d.Billing = func(_ context.Context, _ uint64, _ string, in map[string]any) (map[string]any, error) {
		h.ended = append(h.ended, fmt.Sprint(in["subscription"], " ", in["ends"]))
		h.send(in["subscription"].(string), map[string]any{"cancelAtPeriodEnd": in["ends"] == "yes"})
		return map[string]any{"changed": true}, nil
	}
	d.Left = func(_ context.Context, tenant uint64, reason, text string) error {
		h.left = append(h.left, reason+text)
		return nil
	}
	s.deps = func() Deps { return d }
	h.sells()
	for _, a := range []appcatalogservice.SetSaleArgs{{Item: "i-write", App: "write", SignUp: true, Trial: true}, {Item: "i-write-y", App: "write", SignUp: true}, {Item: "i-sell", App: "sell", SignUp: true},
		{Item: "i-sell-y", App: "sell", SignUp: true}, {Item: "i-me", Plan: true, SignUp: true}, {Item: "i-more", App: "write", Extra: true}} {
		a.ServiceArgs = h.as(1, 5)
		h.ok(h.s.SetSale(a).Common)
	}
	until := h.now.AddDate(0, 0, 20)
	h.sub = payments.Subscription{ID: "s1", Status: status, Customer: "cus_9", PaymentMethod: "pm_1", Card: &payments.Card{Brand: "visa", Last4: "4242"}, Items: []payments.Item{{Price: "price-i-write", Quantity: 1}}, Metadata: map[string]string{"item": "i-write"}}
	for sub, item := range map[string]string{"s1": "i-write", "s2": "i-me"} {
		v := active("acme", item, until)
		v["status"] = status
		h.send(sub, v)
		h.join(sub, 10)
	}
	return h
}

func (h *changer) call(_ context.Context, seller uint64, connection, op string, args any) (json.RawMessage, *connectors.Error) {
	in, _ := args.(map[string]any)
	if op != "subscription.get" {
		h.calls = append(h.calls, map[string]any{"op": op, "in": in})
	}
	if e := h.no[op]; e != nil {
		return nil, e
	}
	switch op {
	case "subscription.preview":
		raw, _ := json.Marshal(payments.Preview{AmountDue: h.due, Currency: "usd"})
		return raw, nil
	case "subscription.update":
		h.sub.Items[0].Price = in["price"].(string)
		h.sub.Metadata["item"] = in["metadata"].(map[string]string)["item"]
		if !h.missing {
			h.send("s1", map[string]any{"item": h.sub.Metadata["item"]})
		}
	}
	raw, _ := json.Marshal(h.sub)
	return raw, nil
}

func (h *changer) preview(item string) (appcatalogservice.Change, string) {
	r := h.s.PreviewChange(appcatalogservice.PreviewChangeArgs{ServiceArgs: h.as(2, 10), TenantID: 10, Subscription: "s1", Item: item})
	return r.Change, r.Common.ErrorCode
}

func (h *changer) to(item, today, prorate string) features.ServiceResponse {
	return h.s.ChangeBundle(appcatalogservice.ChangeBundleArgs{ServiceArgs: h.as(2, 10), TenantID: 10, Subscription: "s1", Item: item, Today: today, Prorate: prorate}).Common
}

func (h *changer) stand(user uint64) appcatalogservice.StandingResponse {
	h.t.Helper()
	r := h.s.Standing(appcatalogservice.StandingArgs{ServiceArgs: h.as(user, 10), TenantID: 10})
	h.ok(r.Common)
	return r
}

func (h *changer) end(sub string, keep bool) features.ServiceResponse {
	return h.s.EndSubscription(appcatalogservice.EndSubscriptionArgs{ServiceArgs: h.as(2, 10), TenantID: 10, Subscription: sub, Keep: keep, Reason: "price"}).Common
}

// A dearer bundle begins at once for the difference that was shown, and what
// it does not hold can only be read from then on.
func TestChangeUp(t *testing.T) {
	h := newChanger(t, "active")
	r := h.s.Changes(appcatalogservice.ChangesArgs{ServiceArgs: h.as(2, 10), TenantID: 10, Subscription: "s1"})
	h.ok(r.Common)
	var got []string
	for _, b := range r.Bundles {
		got = append(got, fmt.Sprint(b.Item, b.Now))
	}
	if !slices.Equal(got, []string{"i-write-ytrue", "i-selltrue", "i-sell-ytrue"}) {
		t.Fatalf("can change to %v", got)
	}
	if r := h.s.Changes(appcatalogservice.ChangesArgs{ServiceArgs: h.as(3, 10), TenantID: 10, Subscription: "s1"}); r.Common.Code != 403 {
		t.Errorf("a viewer: %+v", r.Common)
	}
	c, e := h.preview("i-sell")
	if e != "" || !c.Now || c.Trial || c.Today != "15.23" || c.Then != (appcatalogservice.Charge{Name: "Sell", Amount: "39.00", Interval: "month"}) || !c.At.Equal(h.now.AddDate(0, 0, 20)) ||
		!slices.Equal(c.Loses, []string{"words"}) || !slices.Equal(c.Gains, []string{"till"}) || c.Discount != "" || c.Card == nil || c.Card.Last4 != "4242" {
		t.Fatalf("previewed %q %+v", e, c)
	}
	if y, _ := h.preview("i-write-y"); !y.Now || !y.At.Equal(h.now.AddDate(1, 0, 0)) || len(y.Loses)+len(y.Gains) != 0 {
		t.Errorf("a year: %+v", y)
	}
	for _, item := range []string{"i-me", "i-more", "i-none", ""} {
		if _, e := h.preview(item); e != "not_sold" {
			t.Errorf("to %q: %q", item, e)
		}
	}
	h.calls = nil
	if e := h.to("i-sell", "15.00", c.Prorate).ErrorCode; e != "offer_changed" {
		t.Errorf("for another amount: %q", e)
	}
	if e := h.to("i-sell", "15.23", h.now.Add(-2*time.Hour).Format(time.RFC3339)).ErrorCode; e != "offer_changed" {
		t.Errorf("as worked out long ago: %q", e)
	}
	agent := h.as(2, 10)
	agent.Principal = features.ServicePrincipal(10)
	if r := h.s.ChangeBundle(appcatalogservice.ChangeBundleArgs{ServiceArgs: agent, TenantID: 10, Subscription: "s1", Item: "i-sell", Today: "15.23", Prorate: c.Prorate}); r.Common.Code != 403 {
		t.Errorf("no person: %+v", r.Common)
	}
	h.no["subscription.update"] = connectors.Errorf(connectors.CodeInvalid, "Stripe refused it: Your card was declined.").NotRetryable()
	if r := h.to("i-sell", "15.23", c.Prorate); r.Code != 402 || r.ErrorCode != "card_refused" || r.Message != "Your card was declined." {
		t.Errorf("declined: %+v", r)
	}
	if x := h.of("s1"); x.Item != "i-write" {
		t.Errorf("changed all the same: %+v", x)
	}
	delete(h.no, "subscription.update")
	h.calls = nil
	h.ok(h.to("i-sell", "15.23", c.Prorate))
	in := h.calls[len(h.calls)-1]["in"].(map[string]any)
	if in["price"] != "price-i-sell" || in["prorateAt"] != c.Prorate || in["orNothing"] != true || in["quantity"] != 1 || in["removeDiscount"] != nil {
		t.Errorf("changed with %v", in)
	}
	if !h.offered("till", 10) || h.offered("words", 10) {
		t.Error("what is offered did not change")
	}
	if held, tell := h.holds(); !slices.Equal(held, []string{"words", "write"}) || tell != nil {
		t.Errorf("held %v, told %v", held, tell)
	}
	if st := h.stand(3); !slices.Equal(st.Left, []string{"words"}) || st.Has != nil {
		t.Errorf("a member sees %+v", st)
	}
	n := len(h.calls)
	if h.ok(h.to("i-sell", "15.23", c.Prorate)); len(h.calls) != n {
		t.Error("asked again it changes it again")
	}
	// back to Write, and nothing is held
	h.send("s1", map[string]any{"item": "i-write"})
	if held, _ := h.holds(); !slices.Equal(held, []string{"sell", "till"}) {
		t.Errorf("held %v after going back", held)
	}
	if st := h.stand(2); len(st.Left) != 0 {
		t.Errorf("what it never had installed is told: %v", st.Left)
	}
}

// An answer that was lost is found in Stripe, and not charged again.
func TestChangeLostAnswer(t *testing.T) {
	h := newChanger(t, "active")
	c, _ := h.preview("i-sell")
	h.missing = true
	h.ok(h.to("i-sell", "15.23", c.Prorate))
	h.calls = nil
	if h.ok(h.to("i-sell", "15.23", c.Prorate)); len(h.calls) != 0 {
		t.Errorf("asked Stripe %v", h.calls)
	}
}

// A cheaper one waits for the end of the paid period, and can be taken back.
func TestChangeDown(t *testing.T) {
	h := newChanger(t, "active")
	h.send("s1", map[string]any{"item": "i-sell-y"})
	h.bill, h.sub.Items[0].Price, h.sub.Metadata["item"] = appcatalogservice.Bill{Rate: "390.00", Interval: "year"}, "price-i-sell-y", "i-sell-y"
	for item, now := range map[string]bool{"i-sell": false, "i-write": false, "i-write-y": false} {
		if c, e := h.preview(item); e != "" || c.Now != now || c.Today != "0.00" || !c.At.Equal(h.now.AddDate(0, 0, 20)) {
			t.Errorf("a year of Sell to %s: %q %+v", item, e, c)
		}
	}
	c, _ := h.preview("i-write")
	if len(h.calls) != 0 {
		t.Fatalf("a change that charges nothing asked %v", h.calls)
	}
	h.ok(h.to("i-write", c.Today, c.Prorate))
	if len(h.calls) != 1 || h.calls[0]["op"] != "subscription.plan" {
		t.Fatalf("asked %v", h.calls)
	}
	x := h.stand(2).Has
	if len(x) != 2 || x[0].Item != "i-sell-y" || x[0].Name != "Sell" || x[1].Name != "i-me" || !x[0].Bundle || x[0].Next == nil || *x[0].Next != (appcatalogservice.Charge{Name: "Write", Amount: "12.00", Interval: "month"}) || x[0].Change || !x[0].End || x[1].End || x[1].Bundle {
		t.Fatalf("has %+v", x)
	}
	if !h.offered("till", 10) {
		t.Error("it changed at once")
	}
	if _, e := h.preview("i-sell"); e != "change_planned" {
		t.Errorf("another change meanwhile: %q", e)
	}
	// the same period told again changes nothing, and taking it back does
	h.send("s1", map[string]any{"currentPeriodEnd": h.now.AddDate(0, 0, 20)})
	if h.of("s1").Next != "i-write" {
		t.Error("forgotten")
	}
	h.ok(h.to("i-sell-y", "", ""))
	if in := h.calls[1]["in"].(map[string]any); h.calls[1]["op"] != "subscription.plan" || in["price"] != nil || h.of("s1").Next != "" {
		t.Errorf("taken back with %v: %+v", h.calls[1], h.of("s1"))
	}
	c, _ = h.preview("i-write")
	h.ok(h.to("i-write", c.Today, c.Prorate))
	h.now = h.now.AddDate(0, 0, 20)
	h.send("s1", map[string]any{"item": "i-write", "currentPeriodEnd": h.now.AddDate(0, 1, 0)})
	if x := h.of("s1"); x.Next != "" || x.Item != "i-write" {
		t.Errorf("after its day: %+v", x)
	}
	if held, _ := h.holds(); !slices.Equal(held, []string{"sell", "till"}) {
		t.Errorf("held %v", held)
	}
}

// In the free trial everything changes at once and nothing is paid.
func TestChangeTrial(t *testing.T) {
	h := newChanger(t, "trialing")
	c, e := h.preview("i-sell")
	if e != "" || !c.Now || !c.Trial || c.Today != "0.00" || !c.At.Equal(h.now.AddDate(0, 0, 20)) {
		t.Fatalf("%q %+v", e, c)
	}
	h.ok(h.to("i-sell", c.Today, c.Prorate))
	if in := h.calls[0]["in"].(map[string]any); len(h.calls) != 1 || in["prorate"] != false || in["orNothing"] != nil {
		t.Errorf("asked %v", h.calls)
	}
}

// A discount goes along only to a monthly bundle it is for.
func TestChangeDiscount(t *testing.T) {
	for _, x := range []struct {
		items       []string
		to, then    string
		drops, asks bool
	}{{nil, "i-sell", "19.50", false, false}, {[]string{"i-write"}, "i-sell", "39.00", true, true}, {nil, "i-sell-y", "390.00", true, true}} {
		h := newChanger(t, "active")
		h.discs = []appcatalogservice.Discount{{ID: "half", Items: x.items}}
		h.bill.Discount, h.bill.DiscountName, h.bill.DiscountOff = "half", "Holidays", 50
		c, _ := h.preview(x.to)
		if c.Then.Amount != x.then || (c.Discount == "Holidays") != x.drops {
			t.Errorf("%v to %s: %+v", x.items, x.to, c)
		}
		if got := h.calls[0]["in"].(map[string]any)["removeDiscount"] == true; got != x.asks {
			t.Errorf("%v to %s previewed without it: %v", x.items, x.to, got)
		}
		h.ok(h.to(x.to, c.Today, c.Prorate))
		in := h.calls[len(h.calls)-1]["in"].(map[string]any)
		_, cleared := in["metadata"].(map[string]string)["discount"]
		if (in["removeDiscount"] == true) != x.drops || cleared != x.drops {
			t.Errorf("%v to %s changed with %v", x.items, x.to, in)
		}
	}
}

// What cannot be changed says why.
func TestChangeRefused(t *testing.T) {
	h := newChanger(t, "active")
	h.no["subscription.preview"] = connectors.Errorf(connectors.CodeConflict, "planned")
	if _, e := h.preview("i-sell"); e != "change_planned" {
		t.Errorf("one planned in Stripe: %q", e)
	}
	h.no["subscription.preview"] = connectors.Errorf(connectors.CodeUnavailable, "off")
	if _, e := h.preview("i-sell"); e != "till_away" {
		t.Errorf("Stripe away: %q", e)
	}
	refused := func(want string, values map[string]any) {
		t.Helper()
		h.send("s1", values)
		if _, e := h.preview("i-sell"); e != want {
			t.Errorf("%v: %q, not %s", values, e, want)
		}
		if h.stand(2).Has[0].Change {
			t.Errorf("%v: offered all the same", values)
		}
	}
	refused("ends", map[string]any{"cancelAtPeriodEnd": true})
	refused("unpaid", map[string]any{"cancelAtPeriodEnd": false, "status": "pastDue"})
	h.send("s3", active("acme", "i-more", h.now.AddDate(0, 0, 20)))
	h.join("s3", 10)
	refused("has_extra", map[string]any{"status": "active"})
	if r := h.s.Changes(appcatalogservice.ChangesArgs{ServiceArgs: h.as(2, 10), TenantID: 10, Subscription: "s2"}); r.Common.ErrorCode != "no_bundle" {
		t.Errorf("a plan: %+v", r.Common)
	}
}

// The last bundle takes along what is paid beside it, and brings it back.
func TestEndSubscription(t *testing.T) {
	h := newChanger(t, "active")
	if e := h.end("s2", false).ErrorCode; e != "beside_bundle" {
		t.Errorf("the plan alone: %q", e)
	}
	if r := h.s.EndSubscription(appcatalogservice.EndSubscriptionArgs{ServiceArgs: h.as(3, 10), TenantID: 10, Subscription: "s1"}); r.Common.Code != 403 {
		t.Errorf("a viewer: %+v", r.Common)
	}
	c, _ := h.preview("i-sell")
	h.ok(h.end("s1", false))
	if !slices.Equal(h.ended, []string{"s1 yes", "s2 yes"}) || !slices.Equal(h.left, []string{"price"}) {
		t.Fatalf("ended %v, %v", h.ended, h.left)
	}
	if e := h.to("i-sell", c.Today, c.Prorate).ErrorCode; e != "ends" {
		t.Errorf("changed once canceled: %q", e)
	}
	h.ended = nil
	h.ok(h.end("s1", true))
	if !slices.Equal(h.ended, []string{"s1 no", "s2 no"}) || len(h.left) != 1 {
		t.Fatalf("kept %v", h.ended)
	}
	// with another bundle that goes on, only this one ends
	h.send("s4", active("acme", "i-sell", h.now.AddDate(0, 0, 20)))
	h.join("s4", 10)
	h.ended = nil
	h.ok(h.end("s1", false))
	if !slices.Equal(h.ended, []string{"s1 yes"}) {
		t.Errorf("one of two ended %v", h.ended)
	}
}

// Going back to what it had before is told as opening what is held.
func TestChangeBackOpens(t *testing.T) {
	h := newChanger(t, "trialing")
	h.send("s1", map[string]any{"item": "i-sell"})
	h.sub.Items[0].Price, h.sub.Metadata["item"] = "price-i-sell", "i-sell"
	if c, e := h.preview("i-write"); e != "" || !slices.Equal(c.Gains, []string{"words"}) {
		t.Errorf("%q %+v", e, c)
	}
}

// In a personal tenant each person's plan is theirs: it does not stand with
// what the tenant subscribes to, and does not end with it.
func TestPersonalPlansAreTheirOwn(t *testing.T) {
	h := newChanger(t, "active")
	gdb := h.s.(*service).db
	if err := errors.Join(gdb.Model(&catalog.Entitlement{}).Where("subscription = ?", "s2").Update("user_id", 2).Error,
		gdb.Save(&identity.Tenant{Model: db.Model{ID: 10}, Name: "Home", Kind: identity.TenantPersonal, PersonalOf: 2}).Error); err != nil {
		t.Fatal(err)
	}
	if has := h.stand(2).Has; len(has) != 1 || has[0].Subscription != "s1" {
		t.Fatal(has)
	}
	if r := h.end("s2", false); r.ErrorCode != "subscription_not_found" {
		t.Fatal(r)
	}
	h.ok(h.end("s1", false))
	if !slices.Equal(h.ended, []string{"s1 yes"}) {
		t.Fatal(h.ended)
	}
}
