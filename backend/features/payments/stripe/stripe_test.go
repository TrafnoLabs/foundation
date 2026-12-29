package stripe_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/hooks/verify"
	"github.com/SgtFlame/foundation/backend/features/payments"
	"github.com/SgtFlame/foundation/backend/features/payments/contracttest"
	"github.com/SgtFlame/foundation/backend/features/payments/stripe"
	"github.com/SgtFlame/foundation/backend/features/payments/stripe/stripesim"
)

const key = "sk_test_ledgerly"

func ctx() adapter.Context {
	return adapter.Context{Context: context.Background(), Contract: payments.ContractRef, Args: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: 1}}}
}

func conn(settings string) adapter.Connection {
	return adapter.Connection{ID: "c1", Type: stripe.TypeID, Tenant: 1, Settings: json.RawMessage(settings)}
}

func setup(t *testing.T) (*stripesim.Sim, stripe.Options) {
	sim := stripesim.New()
	srv := httptest.NewServer(sim)
	t.Cleanup(srv.Close)
	return sim, stripe.Options{BaseURL: srv.URL, HTTP: srv.Client(), Poll: time.Millisecond}
}

func caller(t *testing.T, o stripe.Options, settings string) (contracttest.Caller, *stripe.Session) {
	t.Helper()
	sess, err := stripe.Open(conn(settings), o)
	if err != nil {
		t.Fatal(err)
	}
	return func(op string, args any) (json.RawMessage, error) {
		raw, _ := json.Marshal(args)
		c := ctx()
		c.Operation = op
		return sess.Call(c, op, raw)
	}, sess
}

// The suite through pushed events: the type registers its endpoint, and
// each push the simulator signs is received.
func TestContractSuitePushed(t *testing.T) {
	sim, o := setup(t)
	im := stripe.Impl(o)
	reg, secret, err := im.Register.Register(ctx(), conn(`{"secretKey":"`+key+`"}`), "https://axiom.test/hooks/cx/h1", nil)
	if err != nil || reg.ID == "" || !strings.HasPrefix(secret, "whsec_") {
		t.Fatalf("register: %+v %q %v", reg, secret, err)
	}
	settings := `{"secretKey":"` + key + `","publishableKey":"pk_test_ledgerly","hookSecret":"` + secret + `"}`
	call, _ := caller(t, o, settings)
	var names []string
	events := func() ([]string, error) {
		for _, p := range sim.Pushes(key) {
			evs, err := im.Receive.Receive(ctx(), conn(settings), adapter.Callback{Method: "POST", Header: p.Header, Body: p.Body, ReceivedAt: time.Now()})
			if err != nil {
				return nil, err
			}
			for _, e := range evs {
				names = append(names, e.Name)
			}
		}
		return names, nil
	}
	contracttest.Run(t, call, contracttest.Options{
		Pay: func(id string) error { return sim.Pay(key, id) },
		PayAs: func(id string, b map[string]string) error {
			return sim.PayAs(key, id, stripesim.Buyer{Name: b["name"], Email: b["email"], State: b["state"], Option: b["option"]})
		},
		FailPayment: func(id string) error { return sim.FailPayment(key, id) },
		Renew:       func(id string) error { return sim.Renew(key, id) },
		Events:      events,
	})
}

// The suite through the polled event list.
func TestContractSuiteWatched(t *testing.T) {
	sim, o := setup(t)
	call, sess := caller(t, o, `{"secretKey":"`+key+`"}`)
	last, seen, err := sess.WatchOnce(ctx(), "", false, nil) // starts at the newest event
	if err != nil || !seen {
		t.Fatal(err)
	}
	var names []string
	events := func() ([]string, error) {
		var err error
		last, seen, err = sess.WatchOnce(ctx(), last, seen, func(e adapter.Event) error {
			names = append(names, e.Name)
			if !strings.Contains(string(e.Cursor), e.ID) {
				t.Fatalf("cursor %s for %s", e.Cursor, e.ID)
			}
			return nil
		})
		return names, err
	}
	contracttest.Run(t, call, contracttest.Options{
		Pay: func(id string) error { return sim.Pay(key, id) },
		PayAs: func(id string, b map[string]string) error {
			return sim.PayAs(key, id, stripesim.Buyer{Name: b["name"], Email: b["email"], State: b["state"], Option: b["option"]})
		},
		FailPayment: func(id string) error { return sim.FailPayment(key, id) },
		Renew:       func(id string) error { return sim.Renew(key, id) },
		Events:      events,
	})
}

func TestWatchPagesOldestFirst(t *testing.T) {
	sim, o := setup(t)
	call, sess := caller(t, o, `{"secretKey":"`+key+`"}`)
	for _, before := range []bool{false, true} {
		t.Run(map[bool]string{false: "from an empty account", true: "after a cursor"}[before], func(t *testing.T) {
			watchPages(t, sim, call, sess, before)
		})
	}
}

func watchPages(t *testing.T, sim *stripesim.Sim, call contracttest.Caller, sess *stripe.Session, before bool) {
	pay := func(k string) {
		raw, err := call("checkout.create", map[string]any{"key": k, "mode": "payment",
			"lines": []map[string]any{{"name": "x", "unitAmount": 100, "currency": "usd"}}, "successUrl": "https://ledgerly.test/"})
		if err != nil {
			t.Fatal(err)
		}
		var s payments.Session
		_ = json.Unmarshal(raw, &s)
		if err := sim.Pay(key, s.ID); err != nil {
			t.Fatal(err)
		}
	}
	if before {
		pay("before")
	}
	last, seen, _ := sess.WatchOnce(ctx(), "", false, nil)
	// 150 sessions paid make 300 events: more than one page.
	for i := 0; i < 150; i++ {
		pay(map[bool]string{false: "a", true: "b"}[before] + strconv.Itoa(i))
	}
	var ids []string
	_, _, err := sess.WatchOnce(ctx(), last, seen, func(e adapter.Event) error { ids = append(ids, e.ID); return nil })
	if err != nil || len(ids) != 300 {
		t.Fatalf("%d events, %v", len(ids), err)
	}
	for i := 1; i < len(ids); i++ {
		if ids[i] <= ids[i-1] && len(ids[i]) <= len(ids[i-1]) {
			t.Fatalf("not oldest first at %d: %s after %s", i, ids[i], ids[i-1])
		}
	}
}

func TestReceiveRefusesBadSignatures(t *testing.T) {
	_, o := setup(t)
	im := stripe.Impl(o)
	body := []byte(`{"id":"evt_1","type":"invoice.paid","created":1765400000,"data":{"object":{"object":"invoice","id":"in_1","status":"paid","parent":{"subscription_details":{"subscription":"sub_1"}}}}}`)
	h := verify.Sign(verify.Stripe, "whsec_other", body, time.Now())
	if _, err := im.Receive.Receive(ctx(), conn(`{"secretKey":"`+key+`","hookSecret":"whsec_right"}`), adapter.Callback{Header: h, Body: body, ReceivedAt: time.Now()}); contracttest.Code(err) != "auth" {
		t.Fatalf("a wrong signature: %v", err)
	}
	// A dashboard endpoint's secret is taken too.
	evs, err := im.Receive.Receive(ctx(), conn(`{"secretKey":"`+key+`","hookSecret":"whsec_right","webhookSecret":"whsec_other"}`), adapter.Callback{Header: h, Body: body, ReceivedAt: time.Now()})
	if err != nil || len(evs) != 1 || evs[0].Name != "invoicePaid" {
		t.Fatalf("%v %v", evs, err)
	}
	var n struct {
		Object payments.Invoice `json:"object"`
	}
	_ = json.Unmarshal(evs[0].Payload, &n)
	if n.Object.Subscription != "sub_1" {
		t.Fatalf("the invoice's subscription from its parent: %+v", n.Object)
	}
	// An old signature is a replay.
	old := verify.Sign(verify.Stripe, "whsec_right", body, time.Now().Add(-time.Hour))
	if _, err := im.Receive.Receive(ctx(), conn(`{"secretKey":"`+key+`","hookSecret":"whsec_right"}`), adapter.Callback{Header: old, Body: body, ReceivedAt: time.Now()}); err == nil {
		t.Fatal("a signature an hour old was taken")
	}
}

func TestRegisterAgainReplacesTheEndpoint(t *testing.T) {
	sim, o := setup(t)
	im := stripe.Impl(o)
	c := conn(`{"secretKey":"` + key + `"}`)
	r1, s1, err := im.Register.Register(ctx(), c, "https://axiom.test/hooks/cx/h1", []string{"invoice.paid"})
	if err != nil {
		t.Fatal(err)
	}
	r2, s2, err := im.Register.Register(ctx(), c, "https://axiom.test/hooks/cx/h1", []string{"invoice.paid"})
	if err != nil || r2.ID == r1.ID || s2 == s1 {
		t.Fatalf("registered again: %v %v", r2, err)
	}
	if w := sim.Webhooks(key); len(w) != 1 {
		t.Fatalf("endpoints: %v", w)
	}
	r3, s3, err := im.Register.Update(ctx(), c, r2, "https://axiom.test/hooks/cx/h2", []string{"invoice.paid", "customer.subscription.updated"})
	if err != nil || r3.ID != r2.ID || s3 != "" {
		t.Fatalf("update: %v %q %v", r3, s3, err)
	}
	if w := sim.Webhooks(key); len(w["https://axiom.test/hooks/cx/h2"]) != 2 {
		t.Fatalf("endpoints: %v", w)
	}
	if err := im.Register.Unregister(ctx(), c, r3); err != nil || len(sim.Webhooks(key)) != 0 {
		t.Fatalf("unregister: %v", err)
	}
	if err := im.Register.Unregister(ctx(), c, r3); err != nil {
		t.Fatalf("unregistering one already gone: %v", err)
	}
}

func TestErrors(t *testing.T) {
	sim, o := setup(t)
	call, _ := caller(t, o, `{"secretKey":"`+key+`"}`)
	sim.Fault("GET", "/v1/balance", 429, 1, "invalid_request_error", "Too many requests")
	if _, err := call("check", map[string]any{}); contracttest.Code(err) != "rateLimited" {
		t.Fatalf("429: %v", err)
	}
	sim.Fault("GET", "/v1/balance", 500, 1, "api_error", "boom")
	if _, err := call("check", map[string]any{}); contracttest.Code(err) != "unavailable" {
		t.Fatalf("500: %v", err)
	}
	bad, _ := caller(t, o, `{"secretKey":"pk_test_wrong"}`)
	if _, err := bad("check", map[string]any{}); contracttest.Code(err) != "auth" {
		t.Fatalf("a publishable key: %v", err)
	}
	for _, pk := range []string{"pk_live_x", "sk_test_secret"} {
		if _, err := stripe.Open(conn(`{"secretKey":"`+key+`","publishableKey":"`+pk+`"}`), o); contracttest.Code(err) != "invalid" || strings.Contains(err.Error(), "secret_") || strings.Contains(err.Error(), pk) {
			t.Fatalf("the publishable key %s: %v", pk, err)
		}
	}
	if _, err := stripe.Open(conn(`{}`), o); contracttest.Code(err) != "auth" {
		t.Fatalf("no key: %v", err)
	}
}

// Stripe is told once which web address the form is shown on, and a key
// that may not say so still takes cards.
func TestFormTellsTheDomain(t *testing.T) {
	sim, o := setup(t)
	call, _ := caller(t, o, `{"secretKey":"`+key+`","publishableKey":"pk_test_ledgerly"}`)
	make := func(key, back string) payments.Session {
		t.Helper()
		raw, err := call("checkout.create", map[string]any{"key": key, "mode": "payment", "embed": true, "lines": []map[string]any{{"name": "x", "unitAmount": 100, "currency": "usd"}}, "successUrl": back})
		if err != nil {
			t.Fatal(err)
		}
		var s payments.Session
		_ = json.Unmarshal(raw, &s)
		return s
	}
	make("a", "http://localhost:8080/s/1/x/o/1")
	if sim.Object(key, "pmd_localhost") != nil {
		t.Fatal("a computer's own address was registered")
	}
	sim.Fault("POST", "/v1/payment_method_domains", 403, 1, "invalid_request_error", "not allowed")
	if s := make("b", "https://shop.ledgerly.test/s/1/x/o/1"); s.ClientSecret == "" {
		t.Fatalf("no form: %+v", s)
	}
	call, _ = caller(t, o, `{"secretKey":"`+key+`","publishableKey":"pk_test_ledgerly"}`)
	if make("c", "https://shop.ledgerly.test/s/1/x/o/2"); sim.Object(key, "pmd_shop.ledgerly.test") == nil {
		t.Fatal("the shop's address was not registered")
	}
}

func TestCamel(t *testing.T) {
	for in, want := range map[string]string{"requires_payment_method": "requiresPaymentMethod", "past_due": "pastDue", "paid": "paid", "no_payment_required": "noPaymentRequired"} {
		if got := stripe.Camel(in); got != want || stripe.Snake(want) != in {
			t.Fatalf("%s: %s / %s", in, got, stripe.Snake(want))
		}
	}
}

// A balance with more changes than one page holds is read whole, oldest
// first and each once, from a time and then on from the cursor.
func TestBalancePagesOldestFirst(t *testing.T) {
	sim, o := setup(t)
	call, _ := caller(t, o, `{"secretKey":"`+key+`"}`)
	for i := 1; i <= 230; i++ {
		if err := sim.Adjust(key, "other_adjustment", int64(i), ""); err != nil {
			t.Fatal(err)
		}
	}
	var sum, next int64 = 0, 1
	args := map[string]any{"from": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}
	for pages := 1; ; pages++ {
		raw, err := call("balance.list", args)
		if err != nil {
			t.Fatal(err)
		}
		var p payments.BalancePage
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		for _, b := range p.Transactions {
			if b.Net != next {
				t.Fatalf("page %d: change %d where %d was next", pages, b.Net, next)
			}
			next, sum = next+1, sum+b.Net
		}
		if !p.More {
			if pages != 3 {
				t.Errorf("%d pages, want 3", pages)
			}
			break
		}
		args = map[string]any{"after": p.Cursor}
	}
	if next != 231 || sum != sim.Balance(key) {
		t.Errorf("read %d changes adding up to %d, the balance is %d", next-1, sum, sim.Balance(key))
	}
}

// What a customer does in Stripe's portal counts (forge 88k-4a): a card
// changed there is charged for each of their subscriptions, and one canceled
// there ends, and can be kept again.
func TestPortal(t *testing.T) {
	sim, o := setup(t)
	c, _ := caller(t, o, `{"secretKey":"`+key+`"}`)
	do := func(op string, args map[string]any, to any) {
		t.Helper()
		raw, err := c(op, args)
		if err == nil && to != nil {
			err = json.Unmarshal(raw, to)
		}
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
	}
	var prod payments.Product
	do("product.create", map[string]any{"key": "p", "name": "Ideas"}, &prod)
	var price payments.Price
	do("price.create", map[string]any{"key": "pr", "product": prod.ID, "amount": 1200, "currency": "usd", "recurring": map[string]any{"interval": "month"}}, &price)
	var cs payments.Session
	do("checkout.create", map[string]any{"key": "cs", "mode": "subscription", "customerEmail": "mara@fairlane.test", "lines": []any{map[string]any{"price": price.ID, "quantity": 1}},
		"successUrl": "https://axiom.test/done", "cancelUrl": "https://axiom.test/back", "trialDays": 30}, &cs)
	if err := sim.Pay(key, cs.ID); err != nil {
		t.Fatal(err)
	}
	do("checkout.get", map[string]any{"id": cs.ID}, &cs)
	get := func(id string) (s payments.Subscription) {
		t.Helper()
		do("subscription.get", map[string]any{"id": id}, &s)
		return s
	}
	bundle := get(cs.Subscription)
	var plan payments.Subscription
	do("subscription.create", map[string]any{"key": "plan", "customer": bundle.Customer, "paymentMethod": bundle.PaymentMethod, "price": price.ID, "trialEnd": bundle.TrialEnd}, &plan)

	portal := map[string]any{"customer": bundle.Customer, "returnUrl": "https://axiom.test/account"}
	do("portal.create", portal, nil)
	if got := get(plan.ID); got.Card == nil || got.Card.Last4 != "4242" || got.PaymentMethod != bundle.PaymentMethod {
		t.Fatalf("the card before it is changed: %+v", got)
	}
	if err := sim.PortalCard(key, bundle.Customer, "another", "1881"); err != nil {
		t.Fatal(err)
	}
	do("portal.create", portal, nil) // opened again it changes nothing
	for _, id := range []string{bundle.ID, plan.ID} {
		if got := get(id); got.Customer != bundle.Customer || got.Card == nil || got.Card.Last4 != "1881" {
			t.Errorf("the card after it: %+v", got)
		}
	}

	if err := sim.PortalCancel(key, bundle.ID); err != nil {
		t.Fatal(err)
	}
	if got := get(bundle.ID); !got.CancelAtPeriodEnd {
		t.Errorf("canceled in the portal: %+v", got)
	}
	var kept payments.Subscription
	do("subscription.update", map[string]any{"key": "keep", "id": bundle.ID, "cancelAtPeriodEnd": false}, &kept)
	if kept.CancelAtPeriodEnd {
		t.Errorf("kept again: %+v", kept)
	}
	do("subscription.update", map[string]any{"key": "keep", "id": bundle.ID, "cancelAtPeriodEnd": false}, &kept) // asked again

	// Once it ended, another starts on the card given since, and only what
	// that card pays (forge 88k-4b)
	do("subscription.cancel", map[string]any{"key": "end", "id": bundle.ID}, nil)
	if err := sim.PortalCard(key, bundle.Customer, "one that refuses", "0002"); err != nil {
		t.Fatal(err)
	}
	ended := get(bundle.ID)
	if ended.Status != "canceled" || ended.Card == nil || ended.Card.Last4 != "0002" {
		t.Fatalf("the ended one's card: %+v", ended)
	}
	again := func(n string) (payments.Subscription, error) {
		raw, err := c("subscription.create", map[string]any{"key": n, "customer": ended.Customer, "paymentMethod": get(bundle.ID).PaymentMethod, "price": price.ID, "orNothing": true})
		var s payments.Subscription
		if err == nil {
			err = json.Unmarshal(raw, &s)
		}
		return s, err
	}
	_, before := sim.State(key)
	var no *connectors.Error
	if _, err := again("a0"); !errors.As(err, &no) || no.Code != connectors.CodeInvalid || no.Retryable() || !strings.Contains(no.Message, "declined") {
		t.Fatalf("a card that refuses: %v", err)
	}
	if _, after := sim.State(key); after["subscription"] != before["subscription"] {
		t.Errorf("a refused one is left: %v, %v", before, after)
	}
	if err := sim.PortalCard(key, bundle.Customer, "a good one", "1111"); err != nil {
		t.Fatal(err)
	}
	if s, err := again("a1"); err != nil || s.Status != "active" {
		t.Errorf("a card that pays: %+v %v", s, err)
	}
}
