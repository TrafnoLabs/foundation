package appcatalogdto

import (
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// SaleItem is a subscription item of the seller's (forge 88j-2).
type SaleItem struct {
	Item  string `json:"item"`
	Name  string `json:"name"`
	Price string `json:"price"`
	App   string `json:"app"`
	Seats int    `json:"seats"` // the people it includes; 0 is as many as there are
	Extra bool   `json:"extra"` // it only adds people to another subscription
	// Members is one whose people are the tenant's members (forge 79b-1)
	Members bool `json:"members"`
	// Interval is month or year (forge 88m-1)
	Interval string `json:"interval"`
	Rate     string `json:"rate"`  // what it costs each time
	Ended    bool   `json:"ended"` // no longer sold
	// For the sign-up page (forge 88k-2)
	Plan   bool   `json:"plan"`   // each person's own plan, charged beside a bundle
	SignUp bool   `json:"signUp"` // on the page
	Trial  bool   `json:"trial"`  // can be tried there first
	Preset string `json:"preset"` // the invitation preset its workspace is made as
}

// Subscription is one of the seller's subscriptions.
type Subscription struct {
	Subscription string `json:"subscription"`
	Customer     string `json:"customer"`
	Item         string `json:"item"`
	App          string `json:"app"`
	TenantID     string `json:"tenantId"` // "" until joined
	Status       string `json:"status"`
	Paid         Paid   `json:"paid"`
	// What is billed (forge 88m-1)
	ItemID        string `json:"itemId"`
	CustomerID    string `json:"customerId"`
	Quantity      int    `json:"quantity"`
	Extra         bool   `json:"extra"`
	People        int    `json:"people"`
	Rate          string `json:"rate"`
	Interval      string `json:"interval"`
	Monthly       int64  `json:"monthly"` // in cents, what it brings a month now
	Discount      string `json:"discount"`
	DiscountName  string `json:"discountName"`
	DiscountOff   int    `json:"discountOff"`
	DiscountUntil string `json:"discountUntil"` // RFC 3339, "" for none or for as long as it is subscribed
	NextDiscount  string `json:"nextDiscount"`  // one that has not begun, given when it does
	Next          string `json:"next"`          // what it changes to when its period ends, by name
}

// Discount is a percentage off monthly bills (forge 88m-2).
type Discount struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Percent int      `json:"percent"`
	Lasts   string   `json:"lasts"` // months, untilEnd or forever
	Months  int      `json:"months"`
	Items   []string `json:"items"`
	Offered bool     `json:"offered"`
	From    string   `json:"from"`
	Until   string   `json:"until"`
	Active  bool     `json:"active"`
}

// NamedOf is how many people a tenant named for an application.
type NamedOf struct {
	TenantID string `json:"tenantId"`
	App      string `json:"app"`
	Name     string `json:"name"`
	Named    int    `json:"named"`
	Limit    int    `json:"limit"` // 0 for as many as there are
}

// Sales is the apps.sales query's result.
type Sales struct {
	Seller        string         `json:"seller"` // "" for nobody
	Problem       string         `json:"problem,omitempty"`
	Items         []SaleItem     `json:"items"`
	Subscriptions []Subscription `json:"subscriptions"`
	Discounts     []Discount     `json:"discounts"`
	Named         []NamedOf      `json:"named"`
	Currency      string         `json:"currency"`
	Manages       bool           `json:"manages"` // its Billing can change subscriptions and give discounts
}

func timeOf(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func idOf(tenant uint64) string {
	if tenant == 0 {
		return ""
	}
	return strconv.FormatUint(tenant, 10)
}

// SalesFrom is a Sales response's body.
func SalesFrom(r appcatalogservice.SalesResponse) Sales {
	out := Sales{Seller: idOf(r.Seller), Problem: r.Problem, Items: []SaleItem{}, Subscriptions: []Subscription{}, Discounts: []Discount{}, Named: []NamedOf{}, Currency: r.Currency, Manages: r.Manages}
	for _, it := range r.Items {
		out.Items = append(out.Items, SaleItem(it))
	}
	for _, x := range r.Subscriptions {
		out.Subscriptions = append(out.Subscriptions, Subscription{Subscription: x.Subscription, Customer: x.Customer, Item: x.Item, App: x.App, TenantID: idOf(x.TenantID), Status: x.Status, Paid: PaidFrom(x.Paid),
			ItemID: x.ItemID, CustomerID: x.CustomerID, Quantity: x.Quantity, Extra: x.Extra, People: x.People, Rate: x.Rate, Interval: x.Interval, Monthly: x.Monthly,
			Discount: x.Discount, DiscountName: x.DiscountName, DiscountOff: x.DiscountOff, DiscountUntil: timeOf(x.DiscountUntil), NextDiscount: x.NextDiscount, Next: x.Next})
	}
	for _, d := range r.Discounts {
		items := d.Items
		if items == nil {
			items = []string{}
		}
		out.Discounts = append(out.Discounts, Discount{ID: d.ID, Name: d.Name, Percent: d.Percent, Lasts: d.Lasts, Months: d.Months, Items: items, Offered: d.Offered, From: timeOf(d.From), Until: timeOf(d.Until), Active: d.Active})
	}
	for _, n := range r.Named {
		out.Named = append(out.Named, NamedOf{TenantID: idOf(n.TenantID), App: n.App, Name: n.Name, Named: n.Named, Limit: n.Limit})
	}
	return out
}

type SetSellerRequest struct {
	TenantID uint64 `json:"tenantId,string"` // 0 for nobody
}

type SetSaleRequest struct {
	Item  string `json:"item"`
	App   string `json:"app"` // "" for none
	Seats int    `json:"seats"`
	Extra bool   `json:"extra"`
	// Members is one whose people are the tenant's members (forge 79b-1)
	Members bool `json:"members"`
	// For the sign-up page (forge 88k-2)
	Plan   bool   `json:"plan"`
	SignUp bool   `json:"signUp"`
	Trial  bool   `json:"trial"`
	Preset string `json:"preset"`
}

type JoinSubscriptionRequest struct {
	Subscription string `json:"subscription"`
	TenantID     uint64 `json:"tenantId,string"` // 0 for none
}

// Stopped is a subscription of the tenant's that is not paid (forge 88j-3).
type Stopped struct {
	Subscription string   `json:"subscription"`
	Paid         Paid     `json:"paid"`
	Apps         []string `json:"apps"`
	Ended        bool     `json:"ended"` // subscribed to again rather than paid
}

// Standing is the apps.standing query's result.
type Standing struct {
	Stopped []Stopped `json:"stopped"`
	MayPay  bool      `json:"mayPay"`
	Trial   *Trial    `json:"trial,omitempty"`
	// Goes is the day the tenant is deleted, since its trial ended unpaid
	Goes *time.Time `json:"goes,omitempty"`
	// Left are the applications held since it changed to a bundle without
	// them, and Has what it subscribes to (forge 88k-4c)
	Left     []string     `json:"left"`
	Has      []Subscribed `json:"has"`
	Currency string       `json:"currency"`
}

// Subscribed is a subscription as its tenant reads it.
type Subscribed struct {
	Subscription string  `json:"subscription"`
	Name         string  `json:"name"`
	Item         string  `json:"item"`
	App          string  `json:"app"`
	Bundle       bool    `json:"bundle"`
	Amount       string  `json:"amount"`
	Interval     string  `json:"interval"`
	Quantity     int     `json:"quantity"`
	Until        string  `json:"until"` // RFC 3339, "" when not known
	Ends         bool    `json:"ends"`
	Trial        bool    `json:"trial"`
	Unpaid       bool    `json:"unpaid"`
	Next         *Charge `json:"next,omitempty"` // what it changes to then
	Change       bool    `json:"change"`         // it can be changed now
	End          bool    `json:"end"`            // it can be ended, or kept, by itself
}

// Trial is a tenant's free trial (forge 88k-5b).
type Trial struct {
	Subscription string    `json:"subscription"`
	Until        time.Time `json:"until"`
	Ends         bool      `json:"ends"`
	Stops        []string  `json:"stops"` // canceled by themselves
	Charges      []Charge  `json:"charges"`
	Total        string    `json:"total"`
	Currency     string    `json:"currency"`
	Limits       *Limits   `json:"limits,omitempty"`
}

type Charge struct {
	Name     string `json:"name"`
	Amount   string `json:"amount"`
	Interval string `json:"interval"`
}

// Limits are a trial's; 0 is none.
type Limits struct {
	Members     int `json:"members"`
	Guests      int `json:"guests"`
	Invites     int `json:"invites"`
	StorageMB   int `json:"storageMB"`
	Assignments int `json:"assignments"`
	Jobs        int `json:"jobs"`
}

func trialFrom(t *appcatalogservice.Trial) *Trial {
	if t == nil {
		return nil
	}
	out := &Trial{Subscription: t.Subscription, Until: t.Until, Ends: t.Ends, Stops: append([]string{}, t.Stops...), Charges: []Charge{}, Total: t.Total, Currency: t.Currency, Limits: (*Limits)(t.Limits)}
	for _, c := range t.Charges {
		out.Charges = append(out.Charges, Charge(c))
	}
	return out
}

type CancelTrialRequest struct {
	TenantID uint64 `json:"tenantId,string"`
	Keep     bool   `json:"keep"`
	Reason   string `json:"reason"`
	Text     string `json:"text"`
}

// ToArgs is the service's request.
func (r CancelTrialRequest) ToArgs(args features.ServiceArgs) appcatalogservice.CancelTrialArgs {
	return appcatalogservice.CancelTrialArgs{ServiceArgs: args, TenantID: r.TenantID, Keep: r.Keep, Reason: r.Reason, Text: r.Text}
}

type CancelTrialResponse struct {
	rest.Status
}

type StartNowRequest struct {
	TenantID uint64 `json:"tenantId,string"`
}

type StartNowResponse struct {
	rest.Status
}

// StandingFrom is a Standing response's body.
func StandingFrom(r appcatalogservice.StandingResponse) Standing {
	out := Standing{Stopped: []Stopped{}, MayPay: r.MayPay, Trial: trialFrom(r.Trial), Left: append([]string{}, r.Left...), Has: []Subscribed{}, Currency: r.Currency}
	for _, x := range r.Has {
		out.Has = append(out.Has, Subscribed{Subscription: x.Subscription, Name: x.Name, Item: x.Item, App: x.App, Bundle: x.Bundle, Amount: x.Amount, Interval: x.Interval, Quantity: x.Quantity,
			Until: timeOf(x.Until), Ends: x.Ends, Trial: x.Trial, Unpaid: x.Unpaid, Next: (*Charge)(x.Next), Change: x.Change, End: x.End})
	}
	for _, x := range r.Stopped {
		out.Stopped = append(out.Stopped, Stopped{Subscription: x.Subscription, Paid: PaidFrom(x.Paid), Apps: x.Apps, Ended: x.Ended})
	}
	if !r.Goes.IsZero() {
		out.Goes = &r.Goes
	}
	return out
}

type PayLinkRequest struct {
	TenantID     uint64 `json:"tenantId,string"`
	Subscription string `json:"subscription"`
	Card         bool   `json:"card"`
}

type AgainRequest struct {
	TenantID     uint64 `json:"tenantId,string"`
	Subscription string `json:"subscription"`
}

// Card is one as its owner knows it.
type Card struct {
	Brand string `json:"brand"`
	Last4 string `json:"last4"`
}

type AgainResponse struct {
	rest.Status
	Charges  []Charge `json:"charges"`
	Total    string   `json:"total"`
	Currency string   `json:"currency"`
	Card     *Card    `json:"card,omitempty"` // none to charge without it
}

// AgainFrom is an Again response's body.
func AgainFrom(r appcatalogservice.AgainResponse) AgainResponse {
	out := AgainResponse{Status: rest.StatusFrom(r.Common), Charges: []Charge{}, Total: r.Again.Total, Currency: r.Again.Currency, Card: (*Card)(r.Again.Card)}
	for _, c := range r.Again.Charges {
		out.Charges = append(out.Charges, Charge(c))
	}
	return out
}

type StartAgainRequest struct {
	TenantID     uint64 `json:"tenantId,string"`
	Subscription string `json:"subscription"`
	Total        string `json:"total"` // what the person saw
}

type StartAgainResponse struct {
	rest.Status
}

type PayLinkResponse struct {
	rest.Status
	URL string `json:"url"`
}

type SeatPriceRequest struct {
	TenantID uint64 `json:"tenantId,string"`
}

// SeatPriceResponse is what one more seat costs a tenant (forge 79b-1).
type SeatPriceResponse struct {
	rest.Status
	Limited       bool   `json:"limited"`
	Seats         int    `json:"seats"`
	Can           bool   `json:"can"`
	Why           string `json:"why,omitempty"`
	Unpaid        string `json:"unpaid,omitempty"` // the subscription to pay first
	Item          string `json:"item,omitempty"`
	Link          bool   `json:"link,omitempty"` // it is paid on a page of its own
	Rate          string `json:"rate,omitempty"`
	Interval      string `json:"interval,omitempty"`
	Currency      string `json:"currency,omitempty"`
	DiscountOff   int    `json:"discountOff,omitempty"`
	DiscountUntil string `json:"discountUntil,omitempty"`
	Trial         bool   `json:"trial,omitempty"`
}

func SeatPriceResponseFrom(r appcatalogservice.SeatPriceResponse) SeatPriceResponse {
	return SeatPriceResponse{Status: rest.StatusFrom(r.Common), Limited: r.Limited, Seats: r.Seats, Can: r.Can, Why: r.Why, Unpaid: r.Unpaid, Item: r.Item, Link: r.Link,
		Rate: r.Rate, Interval: r.Interval, Currency: r.Currency, DiscountOff: r.DiscountOff, DiscountUntil: timeOf(r.DiscountUntil), Trial: r.Trial}
}

type AddSeatRequest struct {
	TenantID uint64 `json:"tenantId,string"`
	Seats    int    `json:"seats"` // how many it had when the price was read
}

type AddSeatResponse struct {
	rest.Status
	Seats int    `json:"seats"`
	URL   string `json:"url,omitempty"`
}

// SubscribeLinkRequest asks for a link to subscribe to another item for a
// tenant (forge 88m-1).
type SubscribeLinkRequest struct {
	TenantID uint64 `json:"tenantId,string"`
	Item     string `json:"item"`
	Quantity int    `json:"quantity"`
}

type SubscribeLinkResponse struct {
	rest.Status
	URL      string `json:"url"`
	Discount string `json:"discount"`
}

// ChangeSubscriptionRequest: what is left out stays as it is.
type ChangeSubscriptionRequest struct {
	Subscription string `json:"subscription"`
	Quantity     int    `json:"quantity"`
	Ends         string `json:"ends"`     // yes or no
	Discount     string `json:"discount"` // a discount's id, or none
}

func (r ChangeSubscriptionRequest) ToArgs(args features.ServiceArgs) appcatalogservice.ChangeSubscriptionArgs {
	return appcatalogservice.ChangeSubscriptionArgs{ServiceArgs: args, Subscription: r.Subscription, Quantity: r.Quantity, Ends: r.Ends, Discount: r.Discount}
}

type ChangeSubscriptionResponse struct {
	rest.Status
	Changed bool `json:"changed"`
}

// SaveDiscountRequest makes a discount (forge 88m-2).
type SaveDiscountRequest struct {
	Name    string     `json:"name"`
	Percent int        `json:"percent"`
	Lasts   string     `json:"lasts"`
	Months  int        `json:"months"`
	Items   []string   `json:"items"`
	Offered bool       `json:"offered"`
	From    *time.Time `json:"from"`
	Until   *time.Time `json:"until"`
}

func (r SaveDiscountRequest) ToArgs(args features.ServiceArgs) appcatalogservice.SaveDiscountArgs {
	a := appcatalogservice.SaveDiscountArgs{ServiceArgs: args, Name: r.Name, Percent: r.Percent, Lasts: r.Lasts, Months: r.Months, Items: r.Items, Offered: r.Offered}
	if r.From != nil {
		a.From = *r.From
	}
	if r.Until != nil {
		a.Until = *r.Until
	}
	return a
}

type SaveDiscountResponse struct {
	rest.Status
	ID string `json:"id"`
}

type StopDiscountRequest struct {
	ID string `json:"id"`
}
