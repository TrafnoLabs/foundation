// Package stripetest is the Stripe test server (forge 55b): a builtin
// connector type, stripe.test, implementing payments.stripe@1 by running
// stripe.api's own code against the Stripe simulator (stripesim) in
// memory, so payments, invoices and subscriptions are built and tested
// end to end without a Stripe account. Its contract stripetest.control@1
// does what a customer does on Stripe's pages (pay or decline a Checkout
// session, a subscription renewing or failing to) and fails calls.
// Connections naming the same account share it. Events come from the
// simulator's event list, which stripe.api watches.
//
// Its state lives in the process that serves the type: give it one
// adapter instance.
package stripetest

import (
	"cmp"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/payments"
	"github.com/SgtFlame/foundation/backend/features/payments/stripe"
	"github.com/SgtFlame/foundation/backend/features/payments/stripe/stripesim"
)

// The test server's type and control contract.
const (
	TypeID     = "stripe.test"
	ControlID  = "stripetest.control"
	ControlRef = "stripetest.control@1"
)

const settings = `{"type":"object","properties":{
  "account":{"type":"string","title":"Account","description":"The pretend Stripe account; connections naming the same one share its customers, payments and subscriptions. The connection's own when left empty"},
  "live":{"type":"boolean","title":"Pretend it is live","description":"Whether the account says it moves real money, as a live key does; a sandbox when off. It moves none either way"},
  "embeds":{"type":"boolean","title":"Payment form in the page","description":"Whether it has a publishable key, so that the payment form is shown inside the seller's page. A browser needs a stand-in for Stripe's script then, since this account is not Stripe's"}}}`

// Type is the test server's connector type.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{payments.ContractRef, ControlRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(settings),
		Meta: connectors.Meta{Title: "Stripe test server", Description: "A pretend Stripe account in memory: implements payments.stripe@1 with Stripe's own adapter code against a Stripe simulator (customers, prices, Checkout sessions, payments, refunds, invoices, subscriptions, the portal, and their events), and lets tests pay or decline a Checkout session, renew a subscription or fail its renewal, and fail calls through stripetest.control@1. For tests and trying payments by hand; it moves no money.",
			Tags: []string{"payments", "stripe", "test"}},
	}
}

// ControlContract is stripetest.control@1.
func ControlContract() connectors.Contract {
	ok := json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean","description":"Always true"}},"required":["ok"]}`)
	session := json.RawMessage(`{"type":"object","properties":{"session":{"type":"string","description":"The Checkout session's id, as checkout.create gave it"}},"required":["session"]}`)
	sub := json.RawMessage(`{"type":"object","properties":{"subscription":{"type":"string","description":"The subscription's id"}},"required":["subscription"]}`)
	exS := []connectors.Example{{Args: json.RawMessage(`{"session":"cs_test_1"}`), Result: json.RawMessage(`{"ok":true}`)}}
	pay := json.RawMessage(`{"type":"object","properties":{"session":{"type":"string","description":"The Checkout session's id, as checkout.create gave it"},
  "email":{"type":"string","description":"The email address they type, when the session has none"},
  "name":{"type":"string","description":"Their name"},
  "phone":{"type":"string","description":"Their phone number"},
  "country":{"type":"string","description":"Where they are, as two capital letters; the first country it is sent to, or US, when left out"},
  "state":{"type":"string","description":"Their state, such as TX, where Stripe Tax charges 8.25%; OR, where it charges nothing, when left out"},
  "card":{"type":"string","description":"Which card they give, in any words: the same words are the same card, with one fingerprint; a card of their own when left out. Words ending in refuses are a card that pays now and refuses what is charged to it later"},
  "option":{"type":"string","description":"The way of sending it they choose, by its reference or name; the first when left out"}},"required":["session"]}`)
	exPay := append([]connectors.Example{{Args: json.RawMessage(`{"session":"cs_test_1","email":"pat@example.test","name":"Pat","state":"TX","option":"standard"}`), Result: json.RawMessage(`{"ok":true}`)}}, exS...)
	exSub := []connectors.Example{{Args: json.RawMessage(`{"subscription":"sub_1"}`), Result: json.RawMessage(`{"ok":true}`)}}
	return connectors.Contract{
		ID: ControlID, Version: 1,
		Meta: connectors.Meta{Title: "Stripe test server control", Description: "Makes the Stripe test server act like the outside world: a customer paying or declining on a Checkout page, a session expiring, a subscription renewing or failing to renew, and calls failing; and shows the account's events and objects. For tests only.", Tags: []string{"payments", "stripe", "test"}},
		Operations: []connectors.Operation{
			{ID: "pay", Title: "Pay a Checkout session", Description: "The customer pays on the Checkout page: payment mode takes the payment; subscription mode starts the subscription (trialing with a trial) and pays its first invoice.",
				Effect: connectors.EffectWrite, Args: pay, Result: ok, Examples: exPay, Errors: []string{connectors.CodeInvalid}},
			{ID: "failPayment", Title: "Decline a card", Description: "The customer's card is declined on a payment-mode Checkout page; the session stays open.",
				Effect: connectors.EffectWrite, Args: session, Result: ok, Examples: exS, Errors: []string{connectors.CodeInvalid}},
			{ID: "expire", Title: "Expire a Checkout session", Description: "The Checkout session expires unpaid.",
				Effect: connectors.EffectWrite, Args: session, Result: ok, Examples: exS, Errors: []string{connectors.CodeInvalid}},
			{ID: "renew", Title: "Renew a subscription", Description: "The subscription's next period starts with its invoice paid; one set to cancel at the end of its period ends instead.",
				Effect: connectors.EffectWrite, Args: sub, Result: ok, Examples: exSub, Errors: []string{connectors.CodeInvalid}},
			{ID: "failRenewal", Title: "Fail a renewal", Description: "The subscription's next period starts with its invoice unpaid: it is past due.",
				Effect: connectors.EffectWrite, Args: sub, Result: ok, Examples: exSub, Errors: []string{connectors.CodeInvalid}},
			{ID: "trialLeft", Title: "Move a trial's end", Description: "A subscription's free trial ends in days from now, as time passing would have it. renew then charges it, or ends it when it was canceled.",
				Effect: connectors.EffectWrite, Args: json.RawMessage(`{"type":"object","properties":{"subscription":{"type":"string","description":"The subscription's id"},"days":{"type":"integer","minimum":1,"description":"How many days are left"}},"required":["subscription","days"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"subscription":"sub_1","days":6}`), Result: json.RawMessage(`{"ok":true}`)}}, Errors: []string{connectors.CodeInvalid}},
			{ID: "portalCancel", Title: "Cancel in the portal", Description: "The customer cancels the subscription on Stripe's customer portal: it ends at the end of its period.",
				Effect: connectors.EffectWrite, Args: sub, Result: ok, Examples: exSub, Errors: []string{connectors.CodeInvalid}},
			{ID: "portalCard", Title: "Give another card in the portal", Description: "The subscription's customer gives another card on Stripe's customer portal, which their next bills are charged to. One whose name ends in refuses is declined.",
				Effect: connectors.EffectWrite, Args: json.RawMessage(`{"type":"object","properties":{"subscription":{"type":"string","description":"One of the customer's subscriptions, ended or not"},"card":{"type":"string","description":"The card, by any name: the same name is the same card"},"last4":{"type":"string","description":"Its last four digits; 4444 when left out"}},"required":["subscription","card"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"subscription":"sub_1","card":"another"}`), Result: json.RawMessage(`{"ok":true}`)}}, Errors: []string{connectors.CodeInvalid}},
			{ID: "payout", Title: "Pay out the balance", Description: "Stripe pays the balance, or an amount of it, to the bank.",
				Effect: connectors.EffectWrite, Args: json.RawMessage(`{"type":"object","properties":{"amount":{"type":"integer","minimum":1,"description":"How much, in the currency's smallest unit; all of it when left out"}}}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"amount":10000}`), Result: json.RawMessage(`{"ok":true}`)}}, Errors: []string{connectors.CodeInvalid}},
			{ID: "adjust", Title: "Change the balance", Description: "Stripe changes the balance on its own: a fee of its own, a dispute, a payout or refund that came back.",
				Effect: connectors.EffectWrite, Args: json.RawMessage(`{"type":"object","properties":{
  "category":{"type":"string","enum":["fee","dispute","disputeReversal","payoutReversal","refundFailure","otherAdjustment"],"description":"What it is"},
  "amount":{"type":"integer","description":"What the balance changes by, in the currency's smallest unit; below 0 when money leaves"},
  "description":{"type":"string","description":"Stripe's words for it"}},"required":["category","amount"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"category":"fee","amount":-200,"description":"Billing usage fee"}`), Result: json.RawMessage(`{"ok":true}`)}}, Errors: []string{connectors.CodeInvalid}},
			{ID: "failRefund", Title: "Fail a refund", Description: "A refund that was made fails after all, as one to a closed card does: the money is back in the Stripe balance.",
				Effect: connectors.EffectWrite, Args: json.RawMessage(`{"type":"object","properties":{"refund":{"type":"string","description":"The refund's id, re_..."}},"required":["refund"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"refund":"re_1"}`), Result: json.RawMessage(`{"ok":true}`)}}, Errors: []string{connectors.CodeInvalid}},
			{ID: "dispute", Title: "Dispute a payment", Description: "The buyer's bank takes a payment back, with Stripe's fee for it.",
				Effect: connectors.EffectWrite, Args: json.RawMessage(`{"type":"object","properties":{"payment":{"type":"string","description":"The payment's id, pi_..."},"reason":{"type":"string","description":"What the buyer said, as Stripe names it; product_not_received when left out"}},"required":["payment"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"payment":"pi_1"}`), Result: json.RawMessage(`{"ok":true}`)}}, Errors: []string{connectors.CodeInvalid}},
			{ID: "closeDispute", Title: "Decide a dispute", Description: "A payment's open dispute is decided: won gives the money back.",
				Effect: connectors.EffectWrite, Args: json.RawMessage(`{"type":"object","properties":{"dispute":{"type":"string","description":"The dispute's id, du_..."},"won":{"type":"boolean","description":"Whether the seller won"}},"required":["dispute"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"dispute":"du_1","won":true}`), Result: json.RawMessage(`{"ok":true}`)}}, Errors: []string{connectors.CodeInvalid}},
			{ID: "fail", Title: "Fail the next calls", Description: "Makes the next times calls of a payments.stripe operation fail with the error kind given (rateLimited and unavailable are retried by jobs).",
				Effect: connectors.EffectWrite,
				Args: json.RawMessage(`{"type":"object","properties":{
  "operation":{"type":"string","description":"The payments.stripe operation, e.g. checkout.create"},
  "times":{"type":"integer","minimum":1,"description":"How many calls fail; once when left out"},
  "kind":{"type":"string","enum":["auth","notFound","conflict","invalid","rateLimited","unavailable"],"description":"The error code; unavailable when left out"}},"required":["operation"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"operation":"checkout.create","times":2,"kind":"rateLimited"}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors: []string{connectors.CodeInvalid}},
			{ID: "state", Title: "Show the state", Description: "The account's last 100 events (Stripe types, oldest first), its balance, how many objects of each kind it holds, and the faults still to happen.",
				Effect: connectors.EffectRead, Args: json.RawMessage(`{"type":"object","properties":{}}`),
				Result: json.RawMessage(`{"type":"object","properties":{
  "events":{"type":"array","items":{"type":"string"},"description":"Stripe event types, oldest first"},
  "objects":{"type":"object","additionalProperties":{"type":"integer"},"description":"How many objects of each Stripe kind (customer, checkout.session, subscription…)"},
  "balance":{"type":"integer","description":"The Stripe balance, in the currency's smallest unit"},
  "faults":{"type":"array","description":"Faults still to happen","items":{"type":"object","properties":{"method":{"type":"string","description":"The HTTP method"},"path":{"type":"string","description":"The path it matches"},"status":{"type":"integer","description":"The status it answers"},"left":{"type":"integer","description":"Calls left to fail"}},"required":["method","path","status","left"]}}},"required":["events","objects","faults"]}`),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"events":[],"objects":{},"faults":[]}`)}}},
		},
	}
}

// Contribute registers the test server's type and control contract.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, TypeID, []connectors.Contract{ControlContract()}, []connectors.Type{Type()})
}

// Server is the test server in this process.
type Server struct {
	Sim *stripesim.Sim
	// Poll is how often a watched source asks for new events (1 s).
	Poll time.Duration
}

// New makes a test server.
func New() *Server { return &Server{Sim: stripesim.New(), Poll: time.Second} }

// Default is the process's test server, which wiring serves.
var Default = New()

// Key is the simulator's secret key for a tenant's account.
func Key(tenant uint64, account string) string {
	return "sk_test_" + strconv.FormatUint(tenant, 10) + "_" + account
}

// LiveKey is the secret key of an account that says it is live.
func LiveKey(tenant uint64, account string) string {
	return "sk_live_" + strconv.FormatUint(tenant, 10) + "_" + account
}

// Impl is the adapter implementation of the test server's type.
func (s *Server) Impl() adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		var st struct {
			Account string `json:"account"`
			Live    bool   `json:"live"`
			Embeds  bool   `json:"embeds"`
		}
		if len(conn.Settings) > 0 {
			_ = json.Unmarshal(conn.Settings, &st)
		}
		if st.Account == "" {
			st.Account = conn.ID
		}
		key, public := Key(conn.Tenant, st.Account), ""
		if st.Live {
			key = LiveKey(conn.Tenant, st.Account)
		}
		if st.Embeds {
			public = strings.Replace(key, "sk_", "pk_", 1)
		}
		settings, _ := json.Marshal(stripe.Settings{SecretKey: key, PublishableKey: public})
		inner, err := stripe.Open(adapter.Connection{ID: conn.ID, Type: stripe.TypeID, Tenant: conn.Tenant, Settings: settings},
			stripe.Options{BaseURL: "https://stripe.test", HTTP: &http.Client{Transport: s.Sim.Transport()}, Poll: s.Poll})
		if err != nil {
			return nil, err
		}
		return &session{s: s, key: key, inner: inner}, nil
	}}
}

type session struct {
	s     *Server
	key   string
	inner *stripe.Session
}

func (x *session) Close() error { return nil }

// Watch is stripe.api's, over the simulator's event list.
func (x *session) Watch(ctx adapter.Context, cursor json.RawMessage, emit func(adapter.Event) error) error {
	return x.inner.Watch(ctx, cursor, emit)
}

// Operation paths, for fail.
var paths = map[string][2]string{
	"check": {"GET", "/v1/balance"}, "customer.create": {"POST", "/v1/customers"}, "customer.get": {"GET", "/v1/customers/"},
	"product.create": {"POST", "/v1/products"}, "price.create": {"POST", "/v1/prices"}, "coupon.create": {"POST", "/v1/coupons"},
	"checkout.create": {"POST", "/v1/checkout/sessions"}, "checkout.get": {"GET", "/v1/checkout/sessions/"}, "checkout.expire": {"POST", "/v1/checkout/sessions/"},
	"payment.invoice": {"GET", "/v1/invoice_payments"}, "invoice.payment": {"GET", "/v1/invoice_payments"}, "subscription.create": {"POST", "/v1/subscriptions"}, "balance.list": {"GET", "/v1/balance_transactions"},
	"payment.get": {"GET", "/v1/payment_intents/"}, "refund.create": {"POST", "/v1/refunds"}, "invoice.get": {"GET", "/v1/invoices/"},
	"subscription.get": {"GET", "/v1/subscriptions/"}, "subscription.update": {"POST", "/v1/subscriptions/"},
	"subscription.preview": {"POST", "/v1/invoices/create_preview"}, "subscription.plan": {"POST", "/v1/subscription_schedules"},
	"subscription.cancel": {"DELETE", "/v1/subscriptions/"}, "portal.create": {"POST", "/v1/billing_portal/sessions"},
}

var statuses = map[string]int{connectors.CodeAuth: 401, connectors.CodeNotFound: 404, connectors.CodeConflict: 409, connectors.CodeInvalid: 400, connectors.CodeRateLimited: 429, connectors.CodeUnavailable: 500}

func (x *session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	if ctx.Contract != ControlRef {
		return x.inner.Call(ctx, op, args)
	}
	var in struct {
		Session      string `json:"session"`
		Subscription string `json:"subscription"`
		Operation    string `json:"operation"`
		Times        int    `json:"times"`
		Kind         string `json:"kind"`
		Category     string `json:"category"`
		Amount       int64  `json:"amount"`
		Description  string `json:"description"`
		Email        string `json:"email"`
		Name         string `json:"name"`
		Phone        string `json:"phone"`
		Country      string `json:"country"`
		State        string `json:"state"`
		Option       string `json:"option"`
		Card         string `json:"card"`
		Last4        string `json:"last4"`
		Refund       string `json:"refund"`
		Payment      string `json:"payment"`
		Reason       string `json:"reason"`
		Dispute      string `json:"dispute"`
		Won          bool   `json:"won"`
		Days         int    `json:"days"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
		}
	}
	var err error
	switch op {
	case "pay":
		err = x.s.Sim.PayAs(x.key, in.Session, stripesim.Buyer{Email: in.Email, Name: in.Name, Phone: in.Phone, Country: in.Country, State: in.State, Option: in.Option, Card: in.Card})
	case "failPayment":
		err = x.s.Sim.FailPayment(x.key, in.Session)
	case "expire":
		err = x.s.Sim.Expire(x.key, in.Session)
	case "renew":
		err = x.s.Sim.Renew(x.key, in.Subscription)
	case "failRenewal":
		err = x.s.Sim.FailRenewal(x.key, in.Subscription)
	case "trialLeft":
		err = x.s.Sim.TrialLeft(x.key, in.Subscription, time.Duration(in.Days)*24*time.Hour)
	case "portalCancel":
		err = x.s.Sim.PortalCancel(x.key, in.Subscription)
	case "portalCard":
		customer, _ := x.s.Sim.Object(x.key, in.Subscription)["customer"].(string)
		err = x.s.Sim.PortalCard(x.key, customer, in.Card, cmp.Or(in.Last4, "4444"))
	case "payout":
		err = x.s.Sim.Payout(x.key, in.Amount)
	case "adjust":
		err = x.s.Sim.Adjust(x.key, stripe.Snake(in.Category), in.Amount, in.Description)
	case "failRefund":
		err = x.s.Sim.FailRefund(x.key, in.Refund)
	case "dispute":
		_, err = x.s.Sim.Dispute(x.key, in.Payment, in.Reason)
	case "closeDispute":
		err = x.s.Sim.CloseDispute(x.key, in.Dispute, in.Won)
	case "fail":
		p, ok := paths[in.Operation]
		if !ok {
			return nil, connectors.Errorf(connectors.CodeInvalid, "payments.stripe has no operation %q", in.Operation)
		}
		if in.Kind == "" {
			in.Kind = connectors.CodeUnavailable
		}
		status, ok := statuses[in.Kind]
		if !ok {
			return nil, connectors.Errorf(connectors.CodeInvalid, "kind %q cannot be failed with", in.Kind)
		}
		if in.Times < 1 {
			in.Times = 1
		}
		typ := "invalid_request_error"
		if in.Kind == connectors.CodeUnavailable {
			typ = "api_error"
		}
		x.s.Sim.FaultFor(x.key, p[0], p[1], status, in.Times, typ, "the Stripe test server was told to fail this call")
	case "state":
		events, objects := x.s.Sim.State(x.key)
		return json.Marshal(map[string]any{"events": events, "objects": objects, "balance": x.s.Sim.Balance(x.key), "faults": x.s.Sim.Faults(x.key)})
	default:
		return nil, connectors.Errorf(connectors.CodeNotSupported, "stripetest.control has no operation %s", op)
	}
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "%v", err)
	}
	return json.RawMessage(`{"ok":true}`), nil
}
