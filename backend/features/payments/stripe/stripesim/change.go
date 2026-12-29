package stripesim

import (
	"cmp"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Changing a subscription's price: what it costs now, and schedules, which
// change it when the paid period ends.

func text(v any) string { s, _ := v.(string); return s }

// after is when a period of a price that begins at start ends.
func after(start time.Time, price map[string]any) time.Time {
	rec, _ := price["recurring"].(map[string]any)
	n := int(max(toInt(rec["interval_count"]), 1))
	switch rec["interval"] {
	case "day":
		return start.AddDate(0, 0, n)
	case "week":
		return start.AddDate(0, 0, 7*n)
	case "year":
		return start.AddDate(n, 0, 0)
	}
	return start.AddDate(0, n, 0)
}

func interval(price map[string]any) any {
	rec, _ := price["recurring"].(map[string]any)
	return rec["interval"]
}

// change is what changing a subscription's one item to a price at a time
// makes: the lines of its bill, and its period.
type change struct {
	lines      []any
	total      int64
	start, end int64
	cur        string
}

// changing works it out, prefix being where the fields are.
func (s *Sim) changing(a *Account, sub map[string]any, f url.Values, prefix func(string) string, plain bool) (c change, param string) {
	it := sub["items"].(map[string]any)["data"].([]map[string]any)[0]
	pr := a.objects[f.Get(prefix("items][0][price"))]
	if pr == nil || pr["object"] != "price" {
		return c, "items[0][price]"
	}
	was := it["price"].(map[string]any)
	q, ok := num(f, prefix("items][0][quantity"))
	if !ok {
		q = toInt(it["quantity"])
	}
	from, to := toInt(it["current_period_start"]), toInt(it["current_period_end"])
	at, ok := num(f, prefix("proration_date"))
	if !ok {
		at = s.now().Unix()
	}
	if at < from || at > to {
		return c, "proration_date"
	}
	c.cur, c.start, c.end = text(pr["currency"]), from, to
	coupon, _ := sub["_coupon"].(map[string]any)
	if coupon != nil && at >= toInt(sub["_couponEnd"]) {
		coupon = nil
	}
	then := coupon
	if plain {
		then = nil
	}
	line := func(amount, off int64, prorated bool, start int64) {
		c.total += amount - off
		l := map[string]any{"amount": amount, "discount_amounts": []any{}, "period": map[string]any{"start": start},
			"parent": map[string]any{"subscription_item_details": map[string]any{"proration": prorated}}}
		if off != 0 {
			l["discount_amounts"] = []any{map[string]any{"amount": off}}
		}
		c.lines = append(c.lines, l)
	}
	share := func(amount int64, coupon map[string]any) int64 {
		amount -= percentOf(amount, coupon)
		return int64(math.Round(float64(amount) * float64(to-at) / float64(to-from)))
	}
	line(-share(toInt(was["unit_amount"])*toInt(it["quantity"]), coupon), 0, true, at)
	if full := toInt(pr["unit_amount"]) * q; interval(was) == interval(pr) {
		line(share(full, then), 0, true, at)
	} else {
		c.start, c.end = at, after(time.Unix(at, 0).UTC(), pr).Unix()
		line(full, percentOf(full, then), false, at)
	}
	return c, ""
}

func (s *Sim) preview(w http.ResponseWriter, a *Account, f url.Values) {
	sub := a.objects[f.Get("subscription")]
	if sub == nil || sub["object"] != "subscription" {
		missing(w, f.Get("subscription"))
		return
	}
	c, param := s.changing(a, sub, f, func(k string) string { return "subscription_details[" + k + "]" }, f.Has("discounts"))
	if param != "" {
		invalid(w, "subscription_details["+param+"]", "It cannot be previewed.")
		return
	}
	// as Stripe may, the bill after it too
	if c.end == toInt(sub["items"].(map[string]any)["data"].([]map[string]any)[0]["current_period_end"]) {
		c.lines = append(c.lines, map[string]any{"amount": int64(99999), "discount_amounts": []any{}, "period": map[string]any{"start": c.end},
			"parent": map[string]any{"subscription_item_details": map[string]any{"proration": false}}})
	}
	reply(w, map[string]any{"object": "invoice", "currency": c.cur, "amount_due": c.total, "lines": map[string]any{"object": "list", "data": c.lines}})
}

// changeNow charges a change's difference, or answers why not.
func (s *Sim) changeNow(w http.ResponseWriter, a *Account, sub map[string]any, f url.Values) bool {
	c, param := s.changing(a, sub, f, func(k string) string {
		if head, rest, ok := strings.Cut(k, "]"); ok {
			return head + rest + "]"
		}
		return k
	}, f.Has("discounts"))
	if param != "" {
		invalid(w, param, "It cannot be changed to that.")
		return false
	}
	pm := a.card(sub)
	refused := c.total > 0 && (pm == nil || pm["_refuses"] == true)
	if refused && f.Get("payment_behavior") == "error_if_incomplete" {
		fail(w, 402, "card_error", "card_declined", "Your card was declined.", "")
		return false
	}
	it := sub["items"].(map[string]any)["data"].([]map[string]any)[0]
	it["current_period_start"], it["current_period_end"] = c.start, c.end
	inv := s.invoice(a, sub, text(sub["customer"]), c.cur, max(c.total, 0), time.Unix(c.start, 0), time.Unix(c.end, 0), !refused)
	if refused {
		s.event(a, "invoice.payment_failed", inv)
	} else {
		s.event(a, "invoice.paid", inv)
	}
	return true
}

// waits tells whether a schedule has a phase to come.
func waits(sch map[string]any) bool { return sch != nil && sch["_next"] != nil }

func (s *Sim) schedules(w http.ResponseWriter, r *http.Request, a *Account, p []string, f url.Values) {
	if len(p) == 1 && r.Method == "POST" {
		sub := a.objects[f.Get("from_subscription")]
		if sub == nil || sub["object"] != "subscription" {
			missing(w, f.Get("from_subscription"))
			return
		}
		if text(sub["schedule"]) != "" {
			invalid(w, "from_subscription", "You cannot migrate a subscription that is already attached to a schedule: `"+text(sub["schedule"])+"`.")
			return
		}
		it := sub["items"].(map[string]any)["data"].([]map[string]any)[0]
		discounts := []any{}
		if ds, _ := sub["discounts"].([]any); len(ds) > 0 {
			discounts = append(discounts, map[string]any{"discount": ds[0], "coupon": nil})
		}
		phase := map[string]any{"start_date": it["current_period_start"], "end_date": it["current_period_end"], "discounts": discounts,
			"items": []any{map[string]any{"price": it["price"].(map[string]any)["id"], "quantity": it["quantity"]}}}
		id := a.id("sub_sched")
		o := map[string]any{"id": id, "object": "subscription_schedule", "status": "active", "subscription": sub["id"], "end_behavior": "release",
			"phases": []any{phase}, "current_phase": map[string]any{"start_date": phase["start_date"], "end_date": phase["end_date"]}}
		a.objects[id], sub["schedule"] = o, id
		reply(w, public(o))
		return
	}
	var o map[string]any
	if len(p) > 1 {
		o = a.objects[p[1]]
	}
	if o == nil || o["object"] != "subscription_schedule" {
		missing(w, strings.Join(p[1:], "/"))
		return
	}
	sub := a.objects[text(o["subscription"])]
	switch {
	case len(p) == 2 && r.Method == "GET":
		reply(w, public(o))
	case o["status"] != "active":
		invalid(w, "", "You cannot change a subscription schedule that is `"+text(o["status"])+"`.")
	case len(p) == 3 && p[2] == "release" && r.Method == "POST":
		o["status"], o["current_phase"], o["_next"], sub["schedule"] = "released", nil, nil, nil
		s.event(a, "customer.subscription.updated", public(sub))
		reply(w, public(o))
	case len(p) == 2 && r.Method == "POST":
		now := o["current_phase"].(map[string]any)
		if start, _ := num(f, "phases[0][start_date]"); start != toInt(now["start_date"]) {
			invalid(w, "phases[0][start_date]", "You can not modify the start date of the current phase.")
			return
		}
		pr := a.objects[f.Get("phases[1][items][0][price]")]
		if pr == nil || f.Get("phases[1][duration][interval]") == "" {
			invalid(w, "phases[1]", "The next phase needs a price and a duration.")
			return
		}
		// what is left out of the phase that runs is unset
		if ds, _ := sub["discounts"].([]any); len(ds) > 0 && f.Get("phases[0][discounts][0][discount]") != text(ds[0]) {
			sub["discounts"], sub["_coupon"], sub["_couponEnd"] = []any{}, nil, nil
		}
		q, _ := num(f, "phases[1][items][0][quantity]")
		end, _ := num(f, "phases[0][end_date]")
		now["end_date"] = end
		first := o["phases"].([]any)[0].(map[string]any)
		first["end_date"] = end
		o["phases"] = []any{first, map[string]any{"start_date": end, "end_date": after(time.Unix(end, 0).UTC(), pr).Unix(), "discounts": []any{},
			"items": []any{map[string]any{"price": pr["id"], "quantity": q}}}}
		o["_next"] = map[string]any{"price": pr, "quantity": cmp.Or(q, 1), "metadata": metadata(f, "phases[1][metadata]"), "plain": f.Has("phases[1][discounts]")}
		s.event(a, "customer.subscription.updated", public(sub))
		reply(w, public(o))
	default:
		fail(w, 404, "invalid_request_error", "", "Unrecognized request URL", "")
	}
}

// turn gives a subscription whose period is over what its schedule holds
// for the next, or lets it go when that was the last.
func (s *Sim) turn(a *Account, sub map[string]any) {
	o := a.objects[text(sub["schedule"])]
	if o == nil {
		return
	}
	next, _ := o["_next"].(map[string]any)
	if next == nil {
		o["status"], o["current_phase"], sub["schedule"] = "released", nil, nil
		return
	}
	it := sub["items"].(map[string]any)["data"].([]map[string]any)[0]
	it["price"], it["quantity"], o["_next"] = next["price"], next["quantity"], nil
	last := o["phases"].([]any)[1].(map[string]any)
	o["current_phase"] = map[string]any{"start_date": last["start_date"], "end_date": last["end_date"]}
	if next["plain"] == true {
		sub["discounts"], sub["_coupon"], sub["_couponEnd"] = []any{}, nil, nil
	}
	merge(sub, next["metadata"].(map[string]any))
}

// merge puts keys on a subscription's metadata, an empty one taking its key
// away; the map is its own, not the session's it came from.
func merge(sub, keys map[string]any) {
	out := map[string]any{}
	if m, ok := sub["metadata"].(map[string]any); ok {
		for k, v := range m {
			out[k] = v
		}
	}
	for k, v := range keys {
		if out[k] = v; v == "" {
			delete(out, k)
		}
	}
	sub["metadata"] = out
}
