package impl

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/payments"
)

// till is a Stripe that starts one subscription for a key.
type till struct {
	sync.Mutex
	card    string
	made    map[string]payments.NewSubscription
	keys    []string // of every try to start one
	refuses map[string]*connectors.Error
}

func (b *till) call(_ context.Context, seller uint64, connection, op string, args any) (json.RawMessage, *connectors.Error) {
	b.Lock()
	defer b.Unlock()
	if seller != 5 || connection != "c1" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "of %d %s", seller, connection)
	}
	was := payments.Subscription{ID: "s1", Status: "canceled", Customer: "cus_9", PaymentMethod: b.card, Metadata: map[string]string{"signup": "1"}}
	if b.card != "" {
		was.Card = &payments.Card{Brand: "visa", Last4: "4242"}
	}
	if op == "subscription.create" {
		in := args.(payments.NewSubscription)
		b.keys = append(b.keys, in.Key)
		if e := b.refuses[in.Price]; e != nil {
			return nil, e
		}
		b.made[in.Key] = in
		was = payments.Subscription{ID: "n-" + in.Key, Status: "active", Customer: in.Customer, CurrentPeriodEnd: "2027-04-01T00:00:00Z"}
	}
	raw, _ := json.Marshal(was)
	return raw, nil
}

// lapsed is tenant 10, whose bundle and plan ended together.
func lapsed(t *testing.T) (*shop, *till, *appcatalogservice.Shop) {
	h := newShop(t)
	s := h.s.(*service)
	d := s.deps()
	b := &till{card: "pm_1", made: map[string]payments.NewSubscription{}, refuses: map[string]*connectors.Error{}}
	sold := &appcatalogservice.Shop{Currency: "usd", Items: []appcatalogservice.SaleItem{{Item: "i-write", Name: "Write", Rate: "12.00", Interval: "month"}, {Item: "i-sell", Name: "Personal", Rate: "5.00", Interval: "month"}}}
	d.Selling = func(context.Context, uint64) (appcatalogservice.Shop, error) { return *sold, nil }
	d.Till = Till{Stripe: b.call, Prices: func(_ context.Context, items []appcatalogservice.SaleItem) (string, map[string]string, error) {
		out := map[string]string{}
		for _, it := range items {
			out[it.Item] = "price-" + it.Item
		}
		return "c1", out, nil
	}}
	s.deps = func() Deps { return d }
	h.sells()
	h.ok(h.s.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: h.as(1, 5), Item: "i-sell", App: "sell", Plan: true}).Common)
	for sub, item := range map[string]string{"s1": "i-write", "s2": "i-sell"} {
		if e := h.reserve(appcatalogservice.ReserveArgs{Key: sub, Item: item, Customer: "c9", TenantID: 10}); e != "" {
			t.Fatal(e)
		}
		if e := h.bought(sub, sub, item, 10); e != "" {
			t.Fatal(e)
		}
	}
	h.now = h.now.AddDate(0, 0, 30)
	for sub, item := range map[string]string{"s1": "i-write", "s2": "i-sell"} {
		h.send(sub, map[string]any{"customer": "c9", "item": item, "status": "canceled", "quantity": 1})
	}
	return h, b, sold
}

func (h *shop) ask(user uint64, sub string) appcatalogservice.AgainResponse {
	return h.s.Again(appcatalogservice.AgainArgs{ServiceArgs: h.as(user, 10), TenantID: 10, Subscription: sub})
}

func (h *shop) press(total string) features.ServiceResponse {
	return h.s.StartAgain(appcatalogservice.StartAgainArgs{ServiceArgs: h.as(2, 10), TenantID: 10, Subscription: "s1", Total: total}).Common
}

// One press pays for the bundle and the plan that ended with it, on the
// card there is, and opens both.
func TestSubscribeAgain(t *testing.T) {
	h, b, sold := lapsed(t)
	if r := h.ask(3, "s1").Common; r.Code != 403 {
		t.Errorf("a viewer is told: %+v", r)
	}
	r := h.ask(2, "s1")
	h.ok(r.Common)
	if r.Again.Total != "17.00" || len(r.Again.Charges) != 2 || r.Again.Charges[0].Name != "Write" || r.Again.Card == nil || r.Again.Card.Last4 != "4242" {
		t.Fatalf("offered %+v", r.Again)
	}
	if e := h.press("16.00").ErrorCode; e != "offer_changed" {
		t.Errorf("at another price: %q", e)
	}
	sold.Items[1].Ended = true
	if e := h.press("17.00").ErrorCode; e != "not_sold" {
		t.Errorf("no longer sold: %q", e)
	}
	sold.Items[1].Ended = false
	b.card = ""
	if r := h.ask(2, "s1"); r.Again.Card != nil || h.press("17.00").ErrorCode != "no_card" {
		t.Errorf("without a card: %+v", r)
	}
	b.card = "pm_2"
	if len(b.keys) != 0 {
		t.Fatalf("charged %v", b.keys)
	}
	agent := h.as(2, 10)
	agent.Principal = features.ServicePrincipal(10)
	if r := h.s.StartAgain(appcatalogservice.StartAgainArgs{ServiceArgs: agent, TenantID: 10, Subscription: "s1", Total: "17.00"}).Common; r.Code != 403 {
		t.Errorf("no person: %+v", r)
	}
	h.ok(h.press("17.00"))
	if len(b.made) != 2 {
		t.Fatalf("started %v", b.made)
	}
	for _, x := range b.made {
		if !x.OrNothing || x.PaymentMethod != "pm_2" || x.Customer != "cus_9" || x.TrialEnd != "" || x.Metadata["company"] != "c9" || x.Metadata["item"] == "" {
			t.Errorf("started %+v", x)
		}
	}
	for _, sub := range []string{"n-again-s1-0", "n-again-s2-0"} {
		if x := h.of(sub); x.TenantID != 10 || x.Status != "active" {
			t.Errorf("%s: %+v", sub, x)
		}
	}
	if !h.offered("till", 10) || !h.offered("docs", 10) {
		t.Error("it did not open")
	}
	if e := h.press("17.00").ErrorCode; e != "subscribed_already" || len(b.keys) != 2 {
		t.Errorf("pressed twice: %q, %v", e, b.keys)
	}
}

// A refused card ends its try, so another one is tried as new; no answer
// does not, so that pressing again charges once.
func TestSubscribeAgainTries(t *testing.T) {
	h, b, _ := lapsed(t)
	declined := connectors.Errorf(connectors.CodeInvalid, "Stripe refused it: Your card was declined.").NotRetryable()
	b.refuses["price-i-write"] = declined
	if r := h.press("17.00"); r.Code != 402 || r.ErrorCode != "card_refused" || r.Message != "Your card was declined." {
		t.Fatalf("declined: %+v", r)
	}
	b.refuses["price-i-write"] = connectors.Errorf(connectors.CodeUnavailable, "no answer")
	for range 2 {
		if r := h.press("17.00"); r.ErrorCode != "till_away" {
			t.Fatalf("no answer: %+v", r)
		}
	}
	delete(b.refuses, "price-i-write")
	b.refuses["price-i-sell"] = declined
	if r := h.press("17.00"); r.ErrorCode != "card_refused" || !strings.HasPrefix(r.Message, "Paid: Write. But not Personal: ") {
		t.Fatalf("the plan refused: %+v", r)
	}
	delete(b.refuses, "price-i-sell")
	r := h.ask(2, "s1")
	if h.ok(r.Common); r.Again.Total != "5.00" || len(r.Again.Charges) != 1 {
		t.Fatalf("what is left: %+v", r.Again)
	}
	h.ok(h.press("5.00"))
	if got := strings.Join(b.keys, " "); got != "again-s1-0 again-s1-1 again-s1-1 again-s1-1 again-s2-0 again-s2-1" {
		t.Errorf("tried with %s", got)
	}
}

// Two people of a workspace, or two windows, that press at once pay once.
func TestSubscribeAgainOnce(t *testing.T) {
	h, b, _ := lapsed(t)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() { h.press("17.00") })
	}
	wg.Wait()
	if e := h.press("17.00").ErrorCode; len(b.made) != 2 || e != "" && e != "subscribed_already" {
		t.Errorf("started %d: %v, %q", len(b.made), b.keys, e)
	}
}

// Somebody's own plan does not come back when they have left, and what is
// not over is not subscribed to again.
func TestSubscribeAgainWhat(t *testing.T) {
	h, _, _ := lapsed(t)
	h.send("s9", map[string]any{"customer": "c9", "item": "i-write", "status": "active", "quantity": 1})
	h.join("s9", 10)
	if e := h.ask(2, "s9").Common.ErrorCode; e != "not_ended" {
		t.Errorf("a paid one: %q", e)
	}
	if r := h.ask(2, "s2"); r.Again.Total != "5.00" {
		t.Errorf("with the bundle paid for already: %+v %+v", r.Common, r.Again)
	}
	if e := h.ask(2, "s0").Common.ErrorCode; e != "subscription_not_found" {
		t.Errorf("of nobody: %q", e)
	}
	if r := h.s.Again(appcatalogservice.AgainArgs{ServiceArgs: h.as(1, 5), TenantID: 11, Subscription: "s1"}); r.Common.ErrorCode != "subscription_not_found" {
		t.Errorf("another tenant's: %+v", r.Common)
	}

	h, _, _ = lapsed(t)
	s := h.s.(*service)
	if err := s.db.Exec("UPDATE app_entitlements SET user_id = 7 WHERE subscription = 's2'").Error; err != nil {
		t.Fatal(err)
	}
	d := s.deps()
	is, wrong := false, error(nil)
	d.Member = func(context.Context, uint64, uint64) (bool, error) { return is, wrong }
	s.deps = func() Deps { return d }
	if r := h.ask(2, "s1"); r.Again.Total != "12.00" {
		t.Errorf("for one who left: %+v", r)
	}
	is = true
	if r := h.ask(2, "s1"); r.Again.Total != "17.00" {
		t.Errorf("for one still here: %+v", r)
	}
	if wrong = errors.New("off"); h.ask(2, "s1").Common.Code != 500 {
		t.Error("guessed who is a member")
	}
}
