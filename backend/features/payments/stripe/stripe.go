// Package stripe is Stripe as a payments.stripe@1 type (forge 55b):
// stripe.api, on Stripe's REST API with the standard HTTP client (no SDK;
// Tony, 2026-12-10), pinned to one API version.
//
// A connection's settings are secretKey (a secret: a restricted or secret
// key, of a sandbox or live), an optional publishableKey of the same (for
// the payment form in one's own page) and an optional webhookSecret (an endpoint made by
// hand in Stripe's dashboard). Requests are form encoded with bracketed
// keys; a keyed operation sends its key as Stripe's Idempotency-Key, so a
// retried call makes one object. Replies are read in both shapes Stripe
// has given since 2024 (a subscription's period on its items since basil,
// an invoice's subscription under parent), and enums become camelCase.
//
// Events come both ways: pushed to the connection's hook (verified with
// the Stripe-Signature scheme, the endpoint registered by the type's
// Registrar, which keeps the signing secret Stripe gives once), and
// polled from /v1/events (kept 30 days) as a watched source, newest
// first, emitted oldest first with the newest event id as the cursor.
//
// Tests run against stripe/stripesim, never stripe.com.
package stripe

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/hooks/verify"
	"github.com/SgtFlame/foundation/backend/features/payments"
)

// TypeID is the connector type.
const TypeID = "stripe.api"

// APIVersion is the Stripe API version every request names (checked
// 2026-12-10 at docs.stripe.com/api/versioning).
const APIVersion = "2026-11-18.endive"

// BaseURL is Stripe's API.
const BaseURL = "https://api.stripe.com"

// SettingsSchema is stripe.api's settings.
const SettingsSchema = `{"type":"object","properties":{
  "secretKey":{"type":"secret","title":"Secret key","description":"A Stripe secret or restricted key (sk_ or rk_, test or live) allowed to read and write customers, products, prices, coupons, Checkout sessions, payment intents, refunds, invoices, subscriptions, subscription schedules, portal sessions, webhook endpoints, balance transactions, disputes and events"},
  "publishableKey":{"type":"string","title":"Publishable key","description":"The key beside it on Stripe's API keys page (pk_test_ or pk_live_, of the same sandbox or account). It is no secret. With it, buyers pay in a form inside your own shop's page; without it they are taken to a page of Stripe's"},
  "webhookSecret":{"type":"secret","title":"Webhook signing secret","description":"Only for an endpoint made by hand in Stripe's dashboard (whsec_); left empty, Axiom registers its own endpoint and keeps its secret"}},
  "required":["secretKey"]}`

// Type is stripe.api.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{payments.ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema),
		Receives: verify.Stripe,
		Meta: connectors.Meta{Title: "Stripe", Description: "Payments through the tenant's own Stripe account: implements payments.stripe@1, customers, products and prices, Checkout sessions for one-off payments and subscriptions, refunds, Stripe invoices, subscription changes and the customer portal, with payment, invoice and subscription events pushed to Axiom's hook and polled from Stripe's event list.",
			Tags: []string{"payments", "stripe", "billing", "subscriptions"}},
	}
}

// Settings are what a connection resolves to.
type Settings struct {
	SecretKey      string `json:"secretKey"`
	PublishableKey string `json:"publishableKey"`
	WebhookSecret  string `json:"webhookSecret"`
	HookSecret     string `json:"hookSecret"` // the registered endpoint's, kept by Foundation
}

// Options are for tests: BaseURL Stripe's address, HTTP the client, Now
// the clock, Poll how often Watch asks for new events (30 s).
type Options struct {
	BaseURL string
	HTTP    *http.Client
	Now     func() time.Time
	Poll    time.Duration
}

func (o Options) base() string {
	if o.BaseURL != "" {
		return strings.TrimRight(o.BaseURL, "/")
	}
	return BaseURL
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now().UTC()
	}
	return time.Now().UTC()
}

func (o Options) client() *http.Client {
	if o.HTTP != nil {
		return o.HTTP
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (o Options) poll() time.Duration {
	if o.Poll > 0 {
		return o.Poll
	}
	return 30 * time.Second
}

// Impl is the adapter implementation.
func Impl(o Options) adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		return Open(conn, o)
	}, Receive: receiver{o}, Register: registrar{o}}
}

func readSettings(conn adapter.Connection) (Settings, error) {
	var st Settings
	if len(conn.Settings) > 0 {
		if err := json.Unmarshal(conn.Settings, &st); err != nil {
			return st, connectors.Errorf(connectors.CodeInvalid, "the connection's settings are not valid: %v", err)
		}
	}
	return st, nil
}

// Open opens a connection's session.
func Open(conn adapter.Connection, o Options) (*Session, error) {
	st, err := readSettings(conn)
	if err != nil {
		return nil, err
	}
	if st.SecretKey == "" {
		return nil, connectors.Errorf(connectors.CodeAuth, "the connection needs a Stripe secret key").NotRetryable()
	}
	st.PublishableKey = strings.TrimSpace(st.PublishableKey)
	if err := matching(st); err != nil {
		return nil, err
	}
	return &Session{o: o, st: st, hc: o.client()}, nil
}

// matching refuses a publishable key that cannot be the secret key's: a
// buyer would find out, on a form that does not open.
func matching(st Settings) error {
	pk := st.PublishableKey
	live := func(k string) bool { return strings.Contains(k, "_live_") }
	switch {
	case pk == "":
		return nil
	case !strings.HasPrefix(pk, "pk_"):
		// it is not repeated: it may be a secret key pasted into the wrong field
		return connectors.Errorf(connectors.CodeInvalid, "the publishable key starts with pk_test_ or pk_live_; the one that starts with sk_ or rk_ is the secret key").NotRetryable()
	case live(pk) != live(st.SecretKey):
		return connectors.Errorf(connectors.CodeInvalid, "one key is for a sandbox and the other moves real money: copy both from the same page of Stripe's").NotRetryable()
	}
	return nil
}

// Session is one connection's Stripe account.
type Session struct {
	o    Options
	st   Settings
	hc   *http.Client
	mu   sync.Mutex
	told map[string]bool // web domains Stripe knows the form is shown on
}

func (x *Session) Close() error { return nil }

// apiError is Stripe's error body.
type apiError struct {
	Error struct {
		Type    string `json:"type"`
		Code    string `json:"code"`
		Message string `json:"message"`
		Param   string `json:"param"`
	} `json:"error"`
}

// call sends one request with the session's key and decodes the reply.
func (x *Session) call(ctx adapter.Context, method, path string, form url.Values, key string, out any) error {
	return do(ctx, x.o, x.hc, x.st.SecretKey, method, path, form, key, out)
}

func do(ctx adapter.Context, o Options, hc *http.Client, secret, method, path string, form url.Values, key string, out any) error {
	u := o.base() + path
	var body io.Reader
	if method == http.MethodGet || method == http.MethodDelete {
		if len(form) > 0 {
			u += "?" + form.Encode()
		}
	} else {
		body = strings.NewReader(form.Encode())
	}
	r, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return connectors.Errorf(connectors.CodeInvalid, "%v", err)
	}
	r.Header.Set("Authorization", "Bearer "+secret)
	r.Header.Set("Stripe-Version", APIVersion)
	if body != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	resp, err := hc.Do(r)
	if err != nil {
		return connectors.Errorf(connectors.CodeUnavailable, "Stripe cannot be reached: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		var e apiError
		_ = json.Unmarshal(raw, &e)
		return errorOf(resp.StatusCode, e)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return connectors.Errorf(connectors.CodeUnavailable, "Stripe's reply is not readable: %v", err)
		}
	}
	return nil
}

// errorOf maps a Stripe error to a connector error.
func errorOf(status int, e apiError) error {
	msg := e.Error.Message
	if msg == "" {
		msg = http.StatusText(status)
	}
	switch {
	case status == 429:
		return connectors.Errorf(connectors.CodeRateLimited, "Stripe asks to slow down: %s", msg)
	case status == 401 || status == 403:
		return connectors.Errorf(connectors.CodeAuth, "Stripe refused the key: %s", msg).NotRetryable()
	case status == 404:
		return connectors.Errorf(connectors.CodeNotFound, "%s", msg)
	case status == 409 || e.Error.Type == "idempotency_error":
		return connectors.Errorf(connectors.CodeConflict, "%s", msg)
	case status >= 500:
		return connectors.Errorf(connectors.CodeUnavailable, "Stripe failed: %s", msg)
	}
	if e.Error.Param != "" {
		return connectors.Errorf(connectors.CodeInvalid, "Stripe refused %s: %s", e.Error.Param, msg)
	}
	return connectors.Errorf(connectors.CodeInvalid, "Stripe refused it: %s", msg)
}

// ref is an id Stripe gives as a string, or as an expanded object.
type ref string

func (r *ref) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '{' {
		var o struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(b, &o); err != nil {
			return err
		}
		*r = ref(o.ID)
		return nil
	}
	if string(b) == "null" {
		*r = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*r = ref(s)
	return nil
}

// Camel turns a Stripe enum (requires_payment_method) into ours
// (requiresPaymentMethod).
func Camel(s string) string {
	var b strings.Builder
	up := false
	for _, c := range s {
		if c == '_' {
			up = true
			continue
		}
		if up {
			c = unicode.ToUpper(c)
			up = false
		}
		b.WriteRune(c)
	}
	return b.String()
}

// Snake turns ours back into Stripe's.
func Snake(s string) string {
	var b strings.Builder
	for _, c := range s {
		if unicode.IsUpper(c) {
			b.WriteByte('_')
			c = unicode.ToLower(c)
		}
		b.WriteRune(c)
	}
	return b.String()
}

// When turns Stripe's Unix seconds into RFC 3339 ("" for none).
func When(t int64) string {
	if t == 0 {
		return ""
	}
	return time.Unix(t, 0).UTC().Format(time.RFC3339)
}

type sCustomer struct {
	ID       string            `json:"id"`
	Email    string            `json:"email"`
	Name     string            `json:"name"`
	Metadata map[string]string `json:"metadata"`
}

func (c sCustomer) ours() payments.Customer {
	return payments.Customer{ID: c.ID, Email: c.Email, Name: c.Name, Metadata: nonEmpty(c.Metadata)}
}

type sProduct struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Active      bool   `json:"active"`
}

func (p sProduct) ours() payments.Product {
	return payments.Product{ID: p.ID, Name: p.Name, Description: p.Description, Active: p.Active}
}

type sPrice struct {
	ID         string `json:"id"`
	Product    ref    `json:"product"`
	Currency   string `json:"currency"`
	UnitAmount int64  `json:"unit_amount"`
	Recurring  *struct {
		Interval      string `json:"interval"`
		IntervalCount int    `json:"interval_count"`
	} `json:"recurring"`
	Nickname string `json:"nickname"`
	Active   bool   `json:"active"`
}

func (p sPrice) ours() payments.Price {
	out := payments.Price{ID: p.ID, Product: string(p.Product), Currency: p.Currency, UnitAmount: p.UnitAmount, Nickname: p.Nickname, Active: p.Active}
	if p.Recurring != nil {
		out.Recurring = &payments.Recurring{Interval: p.Recurring.Interval, IntervalCount: p.Recurring.IntervalCount}
	}
	return out
}

type sAddress struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	City       string `json:"city"`
	State      string `json:"state"`
	PostalCode string `json:"postal_code"`
	Country    string `json:"country"`
}

// sessionPath is where a session is, before its id.
const sessionPath = "/v1/checkout/sessions/"

type sSession struct {
	ID              string `json:"id"`
	URL             string `json:"url"`
	ClientSecret    string `json:"client_secret"`
	Mode            string `json:"mode"`
	Status          string `json:"status"`
	PaymentStatus   string `json:"payment_status"`
	Customer        ref    `json:"customer"`
	CustomerEmail   string `json:"customer_email"`
	CustomerDetails *struct {
		Email   string    `json:"email"`
		Name    string    `json:"name"`
		Phone   string    `json:"phone"`
		Address *sAddress `json:"address"`
	} `json:"customer_details"`
	Collected *struct {
		Shipping *struct {
			Name    string   `json:"name"`
			Address sAddress `json:"address"`
		} `json:"shipping_details"`
	} `json:"collected_information"`
	AmountSubtotal int64 `json:"amount_subtotal"`
	TotalDetails   *struct {
		Discount int64 `json:"amount_discount"`
		Shipping int64 `json:"amount_shipping"`
		Tax      int64 `json:"amount_tax"`
	} `json:"total_details"`
	ShippingCost *struct {
		Amount int64           `json:"amount_subtotal"`
		Rate   json.RawMessage `json:"shipping_rate"` // its id, or itself when asked for
	} `json:"shipping_cost"`
	PaymentIntent     ref               `json:"payment_intent"`
	Subscription      ref               `json:"subscription"`
	Invoice           ref               `json:"invoice"`
	AmountTotal       int64             `json:"amount_total"`
	Currency          string            `json:"currency"`
	ClientReferenceID string            `json:"client_reference_id"`
	Metadata          map[string]string `json:"metadata"`
	ExpiresAt         int64             `json:"expires_at"`
}

func (s sSession) ours() payments.Session {
	out := payments.Session{ID: s.ID, URL: s.URL, Mode: s.Mode, Status: s.Status, PaymentStatus: Camel(s.PaymentStatus), Customer: string(s.Customer),
		CustomerEmail: s.CustomerEmail, PaymentIntent: string(s.PaymentIntent), Subscription: string(s.Subscription), Invoice: string(s.Invoice),
		AmountTotal: s.AmountTotal, AmountSubtotal: s.AmountSubtotal, Currency: s.Currency, ClientReference: s.ClientReferenceID, Metadata: nonEmpty(s.Metadata), ExpiresAt: When(s.ExpiresAt)}
	if out.CustomerEmail == "" && s.CustomerDetails != nil {
		out.CustomerEmail = s.CustomerDetails.Email
	}
	if d := s.CustomerDetails; d != nil {
		out.CustomerName, out.CustomerPhone = d.Name, d.Phone
		if d.Address != nil && *d.Address != (sAddress{}) {
			a := payments.Address(*d.Address)
			out.BillingAddress = &a
		}
	}
	if d := s.TotalDetails; d != nil {
		out.AmountDiscount, out.AmountShipping, out.AmountTax = d.Discount, d.Shipping, d.Tax
	}
	if c := s.Collected; c != nil && c.Shipping != nil {
		out.ShipTo = &payments.Recipient{Name: c.Shipping.Name, Address: payments.Address(c.Shipping.Address)}
	}
	if c := s.ShippingCost; c != nil {
		var rate struct {
			Name     string            `json:"display_name"`
			Metadata map[string]string `json:"metadata"`
		}
		_ = json.Unmarshal(c.Rate, &rate) // an id alone says nothing more
		out.Shipping = &payments.ShippingChosen{Name: rate.Name, Reference: rate.Metadata["reference"], Amount: c.Amount}
	}
	return out
}

type sPaymentIntent struct {
	ID             string            `json:"id"`
	Status         string            `json:"status"`
	Amount         int64             `json:"amount"`
	AmountReceived int64             `json:"amount_received"`
	Currency       string            `json:"currency"`
	Customer       ref               `json:"customer"`
	Metadata       map[string]string `json:"metadata"`
}

func (p sPaymentIntent) ours() payments.PaymentIntent {
	return payments.PaymentIntent{ID: p.ID, Status: Camel(p.Status), Amount: p.Amount, AmountReceived: p.AmountReceived, Currency: p.Currency, Customer: string(p.Customer), Metadata: nonEmpty(p.Metadata)}
}

type sRefund struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	Amount        int64  `json:"amount"`
	Currency      string `json:"currency"`
	PaymentIntent ref    `json:"payment_intent"`
	Reason        string `json:"reason"`
}

func (r sRefund) ours() payments.Refund {
	return payments.Refund{ID: r.ID, Status: Camel(r.Status), Amount: r.Amount, Currency: r.Currency, PaymentIntent: string(r.PaymentIntent), Reason: Camel(r.Reason)}
}

type sDispute struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	Amount        int64  `json:"amount"`
	Currency      string `json:"currency"`
	PaymentIntent ref    `json:"payment_intent"`
	Reason        string `json:"reason"`
	Evidence      *struct {
		DueBy int64 `json:"due_by"`
	} `json:"evidence_details"`
}

func (d sDispute) ours() payments.Dispute {
	o := payments.Dispute{ID: d.ID, Status: Camel(d.Status), Amount: d.Amount, Currency: d.Currency, PaymentIntent: string(d.PaymentIntent), Reason: Camel(d.Reason)}
	if d.Evidence != nil {
		o.DueBy = When(d.Evidence.DueBy)
	}
	return o
}

type sInvoice struct {
	ID           string `json:"id"`
	Number       string `json:"number"`
	Status       string `json:"status"`
	Customer     ref    `json:"customer"`
	Subscription ref    `json:"subscription"` // before basil
	Parent       *struct {
		SubscriptionDetails *struct {
			Subscription ref `json:"subscription"`
		} `json:"subscription_details"`
	} `json:"parent"`
	AmountDue         int64  `json:"amount_due"`
	AmountPaid        int64  `json:"amount_paid"`
	Currency          string `json:"currency"`
	HostedInvoiceURL  string `json:"hosted_invoice_url"`
	StatusTransitions struct {
		PaidAt int64 `json:"paid_at"`
	} `json:"status_transitions"`
	PeriodStart int64 `json:"period_start"`
	PeriodEnd   int64 `json:"period_end"`
}

func (i sInvoice) ours() payments.Invoice {
	out := payments.Invoice{ID: i.ID, Number: i.Number, Status: Camel(i.Status), Customer: string(i.Customer), Subscription: string(i.Subscription),
		AmountDue: i.AmountDue, AmountPaid: i.AmountPaid, Currency: i.Currency, HostedURL: i.HostedInvoiceURL,
		PaidAt: When(i.StatusTransitions.PaidAt), PeriodStart: When(i.PeriodStart), PeriodEnd: When(i.PeriodEnd)}
	if out.Subscription == "" && i.Parent != nil && i.Parent.SubscriptionDetails != nil {
		out.Subscription = string(i.Parent.SubscriptionDetails.Subscription)
	}
	return out
}

type sItem struct {
	ID               string `json:"id"`
	Price            ref    `json:"price"`
	Quantity         int64  `json:"quantity"`
	CurrentPeriodEnd int64  `json:"current_period_end"` // since basil
}

type sCoupon struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	PercentOff       float64 `json:"percent_off"`
	DurationInMonths int64   `json:"duration_in_months"`
}

type sSubscription struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Customer sPayer `json:"customer"`
	Items    struct {
		Data []sItem `json:"data"`
	} `json:"items"`
	CurrentPeriodEnd  int64             `json:"current_period_end"` // before basil
	CancelAtPeriodEnd bool              `json:"cancel_at_period_end"`
	CancelAt          int64             `json:"cancel_at"`
	TrialEnd          int64             `json:"trial_end"`
	Metadata          map[string]string `json:"metadata"`
	Method            sMethod           `json:"default_payment_method"`
	LatestInvoice     ref               `json:"latest_invoice"`
	Schedule          ref               `json:"schedule"`
}

// sMethod is a payment method, given as its id unless it was asked for.
type sMethod struct {
	ID   string `json:"id"`
	Card *struct {
		Fingerprint string `json:"fingerprint"`
		Funding     string `json:"funding"`
		Brand       string `json:"brand"`
		Last4       string `json:"last4"`
	} `json:"card"`
}

func (m *sMethod) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || b[0] != '{' {
		var r ref
		err := r.UnmarshalJSON(b)
		*m = sMethod{ID: string(r)}
		return err
	}
	type plain sMethod
	return json.Unmarshal(b, (*plain)(m))
}

// sPayer is a subscription's customer, given as its id unless it was asked
// for, with the card that whatever names none of its own is charged to.
type sPayer struct {
	ID       string `json:"id"`
	Settings struct {
		Method sMethod `json:"default_payment_method"`
	} `json:"invoice_settings"`
}

func (c *sPayer) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || b[0] != '{' {
		var r ref
		err := r.UnmarshalJSON(b)
		*c = sPayer{ID: string(r)}
		return err
	}
	type plain sPayer
	return json.Unmarshal(b, (*plain)(c))
}

func (s sSubscription) ours() payments.Subscription {
	method := s.Method
	// one that is canceled is charged nothing any more: what its customer
	// would be charged with is the card they gave since
	if payer := s.Customer.Settings.Method; method.ID == "" || s.Status == "canceled" && payer.ID != "" {
		method = payer
	}
	out := payments.Subscription{ID: s.ID, Status: Camel(s.Status), Customer: s.Customer.ID, Items: []payments.Item{},
		CancelAtPeriodEnd: s.CancelAtPeriodEnd, TrialEnd: When(s.TrialEnd), Metadata: nonEmpty(s.Metadata), PaymentMethod: method.ID, Invoice: string(s.LatestInvoice)}
	if c := method.Card; c != nil {
		out.Card = &payments.Card{Fingerprint: c.Fingerprint, Funding: c.Funding, Brand: c.Brand, Last4: c.Last4}
	}
	end := s.CurrentPeriodEnd
	for _, it := range s.Items.Data {
		out.Items = append(out.Items, payments.Item{ID: it.ID, Price: string(it.Price), Quantity: it.Quantity})
		if it.CurrentPeriodEnd > end {
			end = it.CurrentPeriodEnd
		}
	}
	if s.Status != "canceled" {
		out.CurrentPeriodEnd = When(end)
		// canceled in the customer portal it only says when it ends
		out.CancelAtPeriodEnd = out.CancelAtPeriodEnd || s.CancelAt != 0 && s.CancelAt <= end+3600
	}
	return out
}

func nonEmpty(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}

// Normalize turns a Stripe object of a type an event carries into ours,
// by its "object" field; an unknown one is left as it is.
func Normalize(raw json.RawMessage) (json.RawMessage, error) {
	var head struct {
		Object string `json:"object"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, err
	}
	var v any
	var err error
	switch head.Object {
	case "checkout.session":
		var s sSession
		err = json.Unmarshal(raw, &s)
		v = s.ours()
	case "payment_intent":
		var s sPaymentIntent
		err = json.Unmarshal(raw, &s)
		v = s.ours()
	case "refund":
		var s sRefund
		err = json.Unmarshal(raw, &s)
		v = s.ours()
	case "dispute":
		var s sDispute
		err = json.Unmarshal(raw, &s)
		v = s.ours()
	case "invoice":
		var s sInvoice
		err = json.Unmarshal(raw, &s)
		v = s.ours()
	case "subscription":
		var s sSubscription
		err = json.Unmarshal(raw, &s)
		v = s.ours()
	case "customer":
		var s sCustomer
		err = json.Unmarshal(raw, &s)
		v = s.ours()
	default:
		return raw, nil
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// form builds Stripe's bracketed form fields.
type form url.Values

func (f form) set(k, v string) {
	if v != "" {
		url.Values(f).Set(k, v)
	}
}

func (f form) num(k string, n int64) {
	if n != 0 {
		url.Values(f).Set(k, strconv.FormatInt(n, 10))
	}
}

// at sets a time given as RFC 3339 in arg, none when it is empty.
func (f form) at(k, arg, v string) error {
	if v == "" {
		return nil
	}
	at, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return connectors.Errorf(connectors.CodeInvalid, "%s cannot be read: %v", arg, err)
	}
	f.num(k, at.Unix())
	return nil
}

func (f form) metadata(prefix string, m map[string]string) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		url.Values(f).Set(prefix+"["+k+"]", m[k])
	}
}

func decode[T any](args json.RawMessage) (T, error) {
	var v T
	if err := json.Unmarshal(args, &v); err != nil {
		return v, connectors.Errorf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
	}
	return v, nil
}

type byID struct {
	ID string `json:"id"`
}

// idPath checks an id given for a path: Stripe's ids are letters, digits
// and _.
func idPath(id string) (string, error) {
	if id == "" || len(id) > 255 || strings.IndexFunc(id, func(c rune) bool {
		return !(c == '_' || c == '-' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9'))
	}) >= 0 {
		return "", connectors.Errorf(connectors.CodeInvalid, "%q is not a Stripe id", id)
	}
	return url.PathEscape(id), nil
}

func (x *Session) get(ctx adapter.Context, args json.RawMessage, path string, out any) error {
	in, err := decode[byID](args)
	if err != nil {
		return err
	}
	id, err := idPath(in.ID)
	if err != nil {
		return err
	}
	return x.call(ctx, http.MethodGet, path+id, nil, "", out)
}

// Call runs one operation.
func (x *Session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	var out any
	var err error
	switch op {
	case "check":
		var b struct {
			Livemode bool `json:"livemode"`
		}
		err = x.call(ctx, http.MethodGet, "/v1/balance", nil, "", &b)
		out = map[string]any{"ok": true, "livemode": b.Livemode, "embeds": x.st.PublishableKey != ""}
	case "customer.create":
		out, err = x.customerCreate(ctx, args)
	case "customer.get":
		var c sCustomer
		err = x.get(ctx, args, "/v1/customers/", &c)
		out = c.ours()
	case "product.create":
		out, err = x.productCreate(ctx, args)
	case "coupon.create":
		out, err = x.couponCreate(ctx, args)
	case "price.create":
		out, err = x.priceCreate(ctx, args)
	case "checkout.create":
		out, err = x.checkoutCreate(ctx, args)
	case "checkout.get":
		out, err = x.checkoutGet(ctx, args)
	case "checkout.expire":
		out, err = x.checkoutExpire(ctx, args)
	case "payment.get":
		var p sPaymentIntent
		err = x.get(ctx, args, "/v1/payment_intents/", &p)
		out = p.ours()
	case "invoice.payment":
		out, err = x.invoicePayment(ctx, args)
	case "payment.invoice":
		out, err = x.paymentInvoice(ctx, args)
	case "balance.list":
		out, err = x.balanceList(ctx, args)
	case "refund.create":
		out, err = x.refundCreate(ctx, args)
	case "invoice.get":
		var i sInvoice
		err = x.get(ctx, args, "/v1/invoices/", &i)
		out = i.ours()
	case "subscription.get":
		out, err = x.subscriptionGet(ctx, args)
	case "subscription.create":
		out, err = x.subscriptionCreate(ctx, args)
	case "subscription.update":
		out, err = x.subscriptionUpdate(ctx, args)
	case "subscription.preview":
		out, err = x.subscriptionPreview(ctx, args)
	case "subscription.plan":
		out, err = x.subscriptionPlan(ctx, args)
	case "subscription.cancel":
		out, err = x.subscriptionCancel(ctx, args)
	case "portal.create":
		out, err = x.portalCreate(ctx, args)
	default:
		return nil, connectors.Errorf(connectors.CodeNotSupported, "stripe.api has no operation %s", op)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

func needKey(k string) error {
	if strings.TrimSpace(k) == "" {
		return connectors.Errorf(connectors.CodeInvalid, "key is required, so a retried call makes one")
	}
	if len(k) > 255 {
		return connectors.Errorf(connectors.CodeInvalid, "key is at most 255 characters")
	}
	return nil
}

func (x *Session) customerCreate(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[struct {
		Key      string            `json:"key"`
		Email    string            `json:"email"`
		Name     string            `json:"name"`
		Metadata map[string]string `json:"metadata"`
	}](args)
	if err != nil {
		return nil, err
	}
	if err := needKey(in.Key); err != nil {
		return nil, err
	}
	f := form{}
	f.set("email", in.Email)
	f.set("name", in.Name)
	f.metadata("metadata", in.Metadata)
	var c sCustomer
	if err := x.call(ctx, http.MethodPost, "/v1/customers", url.Values(f), "customer-"+in.Key, &c); err != nil {
		return nil, err
	}
	return c.ours(), nil
}

func (x *Session) productCreate(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[struct {
		Key         string `json:"key"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}](args)
	if err != nil {
		return nil, err
	}
	if err := needKey(in.Key); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "name is required")
	}
	f := form{}
	f.set("name", in.Name)
	f.set("description", in.Description)
	var p sProduct
	if err := x.call(ctx, http.MethodPost, "/v1/products", url.Values(f), "product-"+in.Key, &p); err != nil {
		return nil, err
	}
	return p.ours(), nil
}

var intervals = map[string]bool{"day": true, "week": true, "month": true, "year": true}

func (x *Session) priceCreate(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[struct {
		Key        string              `json:"key"`
		Product    string              `json:"product"`
		Currency   string              `json:"currency"`
		UnitAmount int64               `json:"unitAmount"`
		Recurring  *payments.Recurring `json:"recurring"`
		Nickname   string              `json:"nickname"`
	}](args)
	if err != nil {
		return nil, err
	}
	if err := needKey(in.Key); err != nil {
		return nil, err
	}
	if in.Product == "" || !payments.ValidCurrency(in.Currency) || in.UnitAmount < 0 {
		return nil, connectors.Errorf(connectors.CodeInvalid, "a price needs a product, a lowercase currency such as usd and a unitAmount of 0 or more")
	}
	f := form{}
	f.set("product", in.Product)
	f.set("currency", in.Currency)
	url.Values(f).Set("unit_amount", strconv.FormatInt(in.UnitAmount, 10))
	f.set("nickname", in.Nickname)
	if in.Recurring != nil {
		if !intervals[in.Recurring.Interval] {
			return nil, connectors.Errorf(connectors.CodeInvalid, "recurring.interval is day, week, month or year")
		}
		f.set("recurring[interval]", in.Recurring.Interval)
		f.num("recurring[interval_count]", int64(in.Recurring.IntervalCount))
	}
	var p sPrice
	if err := x.call(ctx, http.MethodPost, "/v1/prices", url.Values(f), "price-"+in.Key, &p); err != nil {
		return nil, err
	}
	return p.ours(), nil
}

func (x *Session) checkoutCreate(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[payments.CheckoutArgs](args)
	if err != nil {
		return nil, err
	}
	if err := payments.CheckCheckout(in); err != nil {
		return nil, err
	}
	f := form{}
	f.set("mode", in.Mode)
	key, embed := "checkout-"+in.Key, in.Embed && x.st.PublishableKey != ""
	if embed {
		x.tell(ctx, in.SuccessURL)
		key += "-embed" // the same key with other parameters would be refused
		f.set("ui_mode", "embedded_page")
		f.set("return_url", in.SuccessURL)
	} else {
		f.set("success_url", in.SuccessURL)
		f.set("cancel_url", in.CancelURL)
	}
	f.set("customer", in.Customer)
	if in.Customer == "" {
		f.set("customer_email", in.CustomerEmail)
	}
	f.set("client_reference_id", in.ClientReference)
	f.metadata("metadata", in.Metadata)
	for i, l := range in.Lines {
		p := fmt.Sprintf("line_items[%d]", i)
		if l.Price != "" {
			f.set(p+"[price]", l.Price)
		} else {
			f.set(p+"[price_data][currency]", l.Currency)
			url.Values(f).Set(p+"[price_data][unit_amount]", strconv.FormatInt(l.UnitAmount, 10))
			f.set(p+"[price_data][product_data][name]", l.Name)
			f.set(p+"[price_data][product_data][description]", l.Description)
			for j, u := range l.Images {
				f.set(fmt.Sprintf("%s[price_data][product_data][images][%d]", p, j), u)
			}
			if in.AutomaticTax {
				f.set(p+"[price_data][product_data][tax_code]", l.TaxCode)
				f.set(p+"[price_data][tax_behavior]", "exclusive")
			}
		}
		q := l.Quantity
		if q == 0 {
			q = 1
		}
		f.num(p+"[quantity]", q)
	}
	if in.AutomaticTax {
		f.set("automatic_tax[enabled]", "true")
		if in.Customer != "" { // where they are is what they say now
			f.set("customer_update[address]", "auto")
			if in.ShippingAddress != nil {
				f.set("customer_update[shipping]", "auto")
			}
		}
	}
	if in.ShippingAddress != nil {
		for i, c := range in.ShippingAddress.Countries {
			f.set(fmt.Sprintf("shipping_address_collection[allowed_countries][%d]", i), c)
		}
	}
	for i, o := range in.ShippingOptions {
		p := fmt.Sprintf("shipping_options[%d][shipping_rate_data]", i)
		f.set(p+"[type]", "fixed_amount")
		f.set(p+"[display_name]", o.Name)
		url.Values(f).Set(p+"[fixed_amount][amount]", strconv.FormatInt(o.Amount, 10))
		f.set(p+"[fixed_amount][currency]", lineCurrency(in.Lines))
		f.set(p+"[metadata][reference]", o.Reference)
		if in.AutomaticTax {
			code := o.TaxCode
			if code == "" {
				code = shippingTaxCode
			}
			f.set(p+"[tax_code]", code)
			f.set(p+"[tax_behavior]", "exclusive")
		}
		for bound, n := range map[string]int64{"minimum": o.MinDays, "maximum": o.MaxDays} {
			if n > 0 {
				f.set(p+"[delivery_estimate]["+bound+"][unit]", "business_day")
				f.num(p+"[delivery_estimate]["+bound+"][value]", n)
			}
		}
	}
	if in.ExpiresAt != "" {
		at, err := time.Parse(time.RFC3339, in.ExpiresAt)
		if err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "expiresAt cannot be read: %v", err)
		}
		f.num("expires_at", at.Unix())
	}
	if in.CardOnly {
		f.set("payment_method_types[0]", "card")
	}
	if in.Mode == "subscription" {
		f.num("subscription_data[trial_period_days]", int64(in.TrialDays))
		f.set("discounts[0][coupon]", in.Coupon)
		f.metadata("subscription_data[metadata]", in.Metadata)
	} else {
		f.metadata("payment_intent_data[metadata]", in.Metadata)
	}
	var s sSession
	if err := x.call(ctx, http.MethodPost, "/v1/checkout/sessions", url.Values(f), key, &s); err != nil {
		return nil, err
	}
	return x.opened(s, embed), nil
}

// opened is a session with what opens its form, when that was asked for.
func (x *Session) opened(s sSession, embed bool) payments.Session {
	out := s.ours()
	if embed && s.Status == "open" && s.ClientSecret != "" && x.st.PublishableKey != "" {
		out.ClientSecret, out.PublishableKey = s.ClientSecret, x.st.PublishableKey
	}
	return out
}

// tell registers the web domain a form is shown on, without which Stripe
// offers no Apple Pay, Google Pay or Link there. It is best effort: a
// restricted key may not be allowed to, and cards work without it.
func (x *Session) tell(ctx adapter.Context, page string) {
	u, err := url.Parse(page)
	if err != nil || u.Scheme != "https" || !strings.Contains(u.Hostname(), ".") {
		return
	}
	x.mu.Lock()
	known := x.told[u.Hostname()]
	if x.told == nil {
		x.told = map[string]bool{}
	}
	x.told[u.Hostname()] = true
	x.mu.Unlock()
	if !known {
		_ = x.call(ctx, http.MethodPost, "/v1/payment_method_domains", url.Values{"domain_name": {u.Hostname()}}, "", nil)
	}
}

// shippingTaxCode is Stripe's tax code for sending something.
const shippingTaxCode = "txcd_92010001"

// lineCurrency is the currency one-off lines are in.
func lineCurrency(ls []payments.Line) string {
	for _, l := range ls {
		if l.Currency != "" {
			return l.Currency
		}
	}
	return "usd"
}

func (x *Session) checkoutGet(ctx adapter.Context, args json.RawMessage) (payments.Session, error) {
	in, err := decode[struct {
		ID    string `json:"id"`
		Embed bool   `json:"embed"`
	}](args)
	if err != nil {
		return payments.Session{}, err
	}
	id, err := idPath(in.ID)
	if err != nil {
		return payments.Session{}, err
	}
	var s sSession
	err = x.call(ctx, http.MethodGet, sessionPath+id+"?expand[]=shipping_cost.shipping_rate", nil, "", &s)
	return x.opened(s, in.Embed), err
}

func (x *Session) checkoutExpire(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[byID](args)
	if err != nil {
		return nil, err
	}
	id, err := idPath(in.ID)
	if err != nil {
		return nil, err
	}
	var s sSession
	if err = x.call(ctx, http.MethodPost, sessionPath+id+"/expire", nil, "", &s); err == nil {
		return s.ours(), nil
	}
	// Stripe refuses one that is not open: what it became says whether that
	// is what was asked for
	now, gerr := x.checkoutGet(ctx, args)
	switch {
	case gerr != nil:
		return nil, err
	case now.Status == "expired":
		return now, nil
	case now.Status == "complete":
		return nil, connectors.Errorf(connectors.CodeConflict, "the Checkout session %s was completed", in.ID)
	}
	return nil, err
}

var reasons = map[string]bool{"duplicate": true, "fraudulent": true, "requestedByCustomer": true}

func (x *Session) refundCreate(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[struct {
		Key           string `json:"key"`
		PaymentIntent string `json:"paymentIntent"`
		Amount        int64  `json:"amount"`
		Reason        string `json:"reason"`
	}](args)
	if err != nil {
		return nil, err
	}
	if err := needKey(in.Key); err != nil {
		return nil, err
	}
	if in.PaymentIntent == "" || in.Amount < 0 || (in.Reason != "" && !reasons[in.Reason]) {
		return nil, connectors.Errorf(connectors.CodeInvalid, "a refund needs a paymentIntent, an amount above 0 if given, and a reason of duplicate, fraudulent or requestedByCustomer if given")
	}
	f := form{}
	f.set("payment_intent", in.PaymentIntent)
	f.num("amount", in.Amount)
	f.set("reason", Snake(in.Reason))
	var r sRefund
	if err := x.call(ctx, http.MethodPost, "/v1/refunds", url.Values(f), "refund-"+in.Key, &r); err != nil {
		return nil, err
	}
	return r.ours(), nil
}

func (x *Session) couponCreate(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[struct {
		Key        string `json:"key"`
		Name       string `json:"name"`
		PercentOff int64  `json:"percentOff"`
		Months     int64  `json:"months"`
	}](args)
	if err != nil {
		return nil, err
	}
	if err := needKey(in.Key); err != nil {
		return nil, err
	}
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 40 || in.PercentOff < 1 || in.PercentOff > 100 || in.Months < 0 || in.Months > 36 {
		return nil, connectors.Errorf(connectors.CodeInvalid, "a coupon needs a name of at most 40 characters, a percentOff of 1 to 100 and at most 36 months")
	}
	f := form{}
	f.set("name", in.Name)
	f.num("percent_off", in.PercentOff)
	if in.Months > 0 {
		f.set("duration", "repeating")
		f.num("duration_in_months", in.Months)
	} else {
		f.set("duration", "forever")
	}
	var c sCoupon
	if err := x.call(ctx, http.MethodPost, "/v1/coupons", url.Values(f), "coupon-"+in.Key, &c); err != nil {
		return nil, err
	}
	return payments.Coupon{ID: c.ID, Name: c.Name, PercentOff: int64(c.PercentOff), Months: c.DurationInMonths}, nil
}

// withCard and withPayer ask for the card a subscription is charged to: its
// own, or its customer's.
const (
	withCard  = "default_payment_method"
	withPayer = "customer.invoice_settings.default_payment_method"
)

func (x *Session) subscriptionGet(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[byID](args)
	if err != nil {
		return nil, err
	}
	id, err := idPath(in.ID)
	if err != nil {
		return nil, err
	}
	var s sSubscription
	if err := x.call(ctx, http.MethodGet, "/v1/subscriptions/"+id, url.Values{"expand[]": {withCard, withPayer}}, "", &s); err != nil {
		return nil, err
	}
	return s.ours(), nil
}

func (x *Session) subscriptionCreate(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[payments.NewSubscription](args)
	if err != nil {
		return nil, err
	}
	if err := needKey(in.Key); err != nil {
		return nil, err
	}
	if in.Customer == "" || in.PaymentMethod == "" || in.Price == "" || in.Quantity < 0 {
		return nil, connectors.Errorf(connectors.CodeInvalid, "give a customer, their paymentMethod, a price and a quantity of 1 or more")
	}
	f := form{}
	f.set("customer", in.Customer)
	f.set("default_payment_method", in.PaymentMethod)
	f.set("items[0][price]", in.Price)
	f.num("items[0][quantity]", max(in.Quantity, 1))
	f.set("off_session", "true")
	if in.TrialEnd != "" {
		if err := f.at("trial_end", "trialEnd", in.TrialEnd); err != nil {
			return nil, err
		}
	}
	if in.OrNothing {
		f.set("payment_behavior", "error_if_incomplete")
	}
	f.metadata("metadata", in.Metadata)
	f.set("expand[0]", withCard)
	var s sSubscription
	if err := x.call(ctx, http.MethodPost, "/v1/subscriptions", url.Values(f), "subscription-"+in.Key, &s); err != nil {
		return nil, err
	}
	return s.ours(), nil
}

func (x *Session) subscriptionUpdate(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[struct {
		Key               string            `json:"key"`
		ID                string            `json:"id"`
		Quantity          int64             `json:"quantity"`
		Price             string            `json:"price"`
		CancelAtPeriodEnd *bool             `json:"cancelAtPeriodEnd"`
		EndTrial          bool              `json:"endTrial"`
		Prorate           *bool             `json:"prorate"`
		OrNothing         bool              `json:"orNothing"`
		ProrateAt         string            `json:"prorateAt"`
		Coupon            string            `json:"coupon"`
		RemoveDiscount    bool              `json:"removeDiscount"`
		Metadata          map[string]string `json:"metadata"`
	}](args)
	if err != nil {
		return nil, err
	}
	if err := needKey(in.Key); err != nil {
		return nil, err
	}
	id, err := idPath(in.ID)
	if err != nil {
		return nil, err
	}
	if in.Quantity < 0 || (in.Quantity == 0 && in.Price == "" && in.CancelAtPeriodEnd == nil && !in.EndTrial && in.Coupon == "" && !in.RemoveDiscount && len(in.Metadata) == 0) {
		return nil, connectors.Errorf(connectors.CodeInvalid, "give a quantity of 1 or more, a price, cancelAtPeriodEnd, endTrial, a coupon, removeDiscount or metadata")
	}
	if in.Coupon != "" && in.RemoveDiscount {
		return nil, connectors.Errorf(connectors.CodeInvalid, "give a coupon or removeDiscount, not both")
	}
	f := form{}
	keep := in.CancelAtPeriodEnd != nil && !*in.CancelAtPeriodEnd
	var cur sSubscription
	if in.Quantity > 0 || in.Price != "" || in.CancelAtPeriodEnd != nil {
		if err := x.call(ctx, http.MethodGet, "/v1/subscriptions/"+id, nil, "", &cur); err != nil {
			return nil, err
		}
	}
	if in.Quantity > 0 || in.Price != "" || in.CancelAtPeriodEnd != nil && *in.CancelAtPeriodEnd {
		if err := x.unplan(ctx, cur, in.CancelAtPeriodEnd != nil || in.Price != ""); err != nil {
			return nil, err
		}
	}
	if in.Quantity > 0 || in.Price != "" {
		if err := oneItem(cur); err != nil {
			return nil, err
		}
		f.set("items[0][id]", cur.Items.Data[0].ID)
		f.num("items[0][quantity]", in.Quantity)
		f.set("items[0][price]", in.Price)
		switch {
		case in.Prorate != nil && !*in.Prorate:
			f.set("proration_behavior", "none")
		case in.OrNothing:
			f.set("proration_behavior", "always_invoice")
			f.set("payment_behavior", "error_if_incomplete")
			f.set("off_session", "true")
		default:
			f.set("proration_behavior", "create_prorations")
		}
		if err := f.at("proration_date", "prorateAt", in.ProrateAt); err != nil {
			return nil, err
		}
	}
	switch {
	case keep && cur.CancelAt != 0 && !cur.CancelAtPeriodEnd: // canceled in the customer portal
		url.Values(f).Set("cancel_at", "")
		in.Key += "-at" // asked again it may be the other way
	case in.CancelAtPeriodEnd != nil:
		f.set("cancel_at_period_end", strconv.FormatBool(*in.CancelAtPeriodEnd))
	}
	if in.EndTrial {
		f.set("trial_end", "now")
	}
	f.set("discounts[0][coupon]", in.Coupon)
	if in.RemoveDiscount { // Stripe clears a list, or a key, given empty
		url.Values(f).Set("discounts", "")
	}
	for k, v := range in.Metadata {
		url.Values(f).Set("metadata["+k+"]", v)
	}
	var s sSubscription
	if err := x.call(ctx, http.MethodPost, "/v1/subscriptions/"+id, url.Values(f), "subscription-"+in.Key, &s); err != nil {
		return nil, err
	}
	return s.ours(), nil
}

func (x *Session) subscriptionCancel(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[struct {
		Key string `json:"key"`
		ID  string `json:"id"`
	}](args)
	if err != nil {
		return nil, err
	}
	if err := needKey(in.Key); err != nil {
		return nil, err
	}
	id, err := idPath(in.ID)
	if err != nil {
		return nil, err
	}
	var s sSubscription
	if err := x.call(ctx, http.MethodDelete, "/v1/subscriptions/"+id, nil, "cancel-"+in.Key, &s); err != nil {
		return nil, err
	}
	return s.ours(), nil
}

// oneCard has a customer's subscriptions charged to the customer's card in
// place of each its own, where that is the same card. In the portal a person
// changes the customer's, and a subscription with its own would go on being
// charged to the old one.
func (x *Session) oneCard(ctx adapter.Context, customer string) error {
	id, err := idPath(customer)
	if err != nil {
		return err
	}
	var c sPayer
	if err := x.call(ctx, http.MethodGet, "/v1/customers/"+id, nil, "", &c); err != nil {
		return err
	}
	var subs struct {
		Data []sSubscription `json:"data"`
	}
	if err := x.call(ctx, http.MethodGet, "/v1/subscriptions", url.Values{"customer": {customer}, "limit": {"100"}}, "", &subs); err != nil {
		return err
	}
	card := c.Settings.Method.ID
	for _, s := range subs.Data { // the newest first
		if s.Method.ID == "" {
			continue
		}
		if card == "" {
			card = s.Method.ID
			if err := x.call(ctx, http.MethodPost, "/v1/customers/"+id, url.Values{"invoice_settings[default_payment_method]": {card}}, "", nil); err != nil {
				return err
			}
		}
		if s.Method.ID != card {
			continue
		}
		if err := x.call(ctx, http.MethodPost, "/v1/subscriptions/"+s.ID, url.Values{"default_payment_method": {""}}, "", nil); err != nil {
			return err
		}
	}
	return nil
}

func (x *Session) portalCreate(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[struct {
		Customer  string `json:"customer"`
		ReturnURL string `json:"returnUrl"`
	}](args)
	if err != nil {
		return nil, err
	}
	if in.Customer == "" || !(strings.HasPrefix(in.ReturnURL, "https://") || strings.HasPrefix(in.ReturnURL, "http://")) {
		return nil, connectors.Errorf(connectors.CodeInvalid, "a portal session needs a customer and an http(s) returnUrl")
	}
	if err := x.oneCard(ctx, in.Customer); err != nil {
		return nil, err
	}
	f := form{}
	f.set("customer", in.Customer)
	f.set("return_url", in.ReturnURL)
	var p struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := x.call(ctx, http.MethodPost, "/v1/billing_portal/sessions", url.Values(f), "", &p); err != nil {
		return nil, err
	}
	return payments.Portal{ID: p.ID, URL: p.URL}, nil
}
