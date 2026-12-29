package stripesim

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// The simulated fee of a payment: 2.9% and 30 cents, as Stripe charges in
// the United States, rounded to the cent.
func feeOf(amount int64) int64 { return (amount*29+500)/1000 + 30 }

// move adds one balance transaction. Its ids count on their own, so a
// test that knows the other objects' ids keeps them.
func (s *Sim) move(a *Account, typ, category string, amount, fee int64, currency, description string, source map[string]any) map[string]any {
	a.txns++
	now := s.now()
	t := map[string]any{"id": fmt.Sprintf("txn_%d", a.txns), "object": "balance_transaction", "type": typ, "reporting_category": category,
		"amount": amount, "fee": fee, "net": amount - fee, "currency": currency, "created": now.Unix(), "available_on": now.AddDate(0, 0, 2).Unix(),
		"description": nilIfEmpty(description), "source": nil, "status": "pending"}
	if source != nil {
		t["source"] = source["id"]
		a.objects[source["id"].(string)] = source
	}
	a.balance = append(a.balance, t)
	return t
}

// charged is the balance's side of a payment that was taken.
func (s *Sim) charged(a *Account, pi map[string]any) {
	amount := toInt(pi["amount_received"])
	if amount <= 0 {
		return
	}
	currency, _ := pi["currency"].(string)
	s.move(a, "charge", "charge", amount, feeOf(amount), currency, "", map[string]any{"id": fmt.Sprintf("ch_%d", a.txns+1), "object": "charge", "amount": amount, "currency": currency, "payment_intent": pi["id"]})
}

// Balance is what an account's transactions add up to.
func (s *Sim) Balance(key string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.account(key).left()
}

func (a *Account) left() int64 {
	var sum int64
	for _, t := range a.balance {
		sum += toInt(t["net"])
	}
	return sum
}

// currency is the balance's: that of its first transaction.
func (a *Account) currency() string {
	if len(a.balance) > 0 {
		return a.balance[0]["currency"].(string)
	}
	return "usd"
}

// Payout pays amount of the balance to the bank, all of it for 0.
func (s *Sim) Payout(key string, amount int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	left := a.left()
	if amount == 0 {
		amount = left
	}
	if amount <= 0 || amount > left {
		return fmt.Errorf("the balance is %d, so %d cannot be paid out", left, amount)
	}
	s.move(a, "payout", "payout", -amount, 0, a.currency(), "STRIPE PAYOUT", map[string]any{"id": fmt.Sprintf("po_%d", a.txns+1), "object": "payout", "amount": amount, "currency": a.currency()})
	return nil
}

// types are Stripe's transaction types of the categories Adjust takes.
var types = map[string]string{"fee": "stripe_fee", "dispute": "adjustment", "dispute_reversal": "adjustment", "payout_reversal": "payout_failure", "refund_failure": "refund_failure", "other_adjustment": "adjustment"}

// Adjust changes the balance as Stripe does on its own: a fee of its own
// (below 0), a dispute, a payout that came back.
func (s *Sim) Adjust(key, category string, amount int64, description string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	typ, ok := types[category]
	if !ok || amount == 0 {
		return fmt.Errorf("an adjustment is a fee, dispute, dispute_reversal, payout_reversal, refund_failure or other_adjustment of an amount that is not 0")
	}
	s.move(a, typ, category, amount, 0, a.currency(), description, nil)
	return nil
}

// listBalance answers /v1/balance_transactions, newest first.
func (s *Sim) listBalance(w http.ResponseWriter, a *Account, q url.Values) {
	limit := 10
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n <= 100 {
		limit = n
	}
	at := func(id string) int {
		for i, t := range a.balance {
			if t["id"] == id {
				return i
			}
		}
		return -1
	}
	lo, hi := 0, len(a.balance) // the transactions asked for, oldest first
	for _, c := range []string{"ending_before", "starting_after"} {
		if id := q.Get(c); id != "" {
			i := at(id)
			if i < 0 {
				missing(w, id)
				return
			}
			if c == "ending_before" {
				lo = i + 1
			} else {
				hi = i
			}
		}
	}
	if from, ok := num(q, "created[gte]"); ok {
		for lo < hi && toInt(a.balance[lo]["created"]) < from {
			lo++
		}
	}
	more := hi-lo > limit
	if more && q.Get("ending_before") != "" {
		hi = lo + limit // the page next to the cursor
	} else if more {
		lo = hi - limit
	}
	expand := false
	for _, e := range q["expand[]"] {
		expand = expand || e == "data.source"
	}
	data := []any{}
	for i := hi - 1; i >= lo; i-- {
		t := map[string]any{}
		for k, v := range a.balance[i] {
			t[k] = v
		}
		if id, ok := t["source"].(string); ok && expand {
			t["source"] = public(a.objects[id])
		}
		data = append(data, t)
	}
	reply(w, map[string]any{"object": "list", "data": data, "has_more": more, "url": "/v1/balance_transactions"})
}

// invoicePayments answers /v1/invoice_payments for one payment.
func (s *Sim) invoicePayments(w http.ResponseWriter, a *Account, q url.Values) {
	if in := q.Get("invoice"); in != "" && q.Get("payment[type]") == "" {
		data := []any{}
		for id, o := range a.objects {
			if o["object"] == "payment_intent" && o["_invoice"] == in {
				data = append(data, map[string]any{"id": "inpay_" + strings.TrimPrefix(in, "in_"), "object": "invoice_payment", "invoice": in, "status": "paid",
					"payment": map[string]any{"type": "payment_intent", "payment_intent": id}})
			}
		}
		reply(w, map[string]any{"object": "list", "data": data, "has_more": false, "url": "/v1/invoice_payments"})
		return
	}
	if q.Get("payment[type]") != "payment_intent" {
		invalid(w, "payment[type]", "Missing required param: payment[type].")
		return
	}
	data := []any{}
	if in, ok := a.objects[q.Get("payment[payment_intent]")]["_invoice"].(string); ok {
		data = append(data, map[string]any{"id": "inpay_" + strings.TrimPrefix(in, "in_"), "object": "invoice_payment", "invoice": in, "status": "paid",
			"payment": map[string]any{"type": "payment_intent", "payment_intent": q.Get("payment[payment_intent]")}})
	}
	reply(w, map[string]any{"object": "list", "data": data, "has_more": false, "url": "/v1/invoice_payments"})
}
