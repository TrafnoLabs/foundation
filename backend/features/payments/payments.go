// Package payments is the contract for taking payments through Stripe
// (forge 55b): payments.stripe@1, which Stripe itself (payments/stripe,
// the type stripe.api over Stripe's REST API) and the Stripe test server
// (payments/stripetest, stripe.test) implement, so invoices, Checkout,
// subscriptions and refunds are built and tested the same way against
// both. Every type passes payments/contracttest.
//
// Money is always an integer count of the currency's smallest unit (cents
// for usd), as Stripe counts it, never a float; currencies are lowercase
// ISO codes.
package payments

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The contract's reference.
const (
	ContractID  = "payments.stripe"
	ContractRef = "payments.stripe@1"
)

// Customer is a Stripe customer.
type Customer struct {
	ID       string            `json:"id"`
	Email    string            `json:"email,omitempty"`
	Name     string            `json:"name,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

// Product is something sold, with its prices.
type Product struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Active      bool   `json:"active"`
}

// Recurring is a price's billing period.
type Recurring struct {
	Interval      string `json:"interval"` // day, week, month or year
	IntervalCount int    `json:"intervalCount,omitempty"`
}

// Price is a product's price, once or recurring.
type Price struct {
	ID         string     `json:"id"`
	Product    string     `json:"product"`
	Currency   string     `json:"currency"`
	UnitAmount int64      `json:"unitAmount"`
	Recurring  *Recurring `json:"recurring,omitempty"`
	Nickname   string     `json:"nickname,omitempty"`
	Active     bool       `json:"active"`
}

// Line is one line of a Checkout session: a price, or a name and an
// amount for a one-off line.
type Line struct {
	Price      string `json:"price,omitempty"`
	Name       string `json:"name,omitempty"`
	UnitAmount int64  `json:"unitAmount,omitempty"`
	Currency   string `json:"currency,omitempty"`
	Quantity   int64  `json:"quantity,omitempty"`
	// Of a one-off line (forge 74b-1): what else the payment page shows of
	// it, and Stripe's tax code for what it is.
	Description string   `json:"description,omitempty"`
	Images      []string `json:"images,omitempty"`
	TaxCode     string   `json:"taxCode,omitempty"`
}

// Address is where somebody lives or something is sent.
type Address struct {
	Line1      string `json:"line1,omitempty"`
	Line2      string `json:"line2,omitempty"`
	City       string `json:"city,omitempty"`
	State      string `json:"state,omitempty"`
	PostalCode string `json:"postalCode,omitempty"`
	Country    string `json:"country,omitempty"` // two capital letters
}

// Recipient is who something is sent to.
type Recipient struct {
	Name    string  `json:"name,omitempty"`
	Address Address `json:"address"`
}

// ShippingAddress asks the customer where to send it, in these countries.
type ShippingAddress struct {
	Countries []string `json:"countries"`
}

// ShippingOption is one way of sending it, which the customer chooses
// from; its Reference comes back on the session when it was chosen.
type ShippingOption struct {
	Name      string `json:"name"`
	Amount    int64  `json:"amount"` // 0 is free
	Reference string `json:"reference,omitempty"`
	MinDays   int64  `json:"minDays,omitempty"` // business days
	MaxDays   int64  `json:"maxDays,omitempty"`
	TaxCode   string `json:"taxCode,omitempty"`
}

// ShippingChosen is the way of sending it the customer chose.
type ShippingChosen struct {
	Name      string `json:"name,omitempty"`
	Reference string `json:"reference,omitempty"`
	Amount    int64  `json:"amount"`
}

// CheckoutArgs are checkout.create's arguments.
type CheckoutArgs struct {
	Key             string            `json:"key"`
	Mode            string            `json:"mode"` // payment or subscription
	Customer        string            `json:"customer,omitempty"`
	CustomerEmail   string            `json:"customerEmail,omitempty"`
	Lines           []Line            `json:"lines"`
	SuccessURL      string            `json:"successUrl"`
	CancelURL       string            `json:"cancelUrl,omitempty"`
	TrialDays       int               `json:"trialDays,omitempty"`
	ClientReference string            `json:"clientReference,omitempty"`
	Metadata        map[string]string `json:"metadata,omitempty"`
	// ShippingAddress and ShippingOptions are for something sent, and
	// AutomaticTax has Stripe Tax work the tax out from where the customer
	// is (forge 74b-1); prices are then without tax. ExpiresAt is RFC 3339,
	// 30 minutes to 24 hours from now; 24 hours when left out.
	ShippingAddress *ShippingAddress `json:"shippingAddress,omitempty"`
	ShippingOptions []ShippingOption `json:"shippingOptions,omitempty"`
	AutomaticTax    bool             `json:"automaticTax,omitempty"`
	ExpiresAt       string           `json:"expiresAt,omitempty"`
	// Embed asks for Stripe's payment form inside a page of one's own (forge
	// 74g-1). It is given when the connection has a publishable key; without
	// one the session has a url as ever, so a caller handles both.
	Embed bool `json:"embed,omitempty"`
	// Coupon takes its percentage off a new subscription's bills (forge
	// 88m-2).
	Coupon string `json:"coupon,omitempty"`
	// CardOnly takes nothing but a card (or a wallet's), whose fingerprint
	// the subscription then has (forge 88k-3).
	CardOnly bool `json:"cardOnly,omitempty"`
}

// Coupon is a percentage off a subscription's bills, for some months or, with
// none, for as long as it lasts (forge 88m-3).
type Coupon struct {
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
	PercentOff int64  `json:"percentOff"` // 100 is free
	Months     int64  `json:"months"`
}

// Session is a Checkout session.
type Session struct {
	ID              string            `json:"id"`
	URL             string            `json:"url,omitempty"`
	Mode            string            `json:"mode"`
	Status          string            `json:"status"`        // open, complete or expired
	PaymentStatus   string            `json:"paymentStatus"` // paid, unpaid or noPaymentRequired
	Customer        string            `json:"customer,omitempty"`
	CustomerEmail   string            `json:"customerEmail,omitempty"`
	PaymentIntent   string            `json:"paymentIntent,omitempty"`
	Subscription    string            `json:"subscription,omitempty"`
	Invoice         string            `json:"invoice,omitempty"`
	AmountTotal     int64             `json:"amountTotal"`
	Currency        string            `json:"currency,omitempty"`
	ClientReference string            `json:"clientReference,omitempty"`
	Metadata        map[string]string `json:"metadata,omitempty"`
	ExpiresAt       string            `json:"expiresAt,omitempty"`
	// What the total is made of, and who the customer is and where it goes,
	// once they have said (forge 74b-1). AmountTotal is AmountSubtotal less
	// AmountDiscount, with AmountShipping and AmountTax.
	AmountSubtotal int64           `json:"amountSubtotal"`
	AmountDiscount int64           `json:"amountDiscount"`
	AmountShipping int64           `json:"amountShipping"`
	AmountTax      int64           `json:"amountTax"`
	CustomerName   string          `json:"customerName,omitempty"`
	CustomerPhone  string          `json:"customerPhone,omitempty"`
	BillingAddress *Address        `json:"billingAddress,omitempty"`
	ShipTo         *Recipient      `json:"shipTo,omitempty"`
	Shipping       *ShippingChosen `json:"shipping,omitempty"`
	// ClientSecret and PublishableKey open an embedded session's form in the
	// customer's browser, given only when they were asked for (forge 74g-1).
	ClientSecret   string `json:"clientSecret,omitempty"`
	PublishableKey string `json:"publishableKey,omitempty"`
}

// PaymentIntent is a payment's state.
type PaymentIntent struct {
	ID             string            `json:"id"`
	Status         string            `json:"status"` // succeeded, processing, requiresPaymentMethod, requiresAction, canceled, ...
	Amount         int64             `json:"amount"`
	AmountReceived int64             `json:"amountReceived"`
	Currency       string            `json:"currency"`
	Customer       string            `json:"customer,omitempty"`
	Metadata       map[string]string `json:"metadata,omitempty"`
}

// Refund is money given back on a payment.
type Refund struct {
	ID            string `json:"id"`
	Status        string `json:"status"` // pending, succeeded, failed or canceled
	Amount        int64  `json:"amount"`
	Currency      string `json:"currency"`
	PaymentIntent string `json:"paymentIntent"`
	Reason        string `json:"reason,omitempty"`
}

// Dispute is a payment the buyer's bank took back, or asks about.
type Dispute struct {
	ID            string `json:"id"`
	Status        string `json:"status"` // needsResponse, underReview, won, lost, warningNeedsResponse, ...
	Amount        int64  `json:"amount"`
	Currency      string `json:"currency"`
	PaymentIntent string `json:"paymentIntent"`
	Reason        string `json:"reason,omitempty"`
	DueBy         string `json:"dueBy,omitempty"` // when Stripe wants an answer by
}

// Invoice is a Stripe invoice, such as a subscription's each period.
type Invoice struct {
	ID           string `json:"id"`
	Number       string `json:"number,omitempty"`
	Status       string `json:"status"` // draft, open, paid, uncollectible or void
	Customer     string `json:"customer,omitempty"`
	Subscription string `json:"subscription,omitempty"`
	AmountDue    int64  `json:"amountDue"`
	AmountPaid   int64  `json:"amountPaid"`
	Currency     string `json:"currency"`
	HostedURL    string `json:"hostedUrl,omitempty"`
	PaidAt       string `json:"paidAt,omitempty"`
	PeriodStart  string `json:"periodStart,omitempty"`
	PeriodEnd    string `json:"periodEnd,omitempty"`
}

// Item is one price on a subscription with its quantity (seats).
type Item struct {
	ID       string `json:"id"`
	Price    string `json:"price"`
	Quantity int64  `json:"quantity"`
}

// Subscription is a Stripe subscription.
type Subscription struct {
	ID                string            `json:"id"`
	Status            string            `json:"status"` // trialing, active, pastDue, unpaid, canceled, incomplete, incompleteExpired, paused
	Customer          string            `json:"customer"`
	Items             []Item            `json:"items"`
	CurrentPeriodEnd  string            `json:"currentPeriodEnd,omitempty"`
	CancelAtPeriodEnd bool              `json:"cancelAtPeriodEnd"`
	TrialEnd          string            `json:"trialEnd,omitempty"`
	Metadata          map[string]string `json:"metadata,omitempty"`
	// PaymentMethod is what its bills are charged to, with which another
	// subscription of the customer's can be created; Card is what a card of
	// it is, only from subscription.get and subscription.create (forge
	// 88k-3).
	PaymentMethod string `json:"paymentMethod,omitempty"`
	Card          *Card  `json:"card,omitempty"`
	// Invoice is its latest invoice, the first of one just started.
	Invoice string `json:"invoice,omitempty"`
}

// Preview is what a change of a subscription's price would charge now.
type Preview struct {
	AmountDue int64  `json:"amountDue"`
	Currency  string `json:"currency"`
	ProrateAt string `json:"prorateAt"` // the moment it was worked out for
}

// Card is what can be told of a card without its number. The fingerprint
// is the same for one card number however often and by whomever it is given
// in one Stripe account.
type Card struct {
	Fingerprint string `json:"fingerprint,omitempty"`
	Funding     string `json:"funding,omitempty"` // credit, debit, prepaid or unknown
	Brand       string `json:"brand,omitempty"`
	Last4       string `json:"last4,omitempty"`
}

// NewSubscription is what subscription.create takes.
type NewSubscription struct {
	Key           string `json:"key"`
	Customer      string `json:"customer"`
	PaymentMethod string `json:"paymentMethod"`
	Price         string `json:"price"`
	Quantity      int64  `json:"quantity,omitempty"`
	TrialEnd      string `json:"trialEnd,omitempty"`
	// OrNothing starts none when the card refuses the first bill.
	OrNothing bool              `json:"orNothing,omitempty"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

// Portal is a customer portal session.
type Portal struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// BalanceTransaction is one change of the account's Stripe balance (forge
// 55f-1): a payment, a refund, a fee of Stripe's own, a payout to the bank.
// Net is what the balance changed by: Amount less Fee.
type BalanceTransaction struct {
	ID            string `json:"id"`
	Category      string `json:"category"` // charge, refund, payout, fee, dispute, ... (Stripe's reporting category)
	Type          string `json:"type"`     // Stripe's own type
	Amount        int64  `json:"amount"`
	Fee           int64  `json:"fee"`
	Net           int64  `json:"net"`
	Currency      string `json:"currency"`
	CreatedAt     string `json:"createdAt"`
	AvailableAt   string `json:"availableAt,omitempty"`
	Description   string `json:"description,omitempty"`
	Source        string `json:"source,omitempty"`        // the object it is about: ch_, re_, po_, ...
	PaymentIntent string `json:"paymentIntent,omitempty"` // of a charge or a refund
}

// BalancePage is balance.list's result.
type BalancePage struct {
	Transactions []BalanceTransaction `json:"transactions"`
	// Cursor is the last transaction given, or the one asked from when
	// there was none; ask again after it.
	Cursor string `json:"cursor,omitempty"`
	More   bool   `json:"more"`
}

// Notice is every event's payload: the Stripe event's id and type, when
// it happened, and the object it is about as the operations give it.
type Notice struct {
	ID     string          `json:"id"`
	Type   string          `json:"type"`
	At     string          `json:"at"`
	Object json.RawMessage `json:"object"`
}

// The events, by the contract's name, with the Stripe event type each is
// (its subscription name, as a webhook endpoint enables it).
var Events = []struct{ Name, Type string }{
	{"checkoutCompleted", "checkout.session.completed"},
	{"checkoutExpired", "checkout.session.expired"},
	{"paymentSucceeded", "payment_intent.succeeded"},
	{"paymentFailed", "payment_intent.payment_failed"},
	{"refundCreated", "refund.created"},
	{"refundUpdated", "refund.updated"},
	{"refundFailed", "refund.failed"},
	{"disputeOpened", "charge.dispute.created"},
	{"disputeClosed", "charge.dispute.closed"},
	{"invoicePaid", "invoice.paid"},
	{"invoicePaymentFailed", "invoice.payment_failed"},
	{"subscriptionCreated", "customer.subscription.created"},
	{"subscriptionUpdated", "customer.subscription.updated"},
	{"subscriptionDeleted", "customer.subscription.deleted"},
}

// EventName is the contract's name for a Stripe event type, "" for one
// the contract does not carry.
func EventName(stripeType string) string {
	for _, e := range Events {
		if e.Type == stripeType {
			return e.Name
		}
	}
	return ""
}

// StripeType is the Stripe event type of a contract event's name.
func StripeType(name string) string {
	for _, e := range Events {
		if e.Name == name {
			return e.Type
		}
	}
	return ""
}

var currency = regexp.MustCompile(`^[a-z]{3}$`)

// CheckCheckout checks checkout.create's arguments the same way for every
// type.
func CheckCheckout(a CheckoutArgs) error {
	switch {
	case a.Key == "":
		return connectors.Errorf(connectors.CodeInvalid, "a Checkout session needs a key")
	case a.Mode != "payment" && a.Mode != "subscription":
		return connectors.Errorf(connectors.CodeInvalid, "mode is payment or subscription, not %q", a.Mode)
	case !strings.HasPrefix(a.SuccessURL, "https://") && !strings.HasPrefix(a.SuccessURL, "http://"):
		return connectors.Errorf(connectors.CodeInvalid, "successUrl is the address the customer comes back to, starting https://")
	case len(a.Lines) == 0 || len(a.Lines) > 100:
		return connectors.Errorf(connectors.CodeInvalid, "a Checkout session takes 1 to 100 lines, not %d", len(a.Lines))
	case a.Mode != "payment" && (a.ShippingAddress != nil || len(a.ShippingOptions) > 0):
		return connectors.Errorf(connectors.CodeInvalid, "shippingAddress and shippingOptions are for a one-off payment")
	case a.ShippingAddress != nil && (len(a.ShippingAddress.Countries) == 0 || slices.ContainsFunc(a.ShippingAddress.Countries, func(c string) bool { return !country.MatchString(c) })):
		return connectors.Errorf(connectors.CodeInvalid, "shippingAddress names the countries it can be sent to, as two capital letters like US")
	case len(a.ShippingOptions) > 5 || (len(a.ShippingOptions) > 0 && a.ShippingAddress == nil):
		return connectors.Errorf(connectors.CodeInvalid, "a session takes at most 5 shippingOptions, with a shippingAddress")
	case a.ExpiresAt != "" && !isTime(a.ExpiresAt):
		return connectors.Errorf(connectors.CodeInvalid, "expiresAt is a time like 2026-12-27T15:00:00Z")
	case a.TrialDays < 0 || (a.TrialDays > 0 && a.Mode != "subscription"):
		return connectors.Errorf(connectors.CodeInvalid, "trialDays is for a subscription, and not below 0")
	case a.Coupon != "" && a.Mode != "subscription":
		return connectors.Errorf(connectors.CodeInvalid, "a coupon is for a subscription")
	}
	for i, o := range a.ShippingOptions {
		if strings.TrimSpace(o.Name) == "" || len(o.Name) > 100 || o.Amount < 0 || o.MinDays < 0 || o.MaxDays < 0 || (o.MaxDays > 0 && o.MinDays > o.MaxDays) {
			return connectors.Errorf(connectors.CodeInvalid, "shipping option %d needs a name of at most 100 characters, an amount of 0 or more, and days that are not back to front", i+1)
		}
	}
	for i, l := range a.Lines {
		if len(l.Images) > 8 {
			return connectors.Errorf(connectors.CodeInvalid, "line %d has more than 8 images", i+1)
		}
		if l.Quantity < 0 {
			return connectors.Errorf(connectors.CodeInvalid, "line %d has a quantity below 0", i+1)
		}
		if l.Price == "" {
			if strings.TrimSpace(l.Name) == "" || l.UnitAmount <= 0 || !currency.MatchString(l.Currency) {
				return connectors.Errorf(connectors.CodeInvalid, "line %d names no price, so it needs a name, a unitAmount above 0 and a currency like usd", i+1)
			}
			if a.Mode == "subscription" {
				return connectors.Errorf(connectors.CodeInvalid, "line %d: a subscription's lines name recurring prices", i+1)
			}
		}
	}
	return nil
}

var country = regexp.MustCompile(`^[A-Z]{2}$`)

func isTime(s string) bool {
	_, err := time.Parse(time.RFC3339, s)
	return err == nil
}

// ValidCurrency is a lowercase three-letter ISO currency code.
func ValidCurrency(c string) bool { return currency.MatchString(c) }

func obj(props string, required ...string) json.RawMessage {
	r := ""
	if len(required) > 0 {
		b, _ := json.Marshal(required)
		r = `,"required":` + string(b)
	}
	return json.RawMessage(`{"type":"object","properties":{` + props + `}` + r + `}`)
}

const metadata = `{"type":"object","additionalProperties":{"type":"string"},"description":"Our own keys and values kept on the object, e.g. the invoice's record id"}`

// The objects' JSON Schemas.
const (
	CustomerSchema = `{"type":"object","description":"A customer","properties":{
  "id":{"type":"string","description":"The customer's id, cus_..."},
  "email":{"type":"string","description":"Their email address"},
  "name":{"type":"string","description":"Their name or their company's"},
  "metadata":` + metadata + `},"required":["id"]}`
	ProductSchema = `{"type":"object","description":"Something sold","properties":{
  "id":{"type":"string","description":"The product's id, prod_..."},
  "name":{"type":"string","description":"Its name"},
  "description":{"type":"string","description":"What it is"},
  "active":{"type":"boolean","description":"Whether it can be bought"}},"required":["id","name","active"]}`
	recurringSchema = `{"type":"object","description":"How often a recurring price bills","properties":{
  "interval":{"type":"string","enum":["day","week","month","year"],"description":"The period"},
  "intervalCount":{"type":"integer","minimum":1,"description":"How many periods between bills; 1 when left out"}},"required":["interval"]}`
	PriceSchema = `{"type":"object","description":"A product's price","properties":{
  "id":{"type":"string","description":"The price's id, price_..."},
  "product":{"type":"string","description":"The product's id"},
  "currency":{"type":"string","description":"Lowercase ISO currency, e.g. usd"},
  "unitAmount":{"type":"integer","description":"The price in the currency's smallest unit, e.g. cents"},
  "recurring":` + recurringSchema + `,
  "nickname":{"type":"string","description":"A name for the price, e.g. Team monthly"},
  "active":{"type":"boolean","description":"Whether it can be used"}},"required":["id","product","currency","unitAmount","active"]}`
	addressSchema = `{"type":"object","description":"An address","properties":{
  "line1":{"type":"string","description":"Street and number"},
  "line2":{"type":"string","description":"Flat or unit"},
  "city":{"type":"string","description":"Town or city"},
  "state":{"type":"string","description":"State or province, as two letters in the United States"},
  "postalCode":{"type":"string","description":"ZIP or postal code"},
  "country":{"type":"string","description":"Country, as two capital letters"}}}`
	SessionSchema = `{"type":"object","description":"A Checkout session: Stripe's payment page","properties":{
  "id":{"type":"string","description":"The session's id, cs_..."},
  "url":{"type":"string","description":"The page to send the customer to, while it is open"},
  "mode":{"type":"string","enum":["payment","subscription"],"description":"payment for a one-off payment, subscription to start a subscription"},
  "status":{"type":"string","enum":["open","complete","expired"],"description":"open until the customer pays or it expires"},
  "paymentStatus":{"type":"string","enum":["paid","unpaid","noPaymentRequired"],"description":"Whether the money was taken; noPaymentRequired for a free trial"},
  "customer":{"type":"string","description":"The customer's id, once known"},
  "customerEmail":{"type":"string","description":"The email address given"},
  "paymentIntent":{"type":"string","description":"The payment's id, in payment mode"},
  "subscription":{"type":"string","description":"The subscription's id, in subscription mode once complete"},
  "invoice":{"type":"string","description":"The invoice's id, when one was made"},
  "amountTotal":{"type":"integer","description":"The total in the currency's smallest unit"},
  "currency":{"type":"string","description":"Lowercase ISO currency"},
  "clientReference":{"type":"string","description":"Our id for what is paid for, as given"},
  "metadata":` + metadata + `,
  "expiresAt":{"type":"string","description":"When an open session expires, RFC 3339"},
  "amountSubtotal":{"type":"integer","description":"The lines alone, before discount, shipping and tax"},
  "amountDiscount":{"type":"integer","description":"What was taken off"},
  "amountShipping":{"type":"integer","description":"What sending it costs"},
  "amountTax":{"type":"integer","description":"The tax Stripe worked out; 0 until the customer has said where they are"},
  "customerName":{"type":"string","description":"The name the customer gave"},
  "customerPhone":{"type":"string","description":"Their phone number, when it was asked for"},
  "billingAddress":` + addressSchema + `,
  "shipTo":{"type":"object","description":"Who it is sent to, when it is sent","properties":{"name":{"type":"string","description":"Their name"},"address":` + addressSchema + `}},
  "shipping":{"type":"object","description":"The way of sending it the customer chose","properties":{"name":{"type":"string","description":"What it is called"},"reference":{"type":"string","description":"Our reference of that option"},"amount":{"type":"integer","description":"What it costs"}}},
  "clientSecret":{"type":"string","description":"What opens the payment form in this customer's browser, when it was asked for with embed; show it to nobody else and keep it nowhere"},
  "publishableKey":{"type":"string","description":"The account's public key, which the form is opened with; empty when the connection has none"}},"required":["id","mode","status","paymentStatus","amountTotal"]}`
	PaymentIntentSchema = `{"type":"object","description":"A payment","properties":{
  "id":{"type":"string","description":"The payment's id, pi_..."},
  "status":{"type":"string","description":"succeeded, processing, requiresPaymentMethod, requiresConfirmation, requiresAction, requiresCapture or canceled"},
  "amount":{"type":"integer","description":"The amount asked, in the currency's smallest unit"},
  "amountReceived":{"type":"integer","description":"The amount taken"},
  "currency":{"type":"string","description":"Lowercase ISO currency"},
  "customer":{"type":"string","description":"The customer's id"},
  "metadata":` + metadata + `},"required":["id","status","amount","amountReceived","currency"]}`
	RefundSchema = `{"type":"object","description":"Money given back on a payment","properties":{
  "id":{"type":"string","description":"The refund's id, re_..."},
  "status":{"type":"string","enum":["pending","requiresAction","succeeded","failed","canceled"],"description":"Where the refund is"},
  "amount":{"type":"integer","description":"The amount given back, in the currency's smallest unit"},
  "currency":{"type":"string","description":"Lowercase ISO currency"},
  "paymentIntent":{"type":"string","description":"The payment refunded"},
  "reason":{"type":"string","description":"duplicate, fraudulent or requestedByCustomer"}},"required":["id","status","amount","currency","paymentIntent"]}`

	// DisputeSchema is Dispute's.
	DisputeSchema = `{"type":"object","description":"A payment the buyer's bank took back, or asks about","properties":{
  "id":{"type":"string","description":"The dispute's id"},
  "status":{"type":"string","description":"needsResponse, underReview, won, lost; warningNeedsResponse, warningUnderReview or warningClosed for a question that took no money; or prevented"},
  "amount":{"type":"integer","description":"How much, in the currency's smallest unit"},
  "currency":{"type":"string","description":"Its currency, lower case"},
  "paymentIntent":{"type":"string","description":"The payment it is about"},
  "reason":{"type":"string","description":"What the buyer said, e.g. fraudulent, productNotReceived, productUnacceptable, duplicate"},
  "dueBy":{"type":"string","description":"When Stripe wants an answer by, RFC 3339; empty when none is awaited"}},"required":["id","status","amount","currency","paymentIntent"]}`
	InvoiceSchema = `{"type":"object","description":"A Stripe invoice, such as a subscription's for each period","properties":{
  "id":{"type":"string","description":"The invoice's id, in_..."},
  "number":{"type":"string","description":"Its number"},
  "status":{"type":"string","enum":["draft","open","paid","uncollectible","void"],"description":"Where it is"},
  "customer":{"type":"string","description":"The customer's id"},
  "subscription":{"type":"string","description":"The subscription it bills, if any"},
  "amountDue":{"type":"integer","description":"The amount due, in the currency's smallest unit"},
  "amountPaid":{"type":"integer","description":"The amount paid"},
  "currency":{"type":"string","description":"Lowercase ISO currency"},
  "hostedUrl":{"type":"string","description":"Stripe's page where the customer sees and pays it"},
  "paidAt":{"type":"string","description":"When it was paid, RFC 3339"},
  "periodStart":{"type":"string","description":"The start of the period it bills, RFC 3339"},
  "periodEnd":{"type":"string","description":"The end of the period it bills, RFC 3339"}},"required":["id","status","amountDue","amountPaid","currency"]}`
	itemSchema = `{"type":"object","description":"A price on the subscription","properties":{
  "id":{"type":"string","description":"The item's id, si_..."},
  "price":{"type":"string","description":"The price's id"},
  "quantity":{"type":"integer","description":"How many, e.g. seats"}},"required":["id","price","quantity"]}`
	SubscriptionSchema = `{"type":"object","description":"A subscription","properties":{
  "id":{"type":"string","description":"The subscription's id, sub_..."},
  "status":{"type":"string","enum":["trialing","active","pastDue","unpaid","canceled","incomplete","incompleteExpired","paused"],"description":"Where it is: active and trialing are paid up"},
  "customer":{"type":"string","description":"The customer's id"},
  "items":{"type":"array","items":` + itemSchema + `,"description":"Its prices and quantities"},
  "currentPeriodEnd":{"type":"string","description":"When the period paid for ends and the next bill is due, RFC 3339"},
  "cancelAtPeriodEnd":{"type":"boolean","description":"Whether it ends at the end of the period instead of renewing"},
  "trialEnd":{"type":"string","description":"When a trial ends, RFC 3339"},
  "metadata":` + metadata + `,
  "invoice":{"type":"string","description":"Its latest invoice, in_..., the first of one just started"},
  "paymentMethod":{"type":"string","description":"What its bills are charged to, pm_..., with which another subscription of the same customer can be created"},
  "card":{"type":"object","description":"The card its bills are charged to, only when the subscription was read or created, not in an event","properties":{
    "fingerprint":{"type":"string","description":"The same for one card number each time it is given in this Stripe account, whoever gives it"},
    "funding":{"type":"string","enum":["credit","debit","prepaid","unknown"],"description":"What kind of card it is"},
    "brand":{"type":"string","description":"Whose card it is, such as visa"},
    "last4":{"type":"string","description":"The last four digits of its number"}}}},"required":["id","status","customer","items","cancelAtPeriodEnd"]}`
	CouponSchema = `{"type":"object","description":"A percentage off a subscription's bills for some months","properties":{
  "id":{"type":"string","description":"The coupon's id"},
  "name":{"type":"string","description":"Its name, printed on the bills it is taken off"},
  "percentOff":{"type":"integer","description":"The percentage taken off; 100 is free"},
  "months":{"type":"integer","description":"For how many months from when a subscription is given it; 0 is for as long as the subscription lasts"}},"required":["id","percentOff","months"]}`
	PortalSchema = `{"type":"object","description":"A customer portal session","properties":{
  "id":{"type":"string","description":"The session's id"},
  "url":{"type":"string","description":"The page to send the customer to, where they change their card, plan or cancel"}},"required":["id","url"]}`
	BalanceTransactionSchema = `{"type":"object","description":"One change of the Stripe balance","properties":{
  "id":{"type":"string","description":"The transaction's id, txn_..."},
  "category":{"type":"string","description":"What it is for accounting: charge (a payment), refund, payout (to the bank), fee (Stripe's own), dispute, disputeReversal, payoutReversal, refundFailure, otherAdjustment and more"},
  "type":{"type":"string","description":"Stripe's own type, e.g. stripeFee"},
  "amount":{"type":"integer","description":"The gross amount in the currency's smallest unit; below 0 when money leaves"},
  "fee":{"type":"integer","description":"What Stripe took for it"},
  "net":{"type":"integer","description":"What the balance changed by: amount less fee"},
  "currency":{"type":"string","description":"Lowercase ISO currency of the balance"},
  "createdAt":{"type":"string","description":"When it happened, RFC 3339"},
  "availableAt":{"type":"string","description":"When the money can be paid out, RFC 3339"},
  "description":{"type":"string","description":"Stripe's words for it"},
  "source":{"type":"string","description":"The object it is about: a charge, refund or payout"},
  "paymentIntent":{"type":"string","description":"The payment, for a charge or a refund"}},"required":["id","category","type","amount","fee","net","currency","createdAt"]}`
	lineSchema = `{"type":"object","description":"A line: a price, or a name, amount and currency for a one-off line","properties":{
  "price":{"type":"string","description":"A price's id"},
  "name":{"type":"string","description":"A one-off line's name"},
  "unitAmount":{"type":"integer","minimum":1,"description":"A one-off line's amount, in the currency's smallest unit"},
  "currency":{"type":"string","description":"A one-off line's currency, e.g. usd"},
  "quantity":{"type":"integer","minimum":1,"description":"How many; 1 when left out"},
  "description":{"type":"string","description":"More about a one-off line, such as the size chosen"},
  "images":{"type":"array","maxItems":8,"items":{"type":"string"},"description":"Addresses of pictures of a one-off line, which anybody can open"},
  "taxCode":{"type":"string","description":"Stripe's tax code for what a one-off line is, e.g. txcd_10000000, with automaticTax"}}}`
	shippingOptionSchema = `{"type":"object","description":"One way of sending it","properties":{
  "name":{"type":"string","description":"What the customer sees it called, e.g. Standard post"},
  "amount":{"type":"integer","minimum":0,"description":"What it costs, in the smallest unit of the lines' currency; 0 is free"},
  "reference":{"type":"string","description":"Our id for it, given back when it was chosen"},
  "minDays":{"type":"integer","minimum":1,"description":"The fewest business days it takes"},
  "maxDays":{"type":"integer","minimum":1,"description":"The most business days it takes"},
  "taxCode":{"type":"string","description":"Stripe's tax code for it with automaticTax; that of shipping when left out"}},"required":["name","amount"]}`
)

// noticeSchema is an event's payload schema, about an object of schema.
func noticeSchema(schema string) json.RawMessage {
	return obj(`"id":{"type":"string","description":"The Stripe event's id, evt_..."},
  "type":{"type":"string","description":"The Stripe event's type, e.g. invoice.paid"},
  "at":{"type":"string","description":"When it happened, RFC 3339"},
  "object":`+schema, "id", "type", "at", "object")
}

const (
	exCustomer     = `{"id":"cus_1","email":"dana@ledgerly.test","name":"Ledgerly","metadata":{"company":"c-1"}}`
	exProduct      = `{"id":"prod_1","name":"Axiom Team","active":true}`
	exPrice        = `{"id":"price_1","product":"prod_1","currency":"usd","unitAmount":2900,"recurring":{"interval":"month","intervalCount":1},"nickname":"Team monthly","active":true}`
	exSession      = `{"id":"cs_1","url":"https://checkout.stripe.com/c/pay/cs_1","mode":"payment","status":"open","paymentStatus":"unpaid","customer":"cus_1","paymentIntent":"pi_1","amountTotal":12000,"currency":"usd","clientReference":"inv-1042","expiresAt":"2026-12-12T15:00:00Z"}`
	exSessionPaid  = `{"id":"cs_1","mode":"payment","status":"complete","paymentStatus":"paid","customer":"cus_1","paymentIntent":"pi_1","amountTotal":12000,"currency":"usd","clientReference":"inv-1042"}`
	exPayment      = `{"id":"pi_1","status":"succeeded","amount":12000,"amountReceived":12000,"currency":"usd","customer":"cus_1"}`
	exDispute      = `{"id":"du_1","status":"needsResponse","amount":12000,"currency":"usd","paymentIntent":"pi_1","reason":"productNotReceived","dueBy":"2026-12-20T00:00:00Z"}`
	exRefund       = `{"id":"re_1","status":"succeeded","amount":2000,"currency":"usd","paymentIntent":"pi_1","reason":"requestedByCustomer"}`
	exInvoice      = `{"id":"in_1","number":"AX-0001","status":"paid","customer":"cus_1","subscription":"sub_1","amountDue":2900,"amountPaid":2900,"currency":"usd","paidAt":"2026-12-11T15:00:00Z","periodStart":"2026-12-11T15:00:00Z","periodEnd":"2027-01-11T15:00:00Z"}`
	exSubscription = `{"id":"sub_1","status":"active","customer":"cus_1","items":[{"id":"si_1","price":"price_1","quantity":3}],"currentPeriodEnd":"2027-01-11T15:00:00Z","cancelAtPeriodEnd":false}`
)

func notice(id, typ, object string) json.RawMessage {
	return json.RawMessage(`{"id":"` + id + `","type":"` + typ + `","at":"2026-12-11T15:00:00Z","object":` + object + `}`)
}

// Contract is payments.stripe@1.
func Contract() connectors.Contract {
	retryable := []string{connectors.CodeRateLimited, connectors.CodeUnavailable}
	errs := func(more ...string) []string {
		return append(append([]string{connectors.CodeAuth}, more...), retryable...)
	}
	both := []string{connectors.DeliveryWatch, connectors.DeliveryCallback}
	byID := func(what string) json.RawMessage {
		return obj(`"id":{"type":"string","description":"The `+what+`'s id"}`, "id")
	}
	ex := func(args, result string) []connectors.Example {
		return []connectors.Example{{Args: json.RawMessage(args), Result: json.RawMessage(result)}}
	}
	var events []connectors.EventDef
	for _, e := range []struct {
		name, title, desc, schema, example string
	}{
		{"checkoutCompleted", "Checkout completed", "A customer finished a Checkout session: in payment mode the money was taken (paymentStatus paid) or is on its way; in subscription mode the subscription exists. Mark what was paid for (its clientReference) as paid once, keyed by the event.", SessionSchema, exSessionPaid},
		{"checkoutExpired", "Checkout expired", "A Checkout session expired without being paid.", SessionSchema, `{"id":"cs_2","mode":"payment","status":"expired","paymentStatus":"unpaid","amountTotal":12000,"currency":"usd"}`},
		{"paymentSucceeded", "Payment succeeded", "A payment's money was taken.", PaymentIntentSchema, exPayment},
		{"paymentFailed", "Payment failed", "A payment attempt failed, such as a declined card; the customer may try again.", PaymentIntentSchema, `{"id":"pi_2","status":"requiresPaymentMethod","amount":12000,"amountReceived":0,"currency":"usd","customer":"cus_1"}`},
		{"refundCreated", "Refund made", "Money was given back on a payment, by refund.create or by somebody on Stripe's own pages. Compare it with the refunds already known, by its id, before recording it.", RefundSchema, exRefund},
		{"refundUpdated", "Refund updated", "A refund's status changed, such as from pending to succeeded or failed.", RefundSchema, exRefund},
		{"refundFailed", "Refund failed", "A refund could not be made after all, such as to a card that was closed: the money is back in the Stripe balance.", RefundSchema, `{"id":"re_2","status":"failed","amount":2000,"currency":"usd","paymentIntent":"pi_1"}`},
		{"disputeOpened", "Payment disputed", "A buyer's bank took a payment back, or asks about it. Somebody must answer on Stripe's page before dueBy, or the money is lost.", DisputeSchema, exDispute},
		{"disputeClosed", "Dispute decided", "A dispute is over: won, and the money comes back, or lost.", DisputeSchema, `{"id":"du_1","status":"won","amount":12000,"currency":"usd","paymentIntent":"pi_1","reason":"productNotReceived"}`},
		{"invoicePaid", "Invoice paid", "A Stripe invoice was paid, such as a subscription's renewal; record and post it once, keyed by the event.", InvoiceSchema, exInvoice},
		{"invoicePaymentFailed", "Invoice payment failed", "Paying a Stripe invoice failed, such as a renewal on an expired card; Stripe tries again on its schedule.", InvoiceSchema, `{"id":"in_2","status":"open","customer":"cus_1","subscription":"sub_1","amountDue":2900,"amountPaid":0,"currency":"usd"}`},
		{"subscriptionCreated", "Subscription created", "A subscription began.", SubscriptionSchema, exSubscription},
		{"subscriptionUpdated", "Subscription updated", "A subscription changed: its status (trialing to active, active to pastDue), its quantity or price, or its cancelAtPeriodEnd. Events may come twice and out of order: compare with what is kept.", SubscriptionSchema, exSubscription},
		{"subscriptionDeleted", "Subscription ended", "A subscription ended (canceled).", SubscriptionSchema, `{"id":"sub_1","status":"canceled","customer":"cus_1","items":[{"id":"si_1","price":"price_1","quantity":3}],"cancelAtPeriodEnd":false}`},
	} {
		events = append(events, connectors.EventDef{
			ID: e.name, Title: e.title, Description: e.desc,
			Payload: noticeSchema(e.schema), Example: notice("evt_"+e.name, StripeType(e.name), e.example),
			IDFields: []string{"id"}, Delivery: both, Subscription: StripeType(e.name),
		})
	}
	return connectors.Contract{
		ID: ContractID, Version: 1,
		Meta: connectors.Meta{Title: "Payments (Stripe)", Description: "Takes payments through a Stripe account the tenant owns: customers, products and prices, Checkout sessions (Stripe's payment page) for one-off payments and subscriptions, payments and refunds, what changed the Stripe balance (fees and payouts), Stripe's invoices, subscriptions (changing a quantity such as seats, canceling) and the customer portal; and Stripe's events back: Checkout completed, payments, refunds, invoices paid or failed, subscriptions created, changed and ended. Amounts are integers in the currency's smallest unit (cents). Every create is keyed, so a retried call makes one object.", Tags: []string{"payments", "stripe", "billing", "subscriptions", "invoices", "checkout"}},
		Operations: []connectors.Operation{
			{
				ID: "check", Title: "Check", Description: "Signs in: whether the connection's secret key works, and whether it is a test-mode key.",
				Effect: connectors.EffectRead, Args: obj(``),
				Result:   obj(`"ok":{"type":"boolean","description":"Always true: a failure is an error"},"livemode":{"type":"boolean","description":"Whether the key moves real money"},"embeds":{"type":"boolean","description":"Whether the payment form can be shown inside a page of one's own: the connection has a publishable key"}`, "ok", "livemode", "embeds"),
				Examples: ex(`{}`, `{"ok":true,"livemode":false,"embeds":true}`),
				Errors:   []string{connectors.CodeAuth, connectors.CodeUnavailable},
			},
			{
				ID: "customer.create", Title: "Create a customer", Description: "Makes a Stripe customer for someone who pays, such as a CRM company; keep its id on the company.",
				Effect: connectors.EffectWrite, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for this customer, so a retried call makes one"},
  "email":{"type":"string","description":"Where Stripe sends receipts"},
  "name":{"type":"string","description":"The customer's or company's name"},
  "metadata":`+metadata, "key"),
				Result: json.RawMessage(CustomerSchema), Examples: ex(`{"key":"company-c-1","email":"dana@ledgerly.test","name":"Ledgerly","metadata":{"company":"c-1"}}`, exCustomer),
				Errors: errs(connectors.CodeInvalid, connectors.CodeConflict),
			},
			{
				ID: "customer.get", Title: "Read a customer", Description: "A customer by id.",
				Effect: connectors.EffectRead, Args: byID("customer"),
				Result: json.RawMessage(CustomerSchema), Examples: ex(`{"id":"cus_1"}`, exCustomer),
				Errors: errs(connectors.CodeNotFound),
			},
			{
				ID: "product.create", Title: "Create a product", Description: "Makes a product, such as a plan or an item sold; its prices are made with price.create.",
				Effect: connectors.EffectWrite, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for this product, so a retried call makes one"},
  "name":{"type":"string","description":"Its name, shown at Checkout and on invoices"},
  "description":{"type":"string","description":"What it is"}`, "key", "name"),
				Result: json.RawMessage(ProductSchema), Examples: ex(`{"key":"item-team","name":"Axiom Team"}`, exProduct),
				Errors: errs(connectors.CodeInvalid, connectors.CodeConflict),
			},
			{
				ID: "price.create", Title: "Create a price", Description: "Makes a price for a product: once, or recurring each day, week, month or year. Prices do not change; make a new one and use it instead.",
				Effect: connectors.EffectWrite, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for this price, so a retried call makes one"},
  "product":{"type":"string","description":"The product's id"},
  "currency":{"type":"string","description":"Lowercase ISO currency, e.g. usd"},
  "unitAmount":{"type":"integer","minimum":0,"description":"The price in the currency's smallest unit, e.g. 2900 for $29.00"},
  "recurring":`+recurringSchema+`,
  "nickname":{"type":"string","description":"A name for the price, e.g. Team monthly"}`, "key", "product", "currency", "unitAmount"),
				Result: json.RawMessage(PriceSchema), Examples: ex(`{"key":"item-team-monthly","product":"prod_1","currency":"usd","unitAmount":2900,"recurring":{"interval":"month"},"nickname":"Team monthly"}`, exPrice),
				Errors: errs(connectors.CodeInvalid, connectors.CodeNotFound, connectors.CodeConflict),
			},
			{
				ID: "checkout.create", Title: "Make a Checkout session", Description: "Makes a Checkout session, Stripe's payment page, and gives its url to send the customer to: payment mode for a one-off payment (an invoice's Pay now), subscription mode to start a subscription on recurring prices, with an optional trial. clientReference is our id for what is paid for, given back when the checkoutCompleted event comes.",
				Effect: connectors.EffectWrite, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for this session, so a retried call makes one"},
  "mode":{"type":"string","enum":["payment","subscription"],"description":"payment or subscription"},
  "customer":{"type":"string","description":"An existing customer's id"},
  "customerEmail":{"type":"string","description":"The email address to fill in when there is no customer yet"},
  "lines":{"type":"array","minItems":1,"maxItems":100,"items":`+lineSchema+`,"description":"What is bought"},
  "successUrl":{"type":"string","description":"Where the customer goes after paying"},
  "cancelUrl":{"type":"string","description":"Where the customer goes if they go back"},
  "trialDays":{"type":"integer","minimum":1,"description":"Days of free trial, in subscription mode"},
  "cardOnly":{"type":"boolean","description":"Take only a card (or a wallet holding one), so that the subscription has a card with a fingerprint"},
  "clientReference":{"type":"string","description":"Our id for what is paid for, e.g. the invoice's record id"},
  "metadata":`+metadata+`,
  "shippingAddress":{"type":"object","description":"Ask where to send it","properties":{"countries":{"type":"array","minItems":1,"items":{"type":"string"},"description":"The countries it can be sent to, as two capital letters"}},"required":["countries"]},
  "shippingOptions":{"type":"array","maxItems":5,"items":`+shippingOptionSchema+`,"description":"The ways of sending it the customer chooses from, with a shippingAddress"},
  "automaticTax":{"type":"boolean","description":"Have Stripe Tax add the tax for where the customer is; the account must have it turned on. Prices are then without tax"},
  "expiresAt":{"type":"string","description":"When it can no longer be paid, RFC 3339, 30 minutes to 24 hours from now; 24 hours when left out"},
  "embed":{"type":"boolean","description":"Ask for Stripe's payment form inside a page of your own, opened with the clientSecret and publishableKey given back, instead of a page of Stripe's. The customer comes back to successUrl once done. A connection without a publishable key gives a url as ever"},
  "coupon":{"type":"string","description":"In subscription mode, a coupon's id (coupon.create): its percentage is off the first bills"}`, "key", "mode", "lines", "successUrl"),
				Result: json.RawMessage(SessionSchema), Examples: ex(`{"key":"inv-1042-pay-1","mode":"payment","customer":"cus_1","lines":[{"name":"Invoice AX-1042","unitAmount":12000,"currency":"usd","quantity":1}],"successUrl":"https://ledgerly.test/paid","clientReference":"inv-1042"}`, exSession),
				Errors: errs(connectors.CodeInvalid, connectors.CodeNotFound, connectors.CodeConflict),
			},
			{
				ID: "checkout.get", Title: "Read a Checkout session", Description: "A Checkout session by id: whether it was paid, and the payment, subscription and customer it made.",
				Effect: connectors.EffectRead, Args: obj(`"id":{"type":"string","description":"The session's id"},
  "embed":{"type":"boolean","description":"Give what opens its form in the customer's browser too, while it is open: clientSecret and publishableKey"}`, "id"),
				Result: json.RawMessage(SessionSchema), Examples: ex(`{"id":"cs_1"}`, exSessionPaid),
				Errors: errs(connectors.CodeNotFound),
			},
			{
				ID: "checkout.expire", Title: "Close a Checkout session", Description: "Closes an open Checkout session, so that it can no longer be paid, such as when what is in it is no longer kept for the customer; the checkoutExpired event follows. One already closed is given as it is; one that was paid is refused.",
				Effect: connectors.EffectWrite, Args: byID("session"),
				Result: json.RawMessage(SessionSchema), Examples: ex(`{"id":"cs_2"}`, `{"id":"cs_2","mode":"payment","status":"expired","paymentStatus":"unpaid","amountTotal":12000,"currency":"usd"}`),
				Errors: errs(connectors.CodeNotFound, connectors.CodeConflict),
			},
			{
				ID: "payment.get", Title: "Read a payment", Description: "A payment (payment intent) by id: its status and the amount taken.",
				Effect: connectors.EffectRead, Args: byID("payment"),
				Result: json.RawMessage(PaymentIntentSchema), Examples: ex(`{"id":"pi_1"}`, exPayment),
				Errors: errs(connectors.CodeNotFound),
			},
			{
				ID: "invoice.payment", Title: "Find what paid a Stripe invoice", Description: "The payment that paid a Stripe invoice, such as a subscription's first, to give it back with refund.create; payment is empty when nothing was paid, as in a trial.",
				Effect: connectors.EffectRead, Args: byID("invoice"),
				Result:   obj(`"payment":{"type":"string","description":"The payment's id, pi_..., or empty"}`, "payment"),
				Examples: ex(`{"id":"in_1"}`, `{"payment":"pi_2"}`),
				Errors:   errs(connectors.CodeInvalid),
			},
			{
				ID: "payment.invoice", Title: "Find a payment's Stripe invoice", Description: "The Stripe invoice a payment paid, such as a subscription's for a period; invoice is empty for a payment that paid none.",
				Effect: connectors.EffectRead, Args: byID("payment"),
				Result:   obj(`"invoice":{"type":"string","description":"The invoice's id, in_..., or empty"}`, "invoice"),
				Examples: ex(`{"id":"pi_2"}`, `{"invoice":"in_1"}`),
				Errors:   errs(connectors.CodeInvalid),
			},
			{
				ID: "balance.list", Title: "List what changed the Stripe balance", Description: "The changes of the Stripe balance, oldest first: each payment with the fee Stripe took, refunds, Stripe's own fees and payouts to the bank. Ask after the last transaction seen, or from a time to start; cursor is where to go on, and more says whether there is more now.",
				Effect: connectors.EffectRead,
				Args: obj(`"after":{"type":"string","description":"Give what came after this transaction (a cursor of an earlier call)"},
  "from":{"type":"string","description":"Without after: give what came at or after this time, RFC 3339"},
  "limit":{"type":"integer","minimum":1,"maximum":100,"description":"At most this many; 100 when left out"}`),
				Result: obj(`"transactions":{"type":"array","items":`+BalanceTransactionSchema+`,"description":"Oldest first"},
  "cursor":{"type":"string","description":"The last transaction given, to ask after next; empty when nothing has happened yet"},
  "more":{"type":"boolean","description":"Whether there are more after these"}`, "transactions", "more"),
				Examples: ex(`{"from":"2026-12-01T00:00:00Z"}`, `{"transactions":[{"id":"txn_1","category":"charge","type":"charge","amount":12000,"fee":378,"net":11622,"currency":"usd","createdAt":"2026-12-11T15:00:00Z","source":"ch_1","paymentIntent":"pi_1"}],"cursor":"txn_1","more":false}`),
				Errors:   errs(connectors.CodeInvalid, connectors.CodeNotFound),
			},
			{
				ID: "refund.create", Title: "Refund a payment", Description: "Gives money back on a payment: all of it, or amount. It moves money, so it asks before it runs.",
				Effect: connectors.EffectSend, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for this refund, so a retried call refunds once"},
  "paymentIntent":{"type":"string","description":"The payment's id"},
  "amount":{"type":"integer","minimum":1,"description":"How much to give back, in the currency's smallest unit; all of what is left when left out"},
  "reason":{"type":"string","enum":["duplicate","fraudulent","requestedByCustomer"],"description":"Why"}`, "key", "paymentIntent"),
				Result: json.RawMessage(RefundSchema), Examples: ex(`{"key":"inv-1042-refund-1","paymentIntent":"pi_1","amount":2000,"reason":"requestedByCustomer"}`, exRefund),
				Errors: errs(connectors.CodeInvalid, connectors.CodeNotFound, connectors.CodeConflict),
			},
			{
				ID: "invoice.get", Title: "Read a Stripe invoice", Description: "A Stripe invoice by id, such as the one a subscription made for a period.",
				Effect: connectors.EffectRead, Args: byID("invoice"),
				Result: json.RawMessage(InvoiceSchema), Examples: ex(`{"id":"in_1"}`, exInvoice),
				Errors: errs(connectors.CodeNotFound),
			},
			{
				ID: "coupon.create", Title: "Create a coupon", Description: "Makes a coupon: a percentage off a subscription's bills, 100 for free, for some months from when it is given or, without months, until it is taken away or the subscription ends. Give it to a subscription with subscription.update, or to a new one with checkout.create. On a yearly price a coupon of any length takes its percentage off the whole year's bill if that falls within its months.",
				Effect: connectors.EffectWrite, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for this coupon, so a retried call makes one"},
  "name":{"type":"string","maxLength":40,"description":"Its name, printed on the bills it is taken off, e.g. Holidays"},
  "percentOff":{"type":"integer","minimum":1,"maximum":100,"description":"The percentage taken off; 100 is free"},
  "months":{"type":"integer","minimum":1,"maximum":36,"description":"For how many months; left out, for as long as the subscription lasts"}`, "key", "name", "percentOff"),
				Result: json.RawMessage(CouponSchema), Examples: ex(`{"key":"discount-holidays","name":"Holidays","percentOff":50,"months":1}`, `{"id":"cpn_1","name":"Holidays","percentOff":50,"months":1}`),
				Errors: errs(connectors.CodeInvalid, connectors.CodeConflict),
			},
			{
				ID: "subscription.get", Title: "Read a subscription", Description: "A subscription by id: its status, items and quantities, and when its period ends.",
				Effect: connectors.EffectRead, Args: byID("subscription"),
				Result: json.RawMessage(SubscriptionSchema), Examples: ex(`{"id":"sub_1"}`, exSubscription),
				Errors: errs(connectors.CodeNotFound),
			},
			{
				ID: "subscription.create", Title: "Start a subscription", Description: "Starts another subscription for a customer who gave a card before, charged to that card without asking them again: take customer and paymentMethod from a subscription of theirs. With trialEnd nothing is charged until then; without it the first bill is charged now, and the subscription is incomplete when the card refuses it, or not started at all with orNothing. For a customer's first subscription use checkout.create, where they give the card.",
				Effect: connectors.EffectWrite, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for this subscription, so a retried call starts one"},
  "customer":{"type":"string","description":"The customer's id"},
  "paymentMethod":{"type":"string","description":"What to charge, pm_..., as a subscription of the customer's gives it"},
  "price":{"type":"string","description":"The recurring price's id"},
  "quantity":{"type":"integer","minimum":1,"description":"How many, such as seats; 1 when left out"},
  "trialEnd":{"type":"string","description":"When a free trial ends and the first bill is charged, RFC 3339; no trial when left out"},
  "orNothing":{"type":"boolean","description":"true starts none when the card refuses the first bill, and answers with the refusal; a new try then needs a new key"},
  "metadata":`+metadata, "key", "customer", "paymentMethod", "price"),
				Result: json.RawMessage(SubscriptionSchema), Examples: ex(`{"key":"signup-1-plan","customer":"cus_1","paymentMethod":"pm_1","price":"price_2","trialEnd":"2027-01-28T15:00:00Z"}`, `{"id":"sub_2","status":"trialing","customer":"cus_1","items":[{"id":"si_2","price":"price_2","quantity":1}],"currentPeriodEnd":"2027-01-28T15:00:00Z","trialEnd":"2027-01-28T15:00:00Z","cancelAtPeriodEnd":false,"paymentMethod":"pm_1","card":{"fingerprint":"Xt5EWLLDS7FJjR1c","funding":"credit","brand":"visa","last4":"4242"}}`),
				Errors: errs(connectors.CodeNotFound, connectors.CodeInvalid),
			},
			{
				ID: "subscription.update", Title: "Change a subscription", Description: "Changes a subscription's one item: its quantity (such as seats) or its price (a plan change), prorated by default; whether it cancels at the end of the period (false takes a cancel back); whether its trial ends now; or the coupon taken off its next bills.",
				Effect: connectors.EffectWrite, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for this change, so a retried call changes it once"},
  "id":{"type":"string","description":"The subscription's id"},
  "quantity":{"type":"integer","minimum":1,"description":"The new quantity"},
  "price":{"type":"string","description":"The new price's id"},
  "cancelAtPeriodEnd":{"type":"boolean","description":"true ends it at the end of the period, false keeps it renewing"},
  "endTrial":{"type":"boolean","description":"true ends its trial now: the card is charged at once and the first period begins"},
  "prorate":{"type":"boolean","description":"Whether to charge or credit the difference for the rest of the period; true when left out"},
  "orNothing":{"type":"boolean","description":"true charges the difference now rather than on the next bill, and changes nothing when the card refuses it; a new try then needs a new key"},
  "prorateAt":{"type":"string","description":"The moment the difference is worked out for, RFC 3339, as subscription.preview was asked for, so that it comes out the same; now when left out"},
  "coupon":{"type":"string","description":"A coupon's id: its percentage is off the bills of its months from now, in place of any discount the subscription has"},
  "removeDiscount":{"type":"boolean","description":"true takes away the discount it has"},
  "metadata":{"type":"object","additionalProperties":{"type":"string"},"description":"Our own keys and values to keep on it beside those it has; an empty value removes its key"}`, "key", "id"),
				Result: json.RawMessage(SubscriptionSchema), Examples: ex(`{"key":"seats-sub_1-4","id":"sub_1","quantity":4}`, `{"id":"sub_1","status":"active","customer":"cus_1","items":[{"id":"si_1","price":"price_1","quantity":4}],"currentPeriodEnd":"2027-01-11T15:00:00Z","cancelAtPeriodEnd":false}`),
				Errors: errs(connectors.CodeInvalid, connectors.CodeNotFound, connectors.CodeConflict),
			},
			{
				ID: "subscription.preview", Title: "Preview another price", Description: "What changing a subscription to another price now would charge now: the rest of the period at the new price less what is left of the old, or a whole new period when the price is charged as often as another. Nothing is changed. To make the change at this amount, give subscription.update the same price and prorateAt, with orNothing. A subscription with a change planned for the end of its period is refused.",
				Effect: connectors.EffectRead,
				Args: obj(`"id":{"type":"string","description":"The subscription's id"},
  "price":{"type":"string","description":"The price it would change to"},
  "quantity":{"type":"integer","minimum":1,"description":"How many of it; as many as now when left out"},
  "removeDiscount":{"type":"boolean","description":"true works it out without the discount it has"},
  "prorateAt":{"type":"string","description":"The moment it is worked out for, RFC 3339"}`, "id", "price", "prorateAt"),
				Result: obj(`"amountDue":{"type":"integer","description":"What would be charged now, in the currency's smallest unit; never below 0"},
  "currency":{"type":"string","description":"The currency, as three small letters"},
  "prorateAt":{"type":"string","description":"The moment it was worked out for"}`, "amountDue", "currency", "prorateAt"),
				Examples: ex(`{"id":"sub_1","price":"price_2","prorateAt":"2026-12-29T15:00:00Z"}`, `{"amountDue":1523,"currency":"usd","prorateAt":"2026-12-29T15:00:00Z"}`),
				Errors:   errs(connectors.CodeInvalid, connectors.CodeNotFound, connectors.CodeConflict),
			},
			{
				ID: "subscription.plan", Title: "Plan another price", Description: "Has a paid subscription change to another price when the period paid for ends, such as a smaller plan: nothing is charged or given back now, the next bill is the new price's, and a discount it has ends with the old one. Planned again, the last one counts. Without a price it takes back what was planned. Canceling the subscription, or changing its price now, takes it back too.",
				Effect: connectors.EffectWrite, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for this plan, so a retried call makes one"},
  "id":{"type":"string","description":"The subscription's id"},
  "price":{"type":"string","description":"The price that begins then; left out, what was planned is taken back"},
  "quantity":{"type":"integer","minimum":1,"description":"How many of it; 1 when left out"},
  "metadata":{"type":"object","additionalProperties":{"type":"string"},"description":"Our own keys and values the subscription gets when the price begins; an empty value removes its key"}`, "key", "id"),
				Result: json.RawMessage(SubscriptionSchema), Examples: ex(`{"key":"plan-sub_1-1","id":"sub_1","price":"price_2","metadata":{"item":"ideas"}}`, exSubscription),
				Errors: errs(connectors.CodeInvalid, connectors.CodeNotFound, connectors.CodeConflict),
			},
			{
				ID: "subscription.cancel", Title: "Cancel a subscription", Description: "Ends a subscription now; to end it at the end of the period instead, use subscription.update with cancelAtPeriodEnd.",
				Effect: connectors.EffectWrite, Destructive: true, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for this cancel"},
  "id":{"type":"string","description":"The subscription's id"}`, "key", "id"),
				Result: json.RawMessage(SubscriptionSchema), Examples: ex(`{"key":"cancel-sub_1","id":"sub_1"}`, `{"id":"sub_1","status":"canceled","customer":"cus_1","items":[{"id":"si_1","price":"price_1","quantity":3}],"cancelAtPeriodEnd":false}`),
				Errors: errs(connectors.CodeNotFound),
			},
			{
				ID: "portal.create", Title: "Open the customer portal", Description: "Makes a customer portal session and gives its url: Stripe's page where the customer changes their card or plan, sees their invoices, or cancels. The card they give there is then charged for each of their subscriptions that has no other card of its own.",
				Effect: connectors.EffectWrite,
				Args: obj(`"customer":{"type":"string","description":"The customer's id"},
  "returnUrl":{"type":"string","description":"Where the customer goes when they leave the portal"}`, "customer", "returnUrl"),
				Result: json.RawMessage(PortalSchema), Examples: ex(`{"customer":"cus_1","returnUrl":"https://ledgerly.test/account"}`, `{"id":"bps_1","url":"https://billing.stripe.com/p/session/bps_1"}`),
				Errors: errs(connectors.CodeInvalid, connectors.CodeNotFound),
			},
		},
		Events: events,
	}
}

// Contribute registers payments.stripe@1.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, "payments", []connectors.Contract{Contract()}, nil)
}
