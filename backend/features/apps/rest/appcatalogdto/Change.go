package appcatalogdto

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Changing what a tenant subscribes to (forge 88k-4c).

type ChangesRequest struct {
	TenantID     uint64 `json:"tenantId,string"`
	Subscription string `json:"subscription"`
}

// Bundle is something a subscription can change to.
type Bundle struct {
	Item        string   `json:"item"`
	App         string   `json:"app"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Holds       []string `json:"holds"` // the names of the applications in it
	Amount      string   `json:"amount"`
	Interval    string   `json:"interval"`
	Now         bool     `json:"now"` // it begins at once
}

type ChangesResponse struct {
	rest.Status
	Currency string   `json:"currency"`
	Bundles  []Bundle `json:"bundles"`
}

// ChangesFrom is a Changes response's body.
func ChangesFrom(r appcatalogservice.ChangesResponse) ChangesResponse {
	out := ChangesResponse{Status: rest.StatusFrom(r.Common), Currency: r.Currency, Bundles: []Bundle{}}
	for _, b := range r.Bundles {
		b.Holds = append([]string{}, b.Holds...)
		out.Bundles = append(out.Bundles, Bundle(b))
	}
	return out
}

type PreviewChangeRequest struct {
	TenantID     uint64 `json:"tenantId,string"`
	Subscription string `json:"subscription"`
	Item         string `json:"item"`
}

// PreviewChangeResponse is what changing a subscription does.
type PreviewChangeResponse struct {
	rest.Status
	Name     string   `json:"name"`
	Now      bool     `json:"now"`
	Trial    bool     `json:"trial"`
	Today    string   `json:"today"` // what is charged now
	Currency string   `json:"currency"`
	Then     Charge   `json:"then"` // billed each time from at on
	At       string   `json:"at"`
	Loses    []string `json:"loses"` // the names of applications only read and exported then
	Gains    []string `json:"gains"`
	Discount string   `json:"discount"` // the discount that goes with it, by name
	Card     *Card    `json:"card,omitempty"`
	Prorate  string   `json:"prorate"` // given back with ChangeBundle
}

// PreviewChangeFrom is a PreviewChange response's body.
func PreviewChangeFrom(r appcatalogservice.PreviewChangeResponse) PreviewChangeResponse {
	c := r.Change
	return PreviewChangeResponse{Status: rest.StatusFrom(r.Common), Name: c.Name, Now: c.Now, Trial: c.Trial, Today: c.Today, Currency: c.Currency, Then: Charge(c.Then), At: timeOf(c.At),
		Loses: append([]string{}, c.Loses...), Gains: append([]string{}, c.Gains...), Discount: c.Discount, Card: (*Card)(c.Card), Prorate: c.Prorate}
}

type ChangeBundleRequest struct {
	TenantID     uint64 `json:"tenantId,string"`
	Subscription string `json:"subscription"`
	Item         string `json:"item"`
	Today        string `json:"today"` // as previewed, and so is prorate
	Prorate      string `json:"prorate"`
}

// ToArgs is the service's request.
func (r ChangeBundleRequest) ToArgs(args features.ServiceArgs) appcatalogservice.ChangeBundleArgs {
	return appcatalogservice.ChangeBundleArgs{ServiceArgs: args, TenantID: r.TenantID, Subscription: r.Subscription, Item: r.Item, Today: r.Today, Prorate: r.Prorate}
}

type ChangeBundleResponse struct {
	rest.Status
}

type EndSubscriptionRequest struct {
	TenantID     uint64 `json:"tenantId,string"`
	Subscription string `json:"subscription"`
	Keep         bool   `json:"keep"`
	Reason       string `json:"reason"`
	Text         string `json:"text"`
}

// ToArgs is the service's request.
func (r EndSubscriptionRequest) ToArgs(args features.ServiceArgs) appcatalogservice.EndSubscriptionArgs {
	return appcatalogservice.EndSubscriptionArgs{ServiceArgs: args, TenantID: r.TenantID, Subscription: r.Subscription, Keep: r.Keep, Reason: r.Reason, Text: r.Text}
}

type EndSubscriptionResponse struct {
	rest.Status
}
