// Package stripesim is a stand-in for Stripe's REST API (forge 55b),
// written from Stripe's API reference for the requests stripe.api makes:
// customers, products, prices, Checkout sessions, payment intents,
// refunds, invoices, subscriptions, portal sessions, webhook endpoints
// and events, in the API version stripe.api pins (a subscription's
// period on its items, an invoice's subscription under parent). It keeps
// one account per secret key, honours Idempotency-Key (the same key with
// other parameters is an idempotency_error), lists events newest first
// with ending_before, and signs what it pushes to webhook endpoints with
// the Stripe-Signature scheme.
//
// What a customer does on Stripe's pages is driven by the control
// methods: Pay, FailPayment and Expire a Checkout session, Renew and
// FailRenewal a subscription's period, and Fault the next requests.
package stripesim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors/hooks/verify"
)

// Push is one event sent to a webhook endpoint.
type Push struct {
	URL    string
	Header http.Header
	Body   []byte
}

// Sim is the simulated Stripe.
type Sim struct {
	// Now is the clock (time.Now when nil).
	Now func() time.Time
	// Deliver sends a push; when nil pushes are only kept (Pushes).
	Deliver func(Push)
	// Base is the address its pages (Checkout, portal) are given under.
	Base string

	mu       sync.Mutex
	accounts map[string]*Account
	faults   []*fault
}

// New makes a simulator.
func New() *Sim { return &Sim{accounts: map[string]*Account{}} }

type fault struct {
	key          string // "" for every account
	method, path string
	status       int
	typ, message string
	left         int
}

// Account is one Stripe account's objects.
type Account struct {
	Key      string
	n        int
	objects  map[string]map[string]any // id → object, kept as Stripe's JSON shape
	events   []map[string]any          // oldest first
	balance  []map[string]any          // balance transactions, oldest first
	txns     int
	idem     map[string]idem
	pushes   []Push
	webhooks map[string]map[string]any
}

type idem struct {
	method, path, params string
	status               int
	body                 []byte
}

func (s *Sim) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Sim) base() string {
	if s.Base != "" {
		return strings.TrimRight(s.Base, "/")
	}
	return "https://checkout.stripe.test"
}

// Account gives the account a secret key opens, made on first use.
func (s *Sim) Account(key string) *Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.account(key)
}

func (s *Sim) account(key string) *Account {
	a := s.accounts[key]
	if a == nil {
		a = &Account{Key: key, objects: map[string]map[string]any{}, idem: map[string]idem{}, webhooks: map[string]map[string]any{}}
		s.accounts[key] = a
	}
	return a
}

// ValidKey is what the simulator takes as a secret key: sk_test_…,
// sk_live_… or rk_….
func ValidKey(k string) bool {
	return strings.HasPrefix(k, "sk_test_") || strings.HasPrefix(k, "sk_live_") || strings.HasPrefix(k, "rk_")
}

func (a *Account) id(prefix string) string {
	a.n++
	return prefix + "_" + strconv.Itoa(a.n)
}

// Object is a copy of an object by id (nil when there is none).
func (s *Sim) Object(key, id string) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.account(key).objects[id]
	if o == nil {
		return nil
	}
	raw, _ := json.Marshal(o)
	var c map[string]any
	_ = json.Unmarshal(raw, &c)
	return c
}

// Events are the account's event types, oldest first.
func (s *Sim) Events(key string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, e := range s.account(key).events {
		out = append(out, e["type"].(string))
	}
	return out
}

// Pushes takes the pushes kept so far.
func (s *Sim) Pushes(key string) []Push {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	out := a.pushes
	a.pushes = nil
	return out
}

// Fault makes the next n requests whose method and path start with these
// fail with status (429, 500, 402 card_error…).
func (s *Sim) Fault(method, path string, status, n int, typ, message string) {
	s.FaultFor("", method, path, status, n, typ, message)
}

// FaultFor is Fault for one account's key only.
func (s *Sim) FaultFor(key, method, path string, status, n int, typ, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faults = append(s.faults, &fault{key: key, method: method, path: path, status: status, typ: typ, message: message, left: n})
}

// event records an event and pushes it to the endpoints listening.
func (s *Sim) event(a *Account, typ string, obj map[string]any) {
	raw, _ := json.Marshal(obj)
	var snap map[string]any
	_ = json.Unmarshal(raw, &snap)
	e := map[string]any{"id": a.id("evt"), "object": "event", "type": typ, "created": s.now().Unix(), "api_version": "2026-11-18.endive",
		"livemode": strings.HasPrefix(a.Key, "sk_live_"), "data": map[string]any{"object": snap}}
	a.events = append(a.events, e)
	body, _ := json.Marshal(e)
	ids := make([]string, 0, len(a.webhooks))
	for id := range a.webhooks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		w := a.webhooks[id]
		if !listens(w, typ) {
			continue
		}
		p := Push{URL: w["url"].(string), Header: verify.Sign(verify.Stripe, w["secret"].(string), body, s.now()), Body: body}
		p.Header.Set("Content-Type", "application/json")
		if s.Deliver != nil {
			go s.Deliver(p)
		} else {
			a.pushes = append(a.pushes, p)
		}
	}
}

func listens(w map[string]any, typ string) bool {
	for _, e := range w["enabled_events"].([]string) {
		if e == "*" || e == typ {
			return true
		}
	}
	return false
}

func fail(w http.ResponseWriter, status int, typ, code, message, param string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	e := map[string]any{"type": typ, "message": message}
	if code != "" {
		e["code"] = code
	}
	if param != "" {
		e["param"] = param
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"error": e})
}

func missing(w http.ResponseWriter, id string) {
	fail(w, 404, "invalid_request_error", "resource_missing", fmt.Sprintf("No such object: '%s'", id), "id")
}

func invalid(w http.ResponseWriter, param, message string) {
	fail(w, 400, "invalid_request_error", "parameter_missing", message, param)
}

// ServeHTTP answers the API.
func (s *Sim) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ValidKey(key) {
		fail(w, 401, "invalid_request_error", "", "Invalid API Key provided", "")
		return
	}
	if err := r.ParseForm(); err != nil {
		invalid(w, "", err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, f := range s.faults {
		if f.left > 0 && (f.key == "" || f.key == key) && r.Method == f.method && strings.HasPrefix(r.URL.Path, f.path) {
			f.left--
			if f.left == 0 {
				s.faults = append(s.faults[:i], s.faults[i+1:]...)
			}
			fail(w, f.status, f.typ, "", f.message, "")
			return
		}
	}
	a := s.account(key)
	ik := r.Header.Get("Idempotency-Key")
	if ik != "" && r.Method != http.MethodGet {
		params := r.PostForm.Encode()
		if prev, ok := a.idem[ik]; ok {
			if prev.method != r.Method || prev.path != r.URL.Path || prev.params != params {
				fail(w, 400, "idempotency_error", "", "Keys for idempotent requests can only be used with the same parameters they were first used with.", "")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Idempotent-Replayed", "true")
			w.WriteHeader(prev.status)
			_, _ = w.Write(prev.body)
			return
		}
		rec := &recorder{header: http.Header{}}
		s.route(rec, r, a)
		if rec.status < 500 {
			a.idem[ik] = idem{method: r.Method, path: r.URL.Path, params: params, status: rec.status, body: rec.body}
		}
		for k, v := range rec.header {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.status)
		_, _ = w.Write(rec.body)
		return
	}
	s.route(w, r, a)
}

type recorder struct {
	header http.Header
	status int
	body   []byte
}

func (r *recorder) Header() http.Header { return r.header }
func (r *recorder) WriteHeader(s int)   { r.status = s }
func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = 200
	}
	r.body = append(r.body, b...)
	return len(b), nil
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	_ = json.NewEncoder(w).Encode(v)
}

func metadata(f url.Values, prefix string) map[string]any {
	m := map[string]any{}
	for k, v := range f {
		if strings.HasPrefix(k, prefix+"[") && strings.HasSuffix(k, "]") && strings.Count(k, "[") == strings.Count(prefix, "[")+1 {
			m[k[len(prefix)+1:len(k)-1]] = v[0]
		}
	}
	return m
}

func num(f url.Values, k string) (int64, bool) {
	v := f.Get(k)
	if v == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil
}

func (s *Sim) route(w http.ResponseWriter, r *http.Request, a *Account) {
	p := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(p) < 2 || p[0] != "v1" {
		fail(w, 404, "invalid_request_error", "", "Unrecognized request URL", "")
		return
	}
	p = p[1:]
	f := r.Form
	get := func(id, object string) {
		o := a.objects[id]
		if o == nil || o["object"] != object {
			missing(w, id)
			return
		}
		reply(w, public(o))
	}
	switch {
	case r.Method == "GET" && p[0] == "balance":
		reply(w, map[string]any{"object": "balance", "livemode": strings.HasPrefix(a.Key, "sk_live_"), "available": []any{map[string]any{"amount": a.left(), "currency": a.currency()}}})
	case p[0] == "balance_transactions" && len(p) == 1 && r.Method == "GET":
		s.listBalance(w, a, r.URL.Query())
	case p[0] == "invoice_payments" && len(p) == 1 && r.Method == "GET":
		s.invoicePayments(w, a, r.URL.Query())
	case p[0] == "customers" && len(p) == 1 && r.Method == "POST":
		c := map[string]any{"id": a.id("cus"), "object": "customer", "email": f.Get("email"), "name": f.Get("name"), "metadata": metadata(f, "metadata"), "created": s.now().Unix()}
		a.objects[c["id"].(string)] = c
		reply(w, c)
	case p[0] == "customers" && len(p) == 2 && r.Method == "GET":
		get(p[1], "customer")
	case p[0] == "customers" && len(p) == 2 && r.Method == "POST":
		c, method := a.objects[p[1]], f.Get("invoice_settings[default_payment_method]")
		if c == nil || c["object"] != "customer" {
			missing(w, p[1])
			return
		}
		if method != "" {
			if a.objects[method] == nil {
				missing(w, method)
				return
			}
			c["invoice_settings"] = map[string]any{"default_payment_method": method}
		}
		reply(w, public(c))
	case p[0] == "products" && len(p) == 1 && r.Method == "POST":
		if f.Get("name") == "" {
			invalid(w, "name", "Missing required param: name.")
			return
		}
		o := map[string]any{"id": a.id("prod"), "object": "product", "name": f.Get("name"), "description": f.Get("description"), "active": true}
		a.objects[o["id"].(string)] = o
		reply(w, o)
	case p[0] == "prices" && len(p) == 1 && r.Method == "POST":
		s.createPrice(w, a, f)
	case p[0] == "coupons" && len(p) == 1 && r.Method == "POST":
		s.createCoupon(w, a, f)
	case p[0] == "checkout" && len(p) == 2 && p[1] == "sessions" && r.Method == "POST":
		s.createSession(w, a, f)
	case p[0] == "checkout" && len(p) == 3 && p[1] == "sessions" && r.Method == "GET":
		s.getSession(w, r, a, p[2])
	case p[0] == "checkout" && len(p) == 4 && p[1] == "sessions" && p[3] == "expire" && r.Method == "POST":
		cs := a.objects[p[2]]
		if cs == nil || cs["object"] != "checkout.session" {
			missing(w, p[2])
			return
		}
		if s.lapse(a, cs); cs["status"] != "open" {
			fail(w, 400, "invalid_request_error", "", fmt.Sprintf("Only Checkout Sessions with a status in [\"open\"] can be expired. This Checkout Session has a status of %s.", cs["status"]), "session")
			return
		}
		s.expire(a, cs)
		reply(w, public(cs))
	case p[0] == "payment_method_domains" && len(p) == 1 && r.Method == "POST":
		name := f.Get("domain_name")
		if name == "" {
			invalid(w, "domain_name", "Missing required param: domain_name.")
			return
		}
		o := map[string]any{"id": "pmd_" + name, "object": "payment_method_domain", "domain_name": name, "enabled": true}
		a.objects["pmd_"+name] = o // registering one again gives the one there is
		reply(w, o)
	case p[0] == "payment_intents" && len(p) == 2 && r.Method == "GET":
		get(p[1], "payment_intent")
	case p[0] == "refunds" && len(p) == 1 && r.Method == "POST":
		s.createRefund(w, a, f)
	case p[0] == "invoices" && len(p) == 2 && p[1] == "create_preview" && r.Method == "POST":
		s.preview(w, a, f)
	case p[0] == "subscription_schedules":
		s.schedules(w, r, a, p, f)
	case p[0] == "prices" && len(p) == 2 && r.Method == "GET":
		get(p[1], "price")
	case p[0] == "invoices" && len(p) == 2 && r.Method == "GET":
		get(p[1], "invoice")
	case p[0] == "subscriptions" && len(p) == 1 && r.Method == "GET":
		data := []map[string]any{}
		for _, o := range a.objects {
			if o["object"] == "subscription" && o["customer"] == r.URL.Query().Get("customer") && o["status"] != "canceled" {
				data = append(data, public(o))
			}
		}
		sort.Slice(data, func(i, j int) bool { return data[i]["id"].(string) > data[j]["id"].(string) })
		reply(w, map[string]any{"object": "list", "data": data, "has_more": false})
	case p[0] == "subscriptions" && len(p) == 2 && r.Method == "GET":
		sub := a.objects[p[1]]
		if sub == nil || sub["object"] != "subscription" {
			missing(w, p[1])
			return
		}
		reply(w, a.carded(sub, r.URL.Query()["expand[]"]))
	case p[0] == "subscriptions" && len(p) == 1 && r.Method == "POST":
		s.createSubscription(w, a, f)
	case p[0] == "subscriptions" && len(p) == 2 && r.Method == "POST":
		s.updateSubscription(w, a, p[1], f)
	case p[0] == "subscriptions" && len(p) == 2 && r.Method == "DELETE":
		sub := a.objects[p[1]]
		if sub == nil || sub["object"] != "subscription" {
			missing(w, p[1])
			return
		}
		sub["status"] = "canceled"
		sub["canceled_at"] = s.now().Unix()
		sub["cancel_at_period_end"] = false
		s.event(a, "customer.subscription.deleted", sub)
		reply(w, sub)
	case p[0] == "billing_portal" && len(p) == 2 && p[1] == "sessions" && r.Method == "POST":
		c := f.Get("customer")
		if a.objects[c] == nil {
			missing(w, c)
			return
		}
		id := a.id("bps")
		reply(w, map[string]any{"id": id, "object": "billing_portal.session", "customer": c, "return_url": f.Get("return_url"), "url": s.base() + "/p/session/" + id})
	case p[0] == "webhook_endpoints":
		s.webhooks(w, r, a, p, f)
	case p[0] == "events" && len(p) == 1 && r.Method == "GET":
		s.listEvents(w, a, r.URL.Query())
	default:
		fail(w, 404, "invalid_request_error", "", "Unrecognized request URL ("+r.Method+" "+r.URL.Path+")", "")
	}
}

func (s *Sim) createPrice(w http.ResponseWriter, a *Account, f url.Values) {
	prod := f.Get("product")
	if a.objects[prod] == nil || a.objects[prod]["object"] != "product" {
		missing(w, prod)
		return
	}
	amount, ok := num(f, "unit_amount")
	if !ok || f.Get("currency") == "" {
		invalid(w, "unit_amount", "Missing required param: unit_amount or currency.")
		return
	}
	o := map[string]any{"id": a.id("price"), "object": "price", "product": prod, "currency": f.Get("currency"), "unit_amount": amount, "nickname": f.Get("nickname"), "active": true, "recurring": nil, "type": "one_time"}
	if iv := f.Get("recurring[interval]"); iv != "" {
		count, _ := num(f, "recurring[interval_count]")
		if count == 0 {
			count = 1
		}
		o["recurring"] = map[string]any{"interval": iv, "interval_count": count}
		o["type"] = "recurring"
	}
	a.objects[o["id"].(string)] = o
	reply(w, o)
}

type line struct {
	price    map[string]any
	amount   int64
	currency string
	quantity int64
}

func (s *Sim) createSession(w http.ResponseWriter, a *Account, f url.Values) {
	mode := f.Get("mode")
	if mode != "payment" && mode != "subscription" {
		invalid(w, "mode", "Invalid mode: must be one of payment, setup or subscription")
		return
	}
	embed, back := f.Get("ui_mode") == "embedded_page", "success_url"
	if embed {
		back = "return_url"
	}
	for _, p := range []string{"success_url", "cancel_url", "return_url"} {
		if f.Get(p) != "" && (p == "return_url") != embed {
			invalid(w, p, "`"+p+"` cannot be used with this `ui_mode`.")
			return
		}
	}
	if f.Get(back) == "" {
		invalid(w, back, "Missing required param: "+back+".")
		return
	}
	if c := f.Get("customer"); c != "" && a.objects[c] == nil {
		missing(w, c)
		return
	}
	var lines []map[string]any
	var total int64
	cur := ""
	for i := 0; ; i++ {
		pre := fmt.Sprintf("line_items[%d]", i)
		q, _ := num(f, pre+"[quantity]")
		if q == 0 && f.Get(pre+"[price]") == "" && f.Get(pre+"[price_data][currency]") == "" {
			break
		}
		if q == 0 {
			q = 1
		}
		l := map[string]any{"quantity": q}
		if pid := f.Get(pre + "[price]"); pid != "" {
			pr := a.objects[pid]
			if pr == nil || pr["object"] != "price" {
				missing(w, pid)
				return
			}
			if mode == "subscription" && pr["recurring"] == nil {
				invalid(w, pre+"[price]", "You must specify at least one recurring price in subscription mode.")
				return
			}
			l["price"] = pid
			total += pr["unit_amount"].(int64) * q
			cur = pr["currency"].(string)
		} else {
			amt, _ := num(f, pre+"[price_data][unit_amount]")
			l["price_data"] = map[string]any{"currency": f.Get(pre + "[price_data][currency]"), "unit_amount": amt, "name": f.Get(pre + "[price_data][product_data][name]"),
				"description": f.Get(pre + "[price_data][product_data][description]"), "image": f.Get(pre + "[price_data][product_data][images][0]"), "tax_code": f.Get(pre + "[price_data][product_data][tax_code]")}
			total += amt * q
			cur = f.Get(pre + "[price_data][currency]")
		}
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		invalid(w, "line_items", "Missing required param: line_items.")
		return
	}
	expires := s.now().Add(24 * time.Hour).Unix()
	if at, ok := num(f, "expires_at"); ok {
		if at < s.now().Add(30*time.Minute).Unix() || at > expires {
			invalid(w, "expires_at", "The `expires_at` timestamp must be between 30 minutes and 24 hours from Checkout Session creation.")
			return
		}
		expires = at
	}
	var countries []string
	for i := 0; f.Get(fmt.Sprintf("shipping_address_collection[allowed_countries][%d]", i)) != ""; i++ {
		countries = append(countries, f.Get(fmt.Sprintf("shipping_address_collection[allowed_countries][%d]", i)))
	}
	var rates []map[string]any
	for i := 0; f.Get(fmt.Sprintf("shipping_options[%d][shipping_rate_data][display_name]", i)) != ""; i++ {
		p := fmt.Sprintf("shipping_options[%d][shipping_rate_data]", i)
		n, _ := num(f, p+"[fixed_amount][amount]")
		if f.Get(p+"[fixed_amount][currency]") != cur {
			invalid(w, p+"[fixed_amount][currency]", "The shipping option's currency must match the line items'.")
			return
		}
		rates = append(rates, map[string]any{"id": a.id("shr"), "object": "shipping_rate", "display_name": f.Get(p + "[display_name]"), "metadata": metadata(f, p+"[metadata]"),
			"fixed_amount": map[string]any{"amount": n, "currency": cur}, "type": "fixed_amount"})
	}
	if len(rates) > 5 {
		invalid(w, "shipping_options", "A maximum of 5 shipping options can be given.")
		return
	}
	id := a.id("cs_test")
	if strings.HasPrefix(a.Key, "sk_live_") {
		id = a.id("cs_live")
	}
	trial, _ := num(f, "subscription_data[trial_period_days]")
	var coupon map[string]any
	if cid := f.Get("discounts[0][coupon]"); cid != "" {
		if coupon = a.objects[cid]; coupon == nil || coupon["object"] != "coupon" {
			fail(w, 400, "invalid_request_error", "resource_missing", "No such coupon: '"+cid+"'", "discounts[0][coupon]")
			return
		}
	}
	off := percentOf(total, coupon)
	o := map[string]any{"id": id, "object": "checkout.session", "url": s.base() + "/c/pay/" + id, "mode": mode, "status": "open", "payment_status": "unpaid",
		"customer": nilIfEmpty(f.Get("customer")), "customer_email": nilIfEmpty(f.Get("customer_email")), "payment_intent": nil, "subscription": nil, "invoice": nil,
		"amount_total": total - off, "currency": cur, "client_reference_id": nilIfEmpty(f.Get("client_reference_id")), "metadata": metadata(f, "metadata"),
		"expires_at": expires, "success_url": f.Get("success_url"), "cancel_url": f.Get("cancel_url"),
		"amount_subtotal": total, "total_details": map[string]any{"amount_discount": off, "amount_shipping": int64(0), "amount_tax": int64(0)},
		"automatic_tax": map[string]any{"enabled": f.Get("automatic_tax[enabled]") == "true", "status": nil}, "shipping_cost": nil, "collected_information": nil,
		"ui_mode": "hosted_page", "_lines": lines, "_trial": trial, "_countries": countries, "_rates": rates, "_coupon": coupon}
	if embed { // a form in the seller's page has no page of its own
		o["ui_mode"], o["url"], o["client_secret"], o["return_url"] = "embedded_page", nil, id+"_secret_sim", f.Get("return_url")
	}
	a.objects[id] = o
	reply(w, public(o))
}

// getSession gives a session, with its shipping rate itself when asked for.
func (s *Sim) getSession(w http.ResponseWriter, r *http.Request, a *Account, id string) {
	cs := a.objects[id]
	if cs == nil || cs["object"] != "checkout.session" {
		missing(w, id)
		return
	}
	s.lapse(a, cs)
	out := public(cs)
	if cost, ok := cs["shipping_cost"].(map[string]any); ok && slices.Contains(r.URL.Query()["expand[]"], "shipping_cost.shipping_rate") {
		full := maps.Clone(cost)
		for _, rate := range cs["_rates"].([]map[string]any) {
			if rate["id"] == cost["shipping_rate"] {
				full["shipping_rate"] = rate
			}
		}
		out["shipping_cost"] = full
	}
	reply(w, out)
}

// public leaves out the simulator's own fields (those starting with _).
func public(o map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range o {
		if !strings.HasPrefix(k, "_") {
			out[k] = v
		}
	}
	return out
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Sim) createRefund(w http.ResponseWriter, a *Account, f url.Values) {
	pid := f.Get("payment_intent")
	pi := a.objects[pid]
	if pi == nil || pi["object"] != "payment_intent" {
		missing(w, pid)
		return
	}
	if pi["status"] != "succeeded" {
		fail(w, 400, "invalid_request_error", "charge_not_refundable", "This payment has not succeeded, so it cannot be refunded.", "payment_intent")
		return
	}
	left := pi["amount_received"].(int64) - toInt(pi["_refunded"])
	amount, ok := num(f, "amount")
	if !ok {
		amount = left
	}
	if amount <= 0 || amount > left {
		fail(w, 400, "invalid_request_error", "amount_too_large", fmt.Sprintf("Refund amount (%d) is greater than unrefunded amount on charge (%d)", amount, left), "amount")
		return
	}
	pi["_refunded"] = toInt(pi["_refunded"]) + amount
	o := map[string]any{"id": a.id("re"), "object": "refund", "status": "succeeded", "amount": amount, "currency": pi["currency"], "payment_intent": pid, "reason": nilIfEmpty(f.Get("reason")), "created": s.now().Unix()}
	a.objects[o["id"].(string)] = o
	s.move(a, "refund", "refund", -amount, 0, pi["currency"].(string), "", o)
	s.event(a, "refund.created", o)
	reply(w, o)
}

// FailRefund makes a refund fail after it was made, as one to a closed
// card does: the money is back in the balance.
func (s *Sim) FailRefund(key, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	r := a.objects[id]
	if r == nil || r["object"] != "refund" || r["status"] != "succeeded" {
		return fmt.Errorf("there is no refund %s to fail", id)
	}
	r["status"] = "failed"
	pi := a.objects[r["payment_intent"].(string)]
	pi["_refunded"] = toInt(pi["_refunded"]) - toInt(r["amount"])
	s.move(a, "refund_failure", "refund_failure", toInt(r["amount"]), 0, pi["currency"].(string), "", r)
	s.event(a, "refund.failed", r)
	return nil
}

// disputeFee is what Stripe takes for a dispute.
const disputeFee = 1500

// Dispute takes a payment back for the buyer's bank; it gives the
// dispute's id.
func (s *Sim) Dispute(key, payment, reason string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	pi := a.objects[payment]
	if pi == nil || pi["object"] != "payment_intent" || pi["status"] != "succeeded" {
		return "", fmt.Errorf("there is no payment %s to dispute", payment)
	}
	if reason == "" {
		reason = "product_not_received"
	}
	d := map[string]any{"id": a.id("du"), "object": "dispute", "status": "needs_response", "amount": pi["amount_received"], "currency": pi["currency"], "payment_intent": payment, "reason": reason,
		"evidence_details": map[string]any{"due_by": s.now().AddDate(0, 0, 9).Unix()}, "created": s.now().Unix()}
	s.move(a, "adjustment", "dispute", -toInt(d["amount"]), disputeFee, pi["currency"].(string), "Chargeback withdrawal", d)
	s.event(a, "charge.dispute.created", d)
	return d["id"].(string), nil
}

// CloseDispute decides a dispute: won gives the money back.
func (s *Sim) CloseDispute(key, id string, won bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	d := a.objects[id]
	if d == nil || d["object"] != "dispute" || d["status"] != "needs_response" {
		return fmt.Errorf("there is no open dispute %s", id)
	}
	d["status"] = "lost"
	if won {
		d["status"] = "won"
		s.move(a, "adjustment", "dispute_reversal", toInt(d["amount"]), 0, d["currency"].(string), "Chargeback reversal", d)
	}
	s.event(a, "charge.dispute.closed", d)
	return nil
}

func toInt(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case float64:
		return int64(n)
	case int:
		return int64(n)
	}
	return 0
}

func (s *Sim) createCoupon(w http.ResponseWriter, a *Account, f url.Values) {
	percent, _ := num(f, "percent_off")
	months, _ := num(f, "duration_in_months")
	switch {
	case percent < 1 || percent > 100:
		invalid(w, "percent_off", "Invalid percent_off: must be greater than 0 and at most 100.")
		return
	case f.Get("duration") == "forever" && !f.Has("duration_in_months"):
	case f.Get("duration") != "repeating" || months < 1:
		invalid(w, "duration_in_months", "You must pass duration_in_months when the duration is repeating.")
		return
	case len(f.Get("name")) > 40:
		invalid(w, "name", "Invalid string: must be at most 40 characters")
		return
	}
	o := map[string]any{"id": a.id("cpn"), "object": "coupon", "name": f.Get("name"), "percent_off": percent, "duration": f.Get("duration"), "duration_in_months": nil, "valid": true}
	if months > 0 {
		o["duration_in_months"] = months
	}
	a.objects[o["id"].(string)] = o
	reply(w, o)
}

// percentOf is what a coupon takes off an amount, nothing for none.
func percentOf(amount int64, coupon map[string]any) int64 {
	if coupon == nil {
		return 0
	}
	return (amount*toInt(coupon["percent_off"]) + 50) / 100
}

// discount gives a subscription a coupon for its months from start, in
// place of the one it has. As Stripe does, it names only the discount.
func (s *Sim) discount(a *Account, sub, coupon map[string]any, start time.Time) {
	sub["discounts"] = []any{a.id("di")}
	end := int64(math.MaxInt64) // forever
	if coupon["duration"] == "repeating" {
		end = start.AddDate(0, int(toInt(coupon["duration_in_months"])), 0).Unix()
	}
	sub["_coupon"], sub["_couponEnd"] = coupon, end
}

// carded is a subscription as Stripe gives it, with its card when asked.
func (a *Account) carded(sub map[string]any, expand []string) map[string]any {
	out := public(sub)
	if id, _ := out["default_payment_method"].(string); id != "" && slices.Contains(expand, "default_payment_method") {
		out["default_payment_method"] = public(a.objects[id])
	}
	if slices.Contains(expand, "customer.invoice_settings.default_payment_method") {
		if c, _ := sub["customer"].(string); a.objects[c] != nil {
			payer := public(a.objects[c])
			if set, _ := payer["invoice_settings"].(map[string]any); set != nil {
				id, _ := set["default_payment_method"].(string)
				payer["invoice_settings"] = map[string]any{"default_payment_method": public(a.objects[id])}
			}
			out["customer"] = payer
		}
	}
	return out
}

// card is what a subscription is charged to: its own or its customer's.
func (a *Account) card(sub map[string]any) map[string]any {
	id, _ := sub["default_payment_method"].(string)
	if c, _ := sub["customer"].(string); id == "" && a.objects[c] != nil {
		set, _ := a.objects[c]["invoice_settings"].(map[string]any)
		id, _ = set["default_payment_method"].(string)
	}
	return a.objects[id]
}

// createSubscription starts a subscription on a card the customer gave.
func (s *Sim) createSubscription(w http.ResponseWriter, a *Account, f url.Values) {
	cust, price, method := f.Get("customer"), f.Get("items[0][price]"), f.Get("default_payment_method")
	for id, object := range map[string]string{cust: "customer", price: "price", method: "payment_method"} {
		if o := a.objects[id]; o == nil || o["object"] != object {
			missing(w, id)
			return
		}
	}
	pr, pm := a.objects[price], a.objects[method]
	if pr["recurring"] == nil {
		invalid(w, "items[0][price]", "The price specified is set to `type=one_time` but this field only accepts prices with `type=recurring`.")
		return
	}
	if pm["customer"] != cust {
		fail(w, 400, "invalid_request_error", "resource_missing", "The customer does not have a payment method with the ID "+method+".", "default_payment_method")
		return
	}
	now := s.now()
	q, _ := num(f, "items[0][quantity]")
	q = max(q, 1)
	sid, status, end := a.id("sub"), "active", now.AddDate(0, 1, 0)
	if iv := pr["recurring"].(map[string]any); iv["interval"] == "year" {
		end = now.AddDate(1, 0, 0)
	}
	var trialEnd any
	if at, ok := num(f, "trial_end"); ok {
		if at <= now.Unix() {
			invalid(w, "trial_end", "Invalid timestamp: must be an integer Unix timestamp in the future.")
			return
		}
		status, end, trialEnd = "trialing", time.Unix(at, 0), at
	}
	refused := pm["_refuses"] == true && trialEnd == nil
	if refused && f.Get("payment_behavior") == "error_if_incomplete" {
		fail(w, 402, "card_error", "card_declined", "Your card was declined.", "")
		return
	}
	if refused {
		status = "incomplete"
	}
	sub := map[string]any{"id": sid, "object": "subscription", "status": status, "customer": cust, "cancel_at_period_end": false, "trial_end": trialEnd,
		"items": map[string]any{"object": "list", "data": []map[string]any{{"id": a.id("si"), "object": "subscription_item", "price": pr, "quantity": q, "subscription": sid,
			"current_period_start": now.Unix(), "current_period_end": end.Unix()}}},
		"metadata": metadata(f, "metadata"), "created": now.Unix(), "discounts": []any{}, "default_payment_method": method}
	a.objects[sid] = sub
	amount := toInt(pr["unit_amount"]) * q
	if trialEnd != nil {
		amount = 0
	}
	cur, _ := pr["currency"].(string)
	inv := s.invoice(a, sub, cust, cur, amount, now, end, !refused)
	s.event(a, "customer.subscription.created", public(sub))
	if refused {
		s.event(a, "invoice.payment_failed", inv)
	} else {
		s.event(a, "invoice.paid", inv)
	}
	reply(w, a.carded(sub, []string{f.Get("expand[0]")}))
}

func (s *Sim) updateSubscription(w http.ResponseWriter, a *Account, id string, f url.Values) {
	sub := a.objects[id]
	if sub == nil || sub["object"] != "subscription" {
		missing(w, id)
		return
	}
	if sub["status"] == "canceled" {
		fail(w, 400, "invalid_request_error", "", "A canceled subscription can only update its cancellation_details and metadata.", "")
		return
	}
	if waits(a.objects[text(sub["schedule"])]) && (f.Get("cancel_at_period_end") == "true" || f.Get("items[0][price]") != "") {
		invalid(w, "", "The subscription is managed by the subscription schedule `"+text(sub["schedule"])+"`, and updating any cancelation behavior directly is not allowed.")
		return
	}
	items := sub["items"].(map[string]any)["data"].([]map[string]any)
	if f.Get("items[0][price]") != "" && f.Get("proration_behavior") == "always_invoice" && sub["status"] != "trialing" {
		if !s.changeNow(w, a, sub, f) {
			return
		}
	}
	if iid := f.Get("items[0][id]"); iid != "" {
		var it map[string]any
		for _, x := range items {
			if x["id"] == iid {
				it = x
			}
		}
		if it == nil {
			missing(w, iid)
			return
		}
		if q, ok := num(f, "items[0][quantity]"); ok {
			it["quantity"] = q
		}
		if pid := f.Get("items[0][price]"); pid != "" {
			pr := a.objects[pid]
			if pr == nil || pr["object"] != "price" {
				missing(w, pid)
				return
			}
			it["price"] = pr
		}
		sub["_proration"] = f.Get("proration_behavior")
	}
	if c := f.Get("cancel_at_period_end"); c != "" {
		sub["cancel_at_period_end"] = c == "true"
	}
	if f.Has("cancel_at") && f.Get("cancel_at") == "" {
		sub["cancel_at"] = nil
	}
	if f.Has("default_payment_method") {
		sub["default_payment_method"] = nilIfEmpty(f.Get("default_payment_method"))
	}
	if cid := f.Get("discounts[0][coupon]"); cid != "" {
		c := a.objects[cid]
		if c == nil || c["object"] != "coupon" {
			fail(w, 400, "invalid_request_error", "resource_missing", "No such coupon: '"+cid+"'", "discounts[0][coupon]")
			return
		}
		s.discount(a, sub, c, s.now())
	} else if f.Has("discounts") {
		sub["discounts"], sub["_coupon"], sub["_couponEnd"] = []any{}, nil, nil
	}
	merge(sub, metadata(f, "metadata"))
	if f.Get("trial_end") == "now" && sub["status"] == "trialing" {
		now := s.now().Unix()
		for _, it := range items {
			it["current_period_end"] = now
		}
		sub["trial_end"] = now
		pm := a.card(sub)
		s.next(a, sub, pm == nil || pm["_refuses"] != true)
	}
	s.event(a, "customer.subscription.updated", public(sub))
	reply(w, public(sub))
}

func (s *Sim) webhooks(w http.ResponseWriter, r *http.Request, a *Account, p []string, f url.Values) {
	switch {
	case len(p) == 1 && r.Method == "GET":
		ids := make([]string, 0, len(a.webhooks))
		for id := range a.webhooks {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		data := []any{}
		for _, id := range ids {
			data = append(data, endpoint(a.webhooks[id], false))
		}
		reply(w, map[string]any{"object": "list", "data": data, "has_more": false})
	case len(p) == 1 && r.Method == "POST":
		if f.Get("url") == "" || len(f["enabled_events[]"]) == 0 {
			invalid(w, "url", "Missing required param: url or enabled_events.")
			return
		}
		id := a.id("we")
		e := map[string]any{"id": id, "object": "webhook_endpoint", "url": f.Get("url"), "enabled_events": append([]string(nil), f["enabled_events[]"]...),
			"api_version": f.Get("api_version"), "status": "enabled", "secret": "whsec_" + id + "_" + strconv.FormatInt(s.now().UnixNano(), 36), "metadata": metadata(f, "metadata")}
		a.webhooks[id] = e
		reply(w, endpoint(e, true))
	case len(p) == 2 && r.Method == "POST":
		e := a.webhooks[p[1]]
		if e == nil {
			missing(w, p[1])
			return
		}
		if u := f.Get("url"); u != "" {
			e["url"] = u
		}
		if ev := f["enabled_events[]"]; len(ev) > 0 {
			e["enabled_events"] = append([]string(nil), ev...)
		}
		reply(w, endpoint(e, false))
	case len(p) == 2 && r.Method == "DELETE":
		if a.webhooks[p[1]] == nil {
			missing(w, p[1])
			return
		}
		delete(a.webhooks, p[1])
		reply(w, map[string]any{"id": p[1], "object": "webhook_endpoint", "deleted": true})
	default:
		fail(w, 404, "invalid_request_error", "", "Unrecognized request URL", "")
	}
}

// endpoint gives an endpoint as Stripe does: its secret only when made.
func endpoint(e map[string]any, withSecret bool) map[string]any {
	out := map[string]any{}
	for k, v := range e {
		if k != "secret" || withSecret {
			out[k] = v
		}
	}
	return out
}

// Webhooks are the account's endpoints' URLs and events.
func (s *Sim) Webhooks(key string) map[string][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]string{}
	for _, e := range s.account(key).webhooks {
		out[e["url"].(string)] = e["enabled_events"].([]string)
	}
	return out
}

func (s *Sim) listEvents(w http.ResponseWriter, a *Account, q url.Values) {
	limit := 10
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n <= 100 {
		limit = n
	}
	types := map[string]bool{}
	for _, t := range q["types[]"] {
		types[t] = true
	}
	var match []map[string]any // oldest first
	for _, e := range a.events {
		if len(types) == 0 || types[e["type"].(string)] {
			match = append(match, e)
		}
	}
	var page []map[string]any
	more := false
	if eb := q.Get("ending_before"); eb != "" {
		at := -1
		for i, e := range a.events {
			if e["id"] == eb {
				at = i
			}
		}
		if at < 0 {
			missing(w, eb)
			return
		}
		cut := a.events[at]["created"].(int64)
		var newer []map[string]any
		for _, e := range match {
			if e["created"].(int64) > cut || (e["created"].(int64) == cut && idAfter(e["id"].(string), eb)) {
				newer = append(newer, e)
			}
		}
		// The limit just after the cursor, newest first.
		if len(newer) > limit {
			more = true
			newer = newer[:limit]
		}
		for i := len(newer) - 1; i >= 0; i-- {
			page = append(page, newer[i])
		}
	} else {
		top := len(match) - 1
		if sa := q.Get("starting_after"); sa != "" {
			top = -2
			for i, e := range match {
				if e["id"] == sa {
					top = i - 1
				}
			}
			if top == -2 {
				missing(w, sa)
				return
			}
		}
		for i := top; i >= 0 && len(page) < limit; i-- {
			page = append(page, match[i])
		}
		more = top+1 > limit
	}
	data := make([]any, len(page))
	for i, e := range page {
		data[i] = e
	}
	reply(w, map[string]any{"object": "list", "data": data, "has_more": more, "url": "/v1/events"})
}

func idAfter(a, b string) bool {
	na, _ := strconv.Atoi(a[strings.LastIndexByte(a, '_')+1:])
	nb, _ := strconv.Atoi(b[strings.LastIndexByte(b, '_')+1:])
	return na > nb
}

// State is an account's events (types, oldest first, the last 100) and
// how many objects of each kind it holds.
func (s *Sim) State(key string) (events []string, objects map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(key)
	objects = map[string]int{}
	for _, o := range a.objects {
		objects[o["object"].(string)]++
	}
	events = []string{}
	from := max(0, len(a.events)-100)
	for _, e := range a.events[from:] {
		events = append(events, e["type"].(string))
	}
	return events, objects
}

// Faults are the faults still to happen to an account.
func (s *Sim) Faults(key string) []Fault {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Fault{}
	for _, f := range s.faults {
		if f.key != "" && f.key != key {
			continue
		}
		out = append(out, Fault{Method: f.method, Path: f.path, Status: f.status, Left: f.left})
	}
	return out
}

// Fault is one pending fault, as Faults gives it.
type Fault struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
	Left   int    `json:"left"`
}

// Transport is an http.RoundTripper answering every request from the
// simulator in process, for a test server with no listener.
func (s *Sim) Transport() http.RoundTripper { return transport{s} }

type transport struct{ s *Sim }

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := &recorder{header: http.Header{}}
	t.s.ServeHTTP(rec, r)
	if rec.status == 0 {
		rec.status = 200
	}
	return &http.Response{StatusCode: rec.status, Status: http.StatusText(rec.status), Header: rec.header, Body: io.NopCloser(bytes.NewReader(rec.body)),
		Request: r, ProtoMajor: 1, ProtoMinor: 1}, nil
}
