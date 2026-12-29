package stripesim

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
)

func (s *Sim) session(a *Account, id string) (map[string]any, error) {
	cs := a.objects[id]
	if cs == nil || cs["object"] != "checkout.session" {
		return nil, fmt.Errorf("no Checkout session %s", id)
	}
	if s.lapse(a, cs); cs["status"] != "open" {
		return nil, fmt.Errorf("the Checkout session %s is %s", id, cs["status"])
	}
	return cs, nil
}

// customerOf gives the session's customer, made from its email when it
// has none (as Checkout does).
func (s *Sim) customerOf(a *Account, cs map[string]any) string {
	if c, ok := cs["customer"].(string); ok && c != "" {
		return c
	}
	email, _ := cs["customer_email"].(string)
	c := map[string]any{"id": a.id("cus"), "object": "customer", "email": email, "name": "", "metadata": map[string]any{}, "created": s.now().Unix()}
	a.objects[c["id"].(string)] = c
	cs["customer"] = c["id"]
	if cs["customer_details"] == nil {
		if email == "" {
			email = "buyer@example.test"
		}
		cs["customer_details"] = map[string]any{"email": email}
	}
	return c["id"].(string)
}

// Buyer is what a customer types on Stripe's page. Left out, they give what
// the page asks for: an address in the first country it can be sent to and
// the first way of sending it.
type Buyer struct {
	Email, Name, Phone string
	Country, State     string
	Option             string // a shipping option's reference or name
	// Card is the card's number as far as the simulator tells one from
	// another: the same text is the same card. "refuses" at its end makes one
	// that lets nothing be charged later.
	Card string
}

// TexasTax is what the simulator's Stripe Tax charges in Texas, per 10,000;
// everywhere else it is nothing, as where nobody is registered.
const TexasTax = 825

// tell fills in what the customer typed: who they are, where it goes, what
// sending it costs and, with automatic tax, the tax.
func (s *Sim) tell(cs map[string]any, b Buyer) error {
	countries, _ := cs["_countries"].([]string)
	rates, _ := cs["_rates"].([]map[string]any)
	if b.Country == "" {
		b.Country = "US"
		if len(countries) > 0 {
			b.Country = countries[0]
		}
	}
	if b.State == "" && b.Country == "US" {
		b.State = "OR"
	}
	if b.Name == "" {
		b.Name = "Pat Buyer"
	}
	if b.Email != "" && cs["customer_email"] == nil {
		cs["customer_email"] = b.Email
	}
	at := map[string]any{"line1": "1 Main St", "line2": nil, "city": "Springfield", "state": b.State, "postal_code": "78701", "country": b.Country}
	email, _ := cs["customer_email"].(string)
	if email == "" {
		email = "buyer@example.test"
	}
	cs["customer_details"] = map[string]any{"email": email, "name": b.Name, "phone": nilIfEmpty(b.Phone), "address": at}
	shipping := int64(0)
	if len(countries) > 0 {
		if !slices.Contains(countries, b.Country) {
			return fmt.Errorf("it is not sent to %s", b.Country)
		}
		cs["collected_information"] = map[string]any{"shipping_details": map[string]any{"name": b.Name, "address": at}}
	}
	if len(rates) > 0 {
		chosen := rates[0]
		if b.Option != "" {
			i := slices.IndexFunc(rates, func(r map[string]any) bool {
				return r["display_name"] == b.Option || r["metadata"].(map[string]any)["reference"] == b.Option
			})
			if i < 0 {
				return fmt.Errorf("there is no way of sending it called %q", b.Option)
			}
			chosen = rates[i]
		}
		shipping = toInt(chosen["fixed_amount"].(map[string]any)["amount"])
		cs["shipping_cost"] = map[string]any{"amount_subtotal": shipping, "amount_tax": int64(0), "amount_total": shipping, "shipping_rate": chosen["id"]}
	}
	sub, tax := toInt(cs["amount_subtotal"]), int64(0)
	if auto := cs["automatic_tax"].(map[string]any); auto["enabled"] == true {
		auto["status"] = "complete"
		if b.Country == "US" && b.State == "TX" {
			tax = ((sub+shipping)*TexasTax + 5000) / 10000
		}
	}
	coupon, _ := cs["_coupon"].(map[string]any)
	off := percentOf(sub, coupon)
	cs["total_details"] = map[string]any{"amount_discount": off, "amount_shipping": shipping, "amount_tax": tax}
	cs["amount_total"] = sub - off + shipping + tax
	return nil
}

// Pay pays an open Checkout session as its customer would on Stripe's
// page: payment mode makes a succeeded payment intent; subscription mode
// makes the subscription (trialing when it has a trial) and its first
// invoice, paid. The events are those Stripe sends, in its order.
func (s *Sim) Pay(key, id string) error { return s.PayAs(key, id, Buyer{}) }

// PayAs is Pay by a customer who types these things on the page.
func (s *Sim) PayAs(key, id string, b Buyer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	cs, err := s.session(a, id)
	if err != nil {
		return err
	}
	if err := s.tell(cs, b); err != nil {
		return err
	}
	cust := s.customerOf(a, cs)
	now := s.now()
	total := toInt(cs["amount_total"])
	cur, _ := cs["currency"].(string)
	meta := cs["metadata"]
	if cs["mode"] == "payment" {
		pi := map[string]any{"id": a.id("pi"), "object": "payment_intent", "status": "succeeded", "amount": total, "amount_received": total, "currency": cur, "customer": cust, "metadata": meta}
		a.objects[pi["id"].(string)] = pi
		cs["payment_intent"] = pi["id"]
		cs["status"], cs["payment_status"] = "complete", "paid"
		s.charged(a, pi)
		s.event(a, "payment_intent.succeeded", pi)
		s.event(a, "checkout.session.completed", public(cs))
		return nil
	}
	trial := toInt(cs["_trial"])
	start := now
	end := start.AddDate(0, 1, 0)
	status := "active"
	var trialEnd any
	if trial > 0 {
		status = "trialing"
		end = start.AddDate(0, 0, int(trial))
		trialEnd = end.Unix()
	}
	sid := a.id("sub")
	var items []map[string]any
	for _, l := range cs["_lines"].([]map[string]any) {
		pr := a.objects[l["price"].(string)]
		items = append(items, map[string]any{"id": a.id("si"), "object": "subscription_item", "price": pr, "quantity": l["quantity"], "subscription": sid,
			"current_period_start": start.Unix(), "current_period_end": end.Unix()})
	}
	sub := map[string]any{"id": sid, "object": "subscription", "status": status, "customer": cust, "items": map[string]any{"object": "list", "data": items},
		"cancel_at_period_end": false, "trial_end": trialEnd, "metadata": meta, "created": now.Unix(), "discounts": []any{}, "default_payment_method": s.method(a, cust, b.Card)}
	if c, _ := cs["_coupon"].(map[string]any); c != nil {
		s.discount(a, sub, c, now)
	}
	a.objects[sid] = sub
	paid := total
	if trial > 0 {
		paid = 0
	}
	inv := s.invoice(a, sub, cust, cur, paid, start, end, true)
	cs["subscription"], cs["invoice"] = sid, inv["id"]
	cs["status"], cs["payment_status"] = "complete", "paid"
	if trial > 0 {
		cs["payment_status"] = "no_payment_required"
	}
	s.event(a, "customer.subscription.created", public(sub))
	s.event(a, "invoice.paid", inv)
	s.event(a, "checkout.session.completed", public(cs))
	return nil
}

// method is the card a customer gave, kept for what is charged later.
func (s *Sim) method(a *Account, cust, card string) string {
	if card == "" {
		card = cust // nobody else's
	}
	sum := sha256.Sum256([]byte(card))
	id := a.id("pm")
	a.objects[id] = map[string]any{"id": id, "object": "payment_method", "type": "card", "customer": cust, "_refuses": strings.HasSuffix(card, "refuses"),
		"card": map[string]any{"fingerprint": hex.EncodeToString(sum[:8]), "funding": "credit", "brand": "visa", "last4": "4242"}}
	return id
}

func (s *Sim) invoice(a *Account, sub map[string]any, cust, cur string, amount int64, start, end time.Time, paid bool) map[string]any {
	a.n++
	inv := map[string]any{"id": fmt.Sprintf("in_%d", a.n), "object": "invoice", "number": fmt.Sprintf("SIM-%04d", a.n), "customer": cust, "currency": cur,
		"amount_due": amount, "amount_paid": 0, "status": "open", "hosted_invoice_url": s.base() + "/i/" + fmt.Sprint(a.n),
		"parent":       map[string]any{"type": "subscription_details", "subscription_details": map[string]any{"subscription": sub["id"]}},
		"period_start": start.Unix(), "period_end": end.Unix(), "status_transitions": map[string]any{"paid_at": nil}}
	if paid {
		inv["status"], inv["amount_paid"] = "paid", amount
		inv["status_transitions"] = map[string]any{"paid_at": s.now().Unix()}
		if amount > 0 {
			pi := map[string]any{"id": "pi_" + inv["id"].(string), "object": "payment_intent", "status": "succeeded", "amount": amount, "amount_received": amount,
				"currency": cur, "customer": cust, "metadata": map[string]any{}, "_invoice": inv["id"]}
			a.objects[pi["id"].(string)] = pi
			s.charged(a, pi)
		}
	}
	a.objects[inv["id"].(string)] = inv
	sub["latest_invoice"] = inv["id"]
	return inv
}

// FailPayment declines a payment-mode session's card: its payment intent
// waits for another payment method and the session stays open.
func (s *Sim) FailPayment(key, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	cs, err := s.session(a, id)
	if err != nil {
		return err
	}
	if cs["mode"] != "payment" { // nothing is made until a card is taken
		return nil
	}
	cust := s.customerOf(a, cs)
	pi := map[string]any{"id": a.id("pi"), "object": "payment_intent", "status": "requires_payment_method", "amount": cs["amount_total"], "amount_received": int64(0),
		"currency": cs["currency"], "customer": cust, "metadata": cs["metadata"],
		"last_payment_error": map[string]any{"type": "card_error", "code": "card_declined", "message": "Your card was declined."}}
	a.objects[pi["id"].(string)] = pi
	cs["payment_intent"] = pi["id"]
	s.event(a, "payment_intent.payment_failed", pi)
	return nil
}

// Expire expires an open Checkout session.
func (s *Sim) Expire(key, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	cs, err := s.session(a, id)
	if err != nil {
		return err
	}
	s.expire(a, cs)
	return nil
}

func (s *Sim) expire(a *Account, cs map[string]any) {
	cs["status"], cs["url"] = "expired", nil
	s.event(a, "checkout.session.expired", public(cs))
}

// lapse expires an open session whose time is over, as Stripe does by
// itself.
func (s *Sim) lapse(a *Account, cs map[string]any) {
	if cs["status"] == "open" && s.now().Unix() >= toInt(cs["expires_at"]) {
		s.expire(a, cs)
	}
}

func (s *Sim) subscription(a *Account, id string) (map[string]any, error) {
	sub := a.objects[id]
	if sub == nil || sub["object"] != "subscription" {
		return nil, fmt.Errorf("no subscription %s", id)
	}
	if sub["status"] == "canceled" {
		return nil, fmt.Errorf("the subscription %s is canceled", id)
	}
	return sub, nil
}

// renew moves a subscription to its next period, its invoice paid or not.
func (s *Sim) renew(key, id string, paid bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	sub, err := s.subscription(a, id)
	if err != nil {
		return err
	}
	if sub["cancel_at_period_end"] == true || toInt(sub["cancel_at"]) != 0 {
		sub["status"] = "canceled"
		s.event(a, "customer.subscription.deleted", public(sub))
		return nil
	}
	s.next(a, sub, paid)
	s.event(a, "customer.subscription.updated", public(sub))
	return nil
}

// next begins a subscription's next period, with its invoice.
func (s *Sim) next(a *Account, sub map[string]any, paid bool) {
	items := sub["items"].(map[string]any)["data"].([]map[string]any)
	var amount int64
	cur := ""
	var start, end time.Time
	for _, it := range items {
		pr := it["price"].(map[string]any)
		amount += toInt(pr["unit_amount"]) * toInt(it["quantity"])
		cur = pr["currency"].(string)
		start = time.Unix(toInt(it["current_period_end"]), 0).UTC()
		rec := pr["recurring"].(map[string]any)
		n := int(toInt(rec["interval_count"]))
		switch rec["interval"] {
		case "day":
			end = start.AddDate(0, 0, n)
		case "week":
			end = start.AddDate(0, 0, 7*n)
		case "year":
			end = start.AddDate(n, 0, 0)
		default:
			end = start.AddDate(0, n, 0)
		}
		it["current_period_start"], it["current_period_end"] = start.Unix(), end.Unix()
	}
	// a discount is off the bills made before its months are over
	if c, _ := sub["_coupon"].(map[string]any); c != nil {
		if start.Unix() < toInt(sub["_couponEnd"]) {
			amount -= percentOf(amount, c)
		} else {
			sub["discounts"], sub["_coupon"], sub["_couponEnd"] = []any{}, nil, nil
		}
	}
	inv := s.invoice(a, sub, sub["customer"].(string), cur, amount, start, end, paid)
	if paid {
		sub["status"] = "active"
		s.event(a, "invoice.paid", inv)
	} else {
		sub["status"] = "past_due"
		s.event(a, "invoice.payment_failed", inv)
	}
}

// Renew starts a subscription's next period with its invoice paid (or
// ends it, when it cancels at the end of the period).
func (s *Sim) Renew(key, id string) error { return s.renew(key, id, true) }

// FailRenewal starts the next period with its invoice unpaid: the
// subscription is past due.
func (s *Sim) FailRenewal(key, id string) error { return s.renew(key, id, false) }

// TrialLeft moves the end of a trial to left from now, as time passing would.
func (s *Sim) TrialLeft(key, id string, left time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	sub, err := s.subscription(a, id)
	if err != nil {
		return err
	}
	if sub["status"] != "trialing" {
		return fmt.Errorf("the subscription %s is not in a trial", id)
	}
	end := s.now().Add(left).Unix()
	sub["trial_end"] = end
	for _, it := range sub["items"].(map[string]any)["data"].([]map[string]any) {
		it["current_period_end"] = end
	}
	if toInt(sub["cancel_at"]) != 0 {
		sub["cancel_at"] = end
	}
	s.event(a, "customer.subscription.updated", public(sub))
	return nil
}

// PortalCancel is the customer canceling a subscription in the portal, which
// keeps when it ends rather than that it does.
func (s *Sim) PortalCancel(key, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	sub, err := s.subscription(a, id)
	if err != nil {
		return err
	}
	sub["cancel_at"] = sub["items"].(map[string]any)["data"].([]map[string]any)[0]["current_period_end"]
	s.event(a, "customer.subscription.updated", public(sub))
	return nil
}

// PortalCard is the customer giving another card in the portal, which is
// then their own and no subscription's.
func (s *Sim) PortalCard(key, customer, card, last4 string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	c := a.objects[customer]
	if c == nil {
		return fmt.Errorf("no such customer: %s", customer)
	}
	id := s.method(a, customer, card)
	a.objects[id]["card"].(map[string]any)["last4"] = last4
	c["invoice_settings"] = map[string]any{"default_payment_method": id}
	return nil
}
