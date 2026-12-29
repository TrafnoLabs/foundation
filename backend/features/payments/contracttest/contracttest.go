// Package contracttest is the suite every payments.stripe@1 type passes
// (forge 55b): stripe.api against its simulator, and the Stripe test
// server stripe.test.
package contracttest

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/payments"
)

// Caller calls one payments.stripe operation of the type under test.
type Caller func(op string, args any) (json.RawMessage, error)

// Options say what the suite may drive besides the contract.
type Options struct {
	// Pay pays a Checkout session as its customer would; FailPayment
	// declines its card; Renew starts a subscription's next period paid.
	Pay, FailPayment, Renew func(id string) error
	// PayAs pays one as a customer who types these: name, email, state and
	// the shipping option chosen. The state TX is taxed 8.25%.
	PayAs func(id string, typed map[string]string) error
	// Events gives the contract events seen so far, by name, oldest
	// first; nil skips the event checks.
	Events func() ([]string, error)
	// Since is when the run began, RFC 3339: balance.list looks from there
	// ("" for the account's start).
	Since string
	// Key prefixes the suite's keys ("ct" when empty); a real run passes
	// a new one each time.
	Key string
}

func (o Options) since() string {
	if o.Since == "" {
		return "2020-01-01T00:00:00Z"
	}
	return o.Since
}

// Code is the connector error code of err, "" for another error.
func Code(err error) string {
	var ce *connectors.Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

func call[T any](t *testing.T, c Caller, op string, args any) T {
	t.Helper()
	raw, err := c(op, args)
	if err != nil {
		t.Fatalf("%s: %v", op, err)
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("%s: %v in %s", op, err, raw)
	}
	return v
}

// Run runs the suite.
func Run(t *testing.T, c Caller, o Options) {
	k := o.Key
	if k == "" {
		k = "ct"
	}
	seen := func(want ...string) {
		t.Helper()
		if o.Events == nil {
			return
		}
		got, err := o.Events()
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !slices.Contains(got, w) {
				t.Fatalf("no %s event among %v", w, got)
			}
		}
	}

	t.Run("check", func(t *testing.T) {
		v := call[map[string]any](t, c, "check", map[string]any{})
		if v["ok"] != true {
			t.Fatalf("check: %v", v)
		}
	})

	cust := call[payments.Customer](t, c, "customer.create", map[string]any{"key": k + "-cust", "email": "dana@ledgerly.test", "name": "Ledgerly", "metadata": map[string]string{"company": "c-1"}})
	t.Run("customer", func(t *testing.T) {
		if cust.ID == "" || cust.Email != "dana@ledgerly.test" || cust.Metadata["company"] != "c-1" {
			t.Fatalf("customer: %+v", cust)
		}
		again := call[payments.Customer](t, c, "customer.create", map[string]any{"key": k + "-cust", "email": "dana@ledgerly.test", "name": "Ledgerly", "metadata": map[string]string{"company": "c-1"}})
		if again.ID != cust.ID {
			t.Fatalf("a retried create made another customer: %s then %s", cust.ID, again.ID)
		}
		got := call[payments.Customer](t, c, "customer.get", map[string]any{"id": cust.ID})
		if got.Name != "Ledgerly" {
			t.Fatalf("customer.get: %+v", got)
		}
		if _, err := c("customer.get", map[string]any{"id": "cus_missing"}); Code(err) != connectors.CodeNotFound {
			t.Fatalf("a missing customer: %v", err)
		}
		if _, err := c("customer.create", map[string]any{"key": k + "-cust", "email": "other@ledgerly.test"}); Code(err) != connectors.CodeConflict {
			t.Fatalf("a key used again with other arguments: %v", err)
		}
	})

	prod := call[payments.Product](t, c, "product.create", map[string]any{"key": k + "-prod", "name": "Axiom Team"})
	price := call[payments.Price](t, c, "price.create", map[string]any{"key": k + "-price", "product": prod.ID, "currency": "usd", "unitAmount": 2900, "recurring": map[string]any{"interval": "month"}, "nickname": "Team monthly"})
	t.Run("price", func(t *testing.T) {
		if price.Product != prod.ID || price.UnitAmount != 2900 || price.Recurring == nil || price.Recurring.Interval != "month" {
			t.Fatalf("price: %+v", price)
		}
		if _, err := c("price.create", map[string]any{"key": k + "-bad", "product": prod.ID, "currency": "USD", "unitAmount": 1}); Code(err) != connectors.CodeInvalid {
			t.Fatalf("an uppercase currency: %v", err)
		}
	})

	t.Run("one-off payment and refund", func(t *testing.T) {
		s := call[payments.Session](t, c, "checkout.create", map[string]any{"key": k + "-pay", "mode": "payment", "customer": cust.ID,
			"lines": []map[string]any{{"name": "Invoice AX-1042", "unitAmount": 12000, "currency": "usd", "quantity": 1}}, "successUrl": "https://ledgerly.test/paid", "clientReference": "inv-1042"})
		if s.URL == "" || s.Status != "open" || s.AmountTotal != 12000 || s.ClientReference != "inv-1042" {
			t.Fatalf("session: %+v", s)
		}
		if o.Pay == nil {
			return
		}
		if err := o.Pay(s.ID); err != nil {
			t.Fatal(err)
		}
		paid := call[payments.Session](t, c, "checkout.get", map[string]any{"id": s.ID})
		if paid.Status != "complete" || paid.PaymentStatus != "paid" || paid.PaymentIntent == "" {
			t.Fatalf("paid session: %+v", paid)
		}
		pi := call[payments.PaymentIntent](t, c, "payment.get", map[string]any{"id": paid.PaymentIntent})
		if pi.Status != "succeeded" || pi.AmountReceived != 12000 {
			t.Fatalf("payment: %+v", pi)
		}
		seen("checkoutCompleted", "paymentSucceeded")
		r := call[payments.Refund](t, c, "refund.create", map[string]any{"key": k + "-refund", "paymentIntent": pi.ID, "amount": 2000, "reason": "requestedByCustomer"})
		if r.Amount != 2000 || r.PaymentIntent != pi.ID || r.Reason != "requestedByCustomer" {
			t.Fatalf("refund: %+v", r)
		}
		again := call[payments.Refund](t, c, "refund.create", map[string]any{"key": k + "-refund", "paymentIntent": pi.ID, "amount": 2000, "reason": "requestedByCustomer"})
		if again.ID != r.ID {
			t.Fatalf("a retried refund refunded twice: %s then %s", r.ID, again.ID)
		}
		if _, err := c("refund.create", map[string]any{"key": k + "-refund-2", "paymentIntent": pi.ID, "amount": 999999}); Code(err) != connectors.CodeInvalid {
			t.Fatalf("refunding more than was paid: %v", err)
		}
	})

	t.Run("what changed the balance", func(t *testing.T) {
		if o.Pay == nil {
			return
		}
		all := call[payments.BalancePage](t, c, "balance.list", map[string]any{"from": o.since()})
		var paid, back *payments.BalanceTransaction
		for i, b := range all.Transactions {
			if b.Net != b.Amount-b.Fee || b.CreatedAt == "" || b.Currency == "" {
				t.Fatalf("transaction: %+v", b)
			}
			switch {
			case b.Category == "charge" && b.Amount == 12000:
				paid = &all.Transactions[i]
			case b.Category == "refund" && b.Amount == -2000:
				back = &all.Transactions[i]
			}
		}
		if paid == nil || back == nil || paid.Fee <= 0 || paid.PaymentIntent == "" || back.PaymentIntent != paid.PaymentIntent {
			t.Fatalf("no payment with its fee and refund among %+v", all.Transactions)
		}
		if in := call[map[string]string](t, c, "payment.invoice", map[string]any{"id": paid.PaymentIntent}); in["invoice"] != "" {
			t.Fatalf("a one-off payment paid the invoice %v", in)
		}
		// One at a time, from the start and then after the last, gives the same
		var ids []string
		p := call[payments.BalancePage](t, c, "balance.list", map[string]any{"from": o.since(), "limit": 1})
		for {
			for _, b := range p.Transactions {
				ids = append(ids, b.ID)
			}
			if !p.More {
				break
			}
			p = call[payments.BalancePage](t, c, "balance.list", map[string]any{"after": p.Cursor, "limit": 1})
		}
		if len(ids) != len(all.Transactions) {
			t.Fatalf("one at a time gave %v, not %+v", ids, all.Transactions)
		}
		for i, b := range all.Transactions {
			if ids[i] != b.ID {
				t.Fatalf("one at a time gave %v, not %+v", ids, all.Transactions)
			}
		}
		end := call[payments.BalancePage](t, c, "balance.list", map[string]any{"after": all.Cursor})
		if len(end.Transactions) != 0 || end.Cursor != all.Cursor || end.More {
			t.Fatalf("after the last: %+v", end)
		}
		if _, err := c("balance.list", map[string]any{"from": "yesterday"}); Code(err) != connectors.CodeInvalid {
			t.Fatalf("a time that is not one: %v", err)
		}
	})

	t.Run("declined card", func(t *testing.T) {
		if o.FailPayment == nil {
			return
		}
		s := call[payments.Session](t, c, "checkout.create", map[string]any{"key": k + "-decline", "mode": "payment", "customerEmail": "pat@ledgerly.test",
			"lines": []map[string]any{{"name": "Invoice AX-1043", "unitAmount": 5000, "currency": "usd"}}, "successUrl": "https://ledgerly.test/paid"})
		if err := o.FailPayment(s.ID); err != nil {
			t.Fatal(err)
		}
		got := call[payments.Session](t, c, "checkout.get", map[string]any{"id": s.ID})
		if got.Status != "open" || got.PaymentStatus != "unpaid" {
			t.Fatalf("declined session: %+v", got)
		}
		seen("paymentFailed")
	})

	t.Run("something sent, with tax", func(t *testing.T) {
		until := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
		args := map[string]any{"key": k + "-shop", "mode": "payment", "clientReference": "store:o-1", "automaticTax": true, "expiresAt": until.Format(time.RFC3339),
			"lines":           []map[string]any{{"name": "Linen notebook", "description": "Blue", "images": []string{"https://ledgerly.test/a.webp"}, "taxCode": "txcd_99999999", "unitAmount": 2000, "currency": "usd", "quantity": 2}},
			"shippingAddress": map[string]any{"countries": []string{"US", "CA"}},
			"shippingOptions": []map[string]any{{"name": "Standard post", "amount": 500, "reference": "standard", "minDays": 3, "maxDays": 7}, {"name": "Express", "amount": 1500, "reference": "express"}},
			"successUrl":      "https://ledgerly.test/thanks", "cancelUrl": "https://ledgerly.test/cart"}
		s := call[payments.Session](t, c, "checkout.create", args)
		if s.AmountSubtotal != 4000 || s.Status != "open" || s.URL == "" {
			t.Fatalf("session: %+v", s)
		}
		if at, err := time.Parse(time.RFC3339, s.ExpiresAt); err != nil || !at.Equal(until) {
			t.Fatalf("it expires at %s, not %s", s.ExpiresAt, until)
		}
		for what, bad := range map[string]map[string]any{
			"options without an address": {"shippingAddress": nil},
			"a country in words":         {"shippingAddress": map[string]any{"countries": []string{"Canada"}}},
			"six options":                {"shippingOptions": slices.Repeat([]map[string]any{{"name": "Post", "amount": 1}}, 6)},
			"a time in words":            {"expiresAt": "tomorrow"},
			"no time to pay":             {"expiresAt": time.Now().Add(time.Minute).UTC().Format(time.RFC3339)},
		} {
			a := maps.Clone(args)
			maps.Copy(a, bad)
			a["key"] = k + "-shop-" + strings.ReplaceAll(what, " ", "-")
			if _, err := c("checkout.create", a); Code(err) != connectors.CodeInvalid {
				t.Fatalf("%s: %v", what, err)
			}
		}
		if o.PayAs == nil {
			return
		}
		if err := o.PayAs(s.ID, map[string]string{"name": "Pat", "state": "TX", "option": "express"}); err != nil {
			t.Fatal(err)
		}
		p := call[payments.Session](t, c, "checkout.get", map[string]any{"id": s.ID})
		if p.AmountShipping != 1500 || p.AmountTax != 454 || p.AmountTotal != 4000+1500+454 || p.CustomerName != "Pat" ||
			p.Shipping == nil || p.Shipping.Reference != "express" || p.Shipping.Name != "Express" || p.ShipTo == nil || p.ShipTo.Address.State != "TX" || p.ShipTo.Address.Line1 == "" || p.BillingAddress == nil {
			t.Fatalf("paid session: %+v", p)
		}
	})

	t.Run("a form in one's own page", func(t *testing.T) {
		can := call[struct{ Embeds bool }](t, c, "check", map[string]any{}).Embeds
		args := map[string]any{"key": k + "-embed", "mode": "payment", "embed": true, "lines": []map[string]any{{"name": "Print", "unitAmount": 3400, "currency": "usd"}}, "successUrl": "https://ledgerly.test/o/1", "cancelUrl": "https://ledgerly.test/cart"}
		s := call[payments.Session](t, c, "checkout.create", args)
		if can != (s.ClientSecret != "" && strings.HasPrefix(s.PublishableKey, "pk_")) || can != (s.URL == "") {
			t.Fatalf("a connection that embeds (%v) gave %+v", can, s)
		}
		if got := call[payments.Session](t, c, "checkout.get", map[string]any{"id": s.ID}); got.ClientSecret != "" || got.PublishableKey != "" {
			t.Fatalf("what opens the form was given without being asked for: %+v", got)
		}
		if got := call[payments.Session](t, c, "checkout.get", map[string]any{"id": s.ID, "embed": true}); got.ClientSecret != s.ClientSecret || got.PublishableKey != s.PublishableKey {
			t.Fatalf("reading it again gave %+v, not %+v", got, s)
		}
		if again := call[payments.Session](t, c, "checkout.create", args); again.ID != s.ID {
			t.Fatalf("a retried call made another session: %s then %s", s.ID, again.ID)
		}
		if o.Pay == nil {
			return
		}
		if err := o.Pay(s.ID); err != nil {
			t.Fatal(err)
		}
		if got := call[payments.Session](t, c, "checkout.get", map[string]any{"id": s.ID, "embed": true}); got.PaymentStatus != "paid" || got.ClientSecret != "" {
			t.Fatalf("paid: %+v", got)
		}
	})

	t.Run("a session closed", func(t *testing.T) {
		open := func(key string) payments.Session {
			return call[payments.Session](t, c, "checkout.create", map[string]any{"key": k + key, "mode": "payment", "lines": []map[string]any{{"name": "x", "unitAmount": 100, "currency": "usd"}}, "successUrl": "https://ledgerly.test/"})
		}
		s := open("-close")
		for range 2 { // closing it again changes nothing
			if got := call[payments.Session](t, c, "checkout.expire", map[string]any{"id": s.ID}); got.ID != s.ID || got.Status != "expired" || got.URL != "" {
				t.Fatalf("closed: %+v", got)
			}
		}
		seen("checkoutExpired")
		if _, err := c("checkout.expire", map[string]any{"id": "cs_missing"}); Code(err) != connectors.CodeNotFound {
			t.Fatalf("a missing session: %v", err)
		}
		if o.Pay == nil {
			return
		}
		paid := open("-close-paid")
		if err := o.Pay(paid.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := c("checkout.expire", map[string]any{"id": paid.ID}); Code(err) != connectors.CodeConflict {
			t.Fatalf("closing a paid session: %v", err)
		}
	})

	t.Run("subscription", func(t *testing.T) {
		s := call[payments.Session](t, c, "checkout.create", map[string]any{"key": k + "-sub", "mode": "subscription", "customer": cust.ID,
			"lines": []map[string]any{{"price": price.ID, "quantity": 3}}, "successUrl": "https://ledgerly.test/welcome", "clientReference": "acct-1"})
		if s.Mode != "subscription" || s.AmountTotal != 8700 {
			t.Fatalf("subscription session: %+v", s)
		}
		if o.Pay == nil {
			return
		}
		if err := o.Pay(s.ID); err != nil {
			t.Fatal(err)
		}
		done := call[payments.Session](t, c, "checkout.get", map[string]any{"id": s.ID})
		if done.Subscription == "" || done.Invoice == "" {
			t.Fatalf("paid subscription session: %+v", done)
		}
		sub := call[payments.Subscription](t, c, "subscription.get", map[string]any{"id": done.Subscription})
		if sub.Status != "active" || len(sub.Items) != 1 || sub.Items[0].Quantity != 3 || sub.Items[0].Price != price.ID || sub.CurrentPeriodEnd == "" || sub.Invoice != done.Invoice {
			t.Fatalf("subscription: %+v", sub)
		}
		inv := call[payments.Invoice](t, c, "invoice.get", map[string]any{"id": done.Invoice})
		if inv.Status != "paid" || inv.AmountPaid != 8700 || inv.Subscription != sub.ID {
			t.Fatalf("first invoice: %+v", inv)
		}
		seen("subscriptionCreated", "invoicePaid")
		var first string
		for _, b := range call[payments.BalancePage](t, c, "balance.list", map[string]any{"from": o.since()}).Transactions {
			if b.Category == "charge" && b.Amount == 8700 {
				first = b.PaymentIntent
			}
		}
		if in := call[map[string]string](t, c, "payment.invoice", map[string]any{"id": first}); in["invoice"] != inv.ID {
			t.Fatalf("the payment %s paid %v, not %s", first, in, inv.ID)
		}
		if in := call[map[string]string](t, c, "invoice.payment", map[string]any{"id": inv.ID}); in["payment"] != first {
			t.Fatalf("the invoice %s was paid by %v, not %s", inv.ID, in, first)
		}
		// another subscription on the card given once (forge 88k-3)
		if sub.PaymentMethod == "" || sub.Card == nil || sub.Card.Fingerprint == "" || sub.Card.Last4 == "" || sub.Card.Funding == "" {
			t.Fatalf("the subscription's card: %+v", sub)
		}
		ends := time.Now().Add(20 * 24 * time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339)
		more := map[string]any{"key": k + "-more", "customer": sub.Customer, "paymentMethod": sub.PaymentMethod, "price": price.ID, "trialEnd": ends, "metadata": map[string]string{"for": "a trial"}}
		also := call[payments.Subscription](t, c, "subscription.create", more)
		if also.ID == sub.ID || also.Status != "trialing" || also.TrialEnd != ends || also.Metadata["for"] != "a trial" || also.Card == nil || *also.Card != *sub.Card || also.Items[0].Quantity != 1 {
			t.Fatalf("another subscription: %+v", also)
		}
		if again := call[payments.Subscription](t, c, "subscription.create", more); again.ID != also.ID {
			t.Fatalf("created twice: %s and %s", also.ID, again.ID)
		}
		now := call[payments.Subscription](t, c, "subscription.create", map[string]any{"key": k + "-now", "customer": sub.Customer, "paymentMethod": sub.PaymentMethod, "price": price.ID, "quantity": 2})
		if now.Status != "active" || now.Items[0].Quantity != 2 || now.Invoice == "" || now.Invoice == sub.Invoice {
			t.Fatalf("a subscription paid at once: %+v", now)
		}
		// its trial ended before its day (forge 88k-5b)
		start := map[string]any{"key": k + "-start", "id": also.ID, "endTrial": true}
		began := call[payments.Subscription](t, c, "subscription.update", start)
		if began.Status != "active" || began.CurrentPeriodEnd <= ends && price.Recurring != nil && price.Recurring.Interval != "day" && price.Recurring.Interval != "week" {
			t.Fatalf("a trial ended now: %+v", began)
		}
		if again := call[payments.Subscription](t, c, "subscription.update", start); again.Status != "active" || again.CurrentPeriodEnd != began.CurrentPeriodEnd {
			t.Fatalf("begun twice: %+v", again)
		}
		change(t, c, o, k, prod.ID, now.ID)
		for _, x := range []string{also.ID, now.ID} {
			call[payments.Subscription](t, c, "subscription.cancel", map[string]any{"key": k + "-cancel-" + x, "id": x})
		}
		if _, err := c("subscription.create", map[string]any{"key": k + "-none", "customer": sub.Customer, "price": price.ID}); Code(err) != connectors.CodeInvalid {
			t.Fatalf("a subscription without a payment method: %v", err)
		}
		up := call[payments.Subscription](t, c, "subscription.update", map[string]any{"key": k + "-seats-4", "id": sub.ID, "quantity": 4})
		if up.Items[0].Quantity != 4 {
			t.Fatalf("seats: %+v", up)
		}
		if o.Renew != nil {
			if err := o.Renew(sub.ID); err != nil {
				t.Fatal(err)
			}
			next := call[payments.Subscription](t, c, "subscription.get", map[string]any{"id": sub.ID})
			if next.CurrentPeriodEnd <= sub.CurrentPeriodEnd {
				t.Fatalf("renewal did not move the period: %s then %s", sub.CurrentPeriodEnd, next.CurrentPeriodEnd)
			}
			seen("subscriptionUpdated")
		}
		end := call[payments.Subscription](t, c, "subscription.update", map[string]any{"key": k + "-end", "id": sub.ID, "cancelAtPeriodEnd": true})
		if !end.CancelAtPeriodEnd {
			t.Fatalf("cancel at period end: %+v", end)
		}
		gone := call[payments.Subscription](t, c, "subscription.cancel", map[string]any{"key": k + "-cancel", "id": sub.ID})
		if gone.Status != "canceled" {
			t.Fatalf("cancel: %+v", gone)
		}
		seen("subscriptionDeleted")
		portal := call[payments.Portal](t, c, "portal.create", map[string]any{"customer": cust.ID, "returnUrl": "https://ledgerly.test/account"})
		if portal.URL == "" {
			t.Fatalf("portal: %+v", portal)
		}
	})

	t.Run("discount", func(t *testing.T) {
		half := call[payments.Coupon](t, c, "coupon.create", map[string]any{"key": k + "-half", "name": "Holidays", "percentOff": 50, "months": 2})
		if again := call[payments.Coupon](t, c, "coupon.create", map[string]any{"key": k + "-half", "name": "Holidays", "percentOff": 50, "months": 2}); half.ID == "" || again != half || half.PercentOff != 50 || half.Months != 2 {
			t.Fatalf("coupon: %+v, then %+v", half, again)
		}
		for _, bad := range []map[string]any{{"percentOff": 0, "months": 1}, {"percentOff": 101, "months": 1}, {"percentOff": 10, "months": 37}} {
			bad["key"], bad["name"] = k+"-bad", "Bad"
			if _, err := c("coupon.create", bad); Code(err) != connectors.CodeInvalid {
				t.Fatalf("coupon %v: %v", bad, err)
			}
		}
		free := call[payments.Coupon](t, c, "coupon.create", map[string]any{"key": k + "-free", "name": "First month free", "percentOff": 100, "months": 1})
		s := call[payments.Session](t, c, "checkout.create", map[string]any{"key": k + "-dsub", "mode": "subscription", "customer": cust.ID, "coupon": free.ID,
			"metadata": map[string]string{"company": "c-9", "discount": "launch"}, "lines": []map[string]any{{"price": price.ID, "quantity": 2}}, "successUrl": "https://ledgerly.test/welcome"})
		if s.AmountTotal != 0 || s.AmountDiscount != 5800 {
			t.Fatalf("a free first month: %+v", s)
		}
		if _, err := c("checkout.create", map[string]any{"key": k + "-dpay", "mode": "payment", "coupon": free.ID, "lines": []map[string]any{{"name": "x", "unitAmount": 100, "currency": "usd"}}, "successUrl": "https://ledgerly.test/"}); Code(err) != connectors.CodeInvalid {
			t.Fatalf("a coupon on a payment: %v", err)
		}
		if o.Pay == nil {
			return
		}
		if err := o.Pay(s.ID); err != nil {
			t.Fatal(err)
		}
		sub := call[payments.Subscription](t, c, "subscription.get", map[string]any{"id": call[payments.Session](t, c, "checkout.get", map[string]any{"id": s.ID}).Subscription})
		if sub.Status != "active" || sub.Metadata["discount"] != "launch" {
			t.Fatalf("a free subscription: %+v", sub)
		}
		up := call[payments.Subscription](t, c, "subscription.update", map[string]any{"key": k + "-dmeta", "id": sub.ID, "coupon": half.ID, "metadata": map[string]string{"discount": "", "until": "x"}})
		if _, has := up.Metadata["discount"]; has || up.Metadata["until"] != "x" || up.Metadata["company"] != "c-9" {
			t.Fatalf("metadata after a change: %v", up.Metadata)
		}
		if _, err := c("subscription.update", map[string]any{"key": k + "-dboth", "id": sub.ID, "coupon": half.ID, "removeDiscount": true}); Code(err) != connectors.CodeInvalid {
			t.Fatalf("a coupon given and taken: %v", err)
		}
		if o.Renew == nil {
			return
		}
		charged := func(amount int64) (n int) {
			for _, b := range call[payments.BalancePage](t, c, "balance.list", map[string]any{"from": o.since()}).Transactions {
				if b.Category == "charge" && b.Amount == amount {
					n++
				}
			}
			return n
		}
		// half off the next bill, then the whole price once it is taken away
		was, full := charged(2900), charged(5800)
		if err := o.Renew(sub.ID); err != nil {
			t.Fatal(err)
		}
		if n := charged(2900); n != was+1 {
			t.Fatalf("%d bills at half price, not %d", n, was+1)
		}
		// one without months goes on until it is taken away
		kept := call[payments.Coupon](t, c, "coupon.create", map[string]any{"key": k + "-kept", "name": "Founders", "percentOff": 25})
		if kept.ID == "" || kept.Months != 0 {
			t.Fatalf("a coupon for good: %+v", kept)
		}
		call[payments.Subscription](t, c, "subscription.update", map[string]any{"key": k + "-dkept", "id": sub.ID, "coupon": kept.ID})
		was = charged(4350) // three quarters of 5800
		for range 3 {
			if err := o.Renew(sub.ID); err != nil {
				t.Fatal(err)
			}
		}
		if n := charged(4350); n != was+3 {
			t.Fatalf("%d bills a quarter off, not %d", n, was+3)
		}
		call[payments.Subscription](t, c, "subscription.update", map[string]any{"key": k + "-dnone", "id": sub.ID, "removeDiscount": true})
		if err := o.Renew(sub.ID); err != nil {
			t.Fatal(err)
		}
		if n := charged(5800); n != full+1 {
			t.Fatalf("%d bills at the whole price, not %d", n, full+1)
		}
	})

	t.Run("refusals", func(t *testing.T) {
		if _, err := c("checkout.create", map[string]any{"key": k + "-x", "mode": "subscription", "lines": []map[string]any{{"name": "x", "unitAmount": 1, "currency": "usd"}}, "successUrl": "https://ledgerly.test/"}); Code(err) != connectors.CodeInvalid {
			t.Fatalf("a priceless line in subscription mode: %v", err)
		}
		if _, err := c("subscription.get", map[string]any{"id": "sub/../x"}); Code(err) != connectors.CodeInvalid {
			t.Fatalf("an id that is not one: %v", err)
		}
	})
}

// change moves a paid subscription to other prices (forge 88k-4c): a dearer
// one now, for the difference, and a cheaper one when the period ends.
func change(t *testing.T, c Caller, o Options, k, product, id string) {
	t.Helper()
	price := func(name string, amount int, interval string) string {
		return call[payments.Price](t, c, "price.create", map[string]any{"key": k + "-" + name, "product": product, "nickname": name, "unitAmount": amount, "currency": "usd", "recurring": map[string]any{"interval": interval}}).ID
	}
	big, year, small := price("Large", 6900, "month"), price("Large, yearly", 69000, "year"), price("Small", 1200, "month")
	get := func() payments.Subscription {
		return call[payments.Subscription](t, c, "subscription.get", map[string]any{"id": id})
	}
	was := get()
	at := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
	seen := call[payments.Preview](t, c, "subscription.preview", map[string]any{"id": id, "price": big, "quantity": 1, "prorateAt": at})
	// 69 for what is left of the month, less 58 for the same
	if seen.Currency != "usd" || seen.AmountDue < 1000 || seen.AmountDue > 1100 || get().Items[0].Price != was.Items[0].Price {
		t.Fatalf("a preview of a dearer price: %+v", seen)
	}
	up := map[string]any{"key": k + "-dearer", "id": id, "price": big, "quantity": 1, "prorateAt": at, "orNothing": true, "metadata": map[string]string{"item": "large"}}
	if got := call[payments.Subscription](t, c, "subscription.update", up); got.Items[0].Price != big || got.CurrentPeriodEnd != was.CurrentPeriodEnd || got.Metadata["item"] != "large" || got.Invoice == was.Invoice {
		t.Fatalf("a dearer price now: %+v", got)
	}
	bill := get().Invoice
	if call[payments.Subscription](t, c, "subscription.update", up); get().Invoice != bill {
		t.Fatal("charged twice for one change")
	}
	if seen = call[payments.Preview](t, c, "subscription.preview", map[string]any{"id": id, "price": year, "prorateAt": at}); seen.AmountDue < 69000-6900 || seen.AmountDue > 69000-6700 {
		t.Fatalf("a preview of a year: %+v", seen)
	}
	// a smaller one waits, and can be taken back
	plan := map[string]any{"key": k + "-smaller", "id": id, "price": small, "metadata": map[string]string{"item": "small"}}
	if got := call[payments.Subscription](t, c, "subscription.plan", plan); got.Items[0].Price != big {
		t.Fatalf("a planned price began at once: %+v", got)
	}
	call[payments.Subscription](t, c, "subscription.plan", plan)
	for op, args := range map[string]map[string]any{
		"subscription.preview": {"id": id, "price": year, "prorateAt": at},
		"subscription.update":  {"key": k + "-more-of-it", "id": id, "quantity": 3},
	} {
		if _, err := c(op, args); Code(err) != connectors.CodeConflict {
			t.Fatalf("%s while a change is planned: %v", op, err)
		}
	}
	call[payments.Subscription](t, c, "subscription.plan", map[string]any{"key": k + "-back", "id": id})
	call[payments.Subscription](t, c, "subscription.plan", map[string]any{"key": k + "-back", "id": id})
	if o.Renew == nil {
		return
	}
	if err := o.Renew(id); err != nil {
		t.Fatal(err)
	}
	if got := get(); got.Items[0].Price != big {
		t.Fatalf("a change taken back was made: %+v", got)
	}
	plan["key"] = k + "-smaller-2"
	call[payments.Subscription](t, c, "subscription.plan", plan)
	if err := o.Renew(id); err != nil {
		t.Fatal(err)
	}
	if got := get(); got.Items[0].Price != small || got.Metadata["item"] != "small" || got.Status != "active" {
		t.Fatalf("a planned price did not begin: %+v", got)
	}
	// it goes on as any other
	if got := call[payments.Subscription](t, c, "subscription.update", map[string]any{"key": k + "-end-small", "id": id, "cancelAtPeriodEnd": true}); !got.CancelAtPeriodEnd {
		t.Fatalf("ended after a planned change: %+v", got)
	}
}
