package appcatalogdto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// PersonalPlansResponse is who pays for the Personal plan in the caller's
// personal tenants (forge 79b-3).
type PersonalPlansResponse struct {
	rest.Status
	Items     []PersonalItem `json:"items"`
	Currency  string         `json:"currency"`
	Tenants   []PersonalPlan `json:"tenants"`
	New       bool           `json:"new"`
	Finishing bool           `json:"finishing"`
}

type PersonalItem struct {
	Item     string `json:"item"`
	Rate     string `json:"rate"`
	Interval string `json:"interval"`
}

type PersonalPlan struct {
	TenantID     uint64                `json:"tenantId,string"`
	Covered      bool                  `json:"covered"`
	By           string                `json:"by"`
	Subscription *PersonalSubscription `json:"subscription,omitempty"`
	Offers       bool                  `json:"offers"`
	People       []PersonalOnBill      `json:"people"`
	Payer        *PersonalPayer        `json:"payer,omitempty"`
	Answer       string                `json:"answer"`
	Pays         int                   `json:"pays"`
	Finishing    bool                  `json:"finishing"`
	// FreeUntil, Held and Goes tell how it stands while nobody pays for the
	// caller (forge 79b-4).
	FreeUntil *time.Time `json:"freeUntil,omitempty"`
	Held      bool       `json:"held"`
	Goes      *time.Time `json:"goes,omitempty"`
}

type PersonalSubscription struct {
	Until    *time.Time `json:"until,omitempty"`
	Ends     bool       `json:"ends"`
	Unneeded bool       `json:"unneeded"`
	Unpaid   bool       `json:"unpaid"`
	People   int        `json:"people"`
	Rate     string     `json:"rate"`
	Interval string     `json:"interval"`
}

type PersonalPayer struct {
	UserID uint64     `json:"userId,string"`
	Name   string     `json:"name"`
	Pays   bool       `json:"pays"`
	Until  *time.Time `json:"until,omitempty"`
	Ends   bool       `json:"ends"`
}

type PersonalOnBill struct {
	UserID uint64 `json:"userId,string"`
	Name   string `json:"name"`
	Answer string `json:"answer"`
	Billed bool   `json:"billed"`
}

func some(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func PersonalPlansResponseFrom(r appcatalogservice.PersonalPlansResponse) PersonalPlansResponse {
	out := PersonalPlansResponse{Status: rest.StatusFrom(r.Common), Items: []PersonalItem{}, Currency: r.Currency, Tenants: []PersonalPlan{}, New: r.New, Finishing: r.Finishing}
	for _, it := range r.Items {
		out.Items = append(out.Items, PersonalItem{Item: it.Item, Rate: it.Rate, Interval: it.Interval})
	}
	for _, t := range r.Tenants {
		x := PersonalPlan{TenantID: t.TenantID, Covered: t.Covered, By: t.By, Offers: t.Offers, People: []PersonalOnBill{}, Answer: t.Answer, Pays: t.Pays, Finishing: t.Finishing, FreeUntil: t.FreeUntil, Held: t.Held, Goes: t.Goes}
		if s := t.Subscription; s != nil {
			x.Subscription = &PersonalSubscription{Until: some(s.Until), Ends: s.Ends, Unneeded: s.Unneeded, Unpaid: s.Unpaid, People: s.People, Rate: s.Rate, Interval: s.Interval}
		}
		if p := t.Payer; p != nil {
			x.Payer = &PersonalPayer{UserID: p.UserID, Name: p.Name, Pays: p.Pays, Until: some(p.Until), Ends: p.Ends}
		}
		for _, p := range t.People {
			x.People = append(x.People, PersonalOnBill(p))
		}
		out.Tenants = append(out.Tenants, x)
	}
	return out
}

// PayPersonalRequest: tenantId is "0" for a personal tenant still to be made.
type PayPersonalRequest struct {
	TenantID uint64 `json:"tenantId,string"`
	Item     string `json:"item"`
}

func (r PayPersonalRequest) ToArgs(args features.ServiceArgs) appcatalogservice.PayPersonalArgs {
	return appcatalogservice.PayPersonalArgs{ServiceArgs: args, TenantID: r.TenantID, Item: r.Item}
}

type PayPersonalResponse struct {
	rest.Status
	URL string `json:"url"`
}

// SetPersonalBillRequest: from is whose offer is answered, "0" else.
type SetPersonalBillRequest struct {
	TenantID uint64 `json:"tenantId,string"`
	Do       string `json:"do"`
	From     uint64 `json:"from,string"`
}

func (r SetPersonalBillRequest) ToArgs(args features.ServiceArgs) appcatalogservice.SetPersonalBillArgs {
	return appcatalogservice.SetPersonalBillArgs{ServiceArgs: args, TenantID: r.TenantID, Do: r.Do, From: r.From}
}
