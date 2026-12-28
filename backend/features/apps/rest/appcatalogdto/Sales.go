package appcatalogdto

import (
	"strconv"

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
}

// Sales is the apps.sales query's result.
type Sales struct {
	Seller        string         `json:"seller"` // "" for nobody
	Problem       string         `json:"problem,omitempty"`
	Items         []SaleItem     `json:"items"`
	Subscriptions []Subscription `json:"subscriptions"`
}

func idOf(tenant uint64) string {
	if tenant == 0 {
		return ""
	}
	return strconv.FormatUint(tenant, 10)
}

// SalesFrom is a Sales response's body.
func SalesFrom(r appcatalogservice.SalesResponse) Sales {
	out := Sales{Seller: idOf(r.Seller), Problem: r.Problem, Items: []SaleItem{}, Subscriptions: []Subscription{}}
	for _, it := range r.Items {
		out.Items = append(out.Items, SaleItem(it))
	}
	for _, x := range r.Subscriptions {
		out.Subscriptions = append(out.Subscriptions, Subscription{Subscription: x.Subscription, Customer: x.Customer, Item: x.Item, App: x.App, TenantID: idOf(x.TenantID), Status: x.Status, Paid: PaidFrom(x.Paid)})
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
}

// Standing is the apps.standing query's result.
type Standing struct {
	Stopped []Stopped `json:"stopped"`
	MayPay  bool      `json:"mayPay"`
}

// StandingFrom is a Standing response's body.
func StandingFrom(r appcatalogservice.StandingResponse) Standing {
	out := Standing{Stopped: []Stopped{}, MayPay: r.MayPay}
	for _, x := range r.Stopped {
		out.Stopped = append(out.Stopped, Stopped{Subscription: x.Subscription, Paid: PaidFrom(x.Paid), Apps: x.Apps})
	}
	return out
}

type PayLinkRequest struct {
	TenantID     uint64 `json:"tenantId,string"`
	Subscription string `json:"subscription"`
}

type PayLinkResponse struct {
	rest.Status
	URL string `json:"url"`
}
