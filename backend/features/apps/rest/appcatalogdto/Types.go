// Package appcatalogdto is the application catalog's wire types (forge 88a).
package appcatalogdto

import (
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Item is an application as one tenant has it.
type Item struct {
	App         string   `json:"app"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Icon        string   `json:"icon,omitempty"`
	Kind        string   `json:"kind"`
	State       string   `json:"state"`
	Offered     bool     `json:"offered"`
	OfferedAll  bool     `json:"offeredAll"`
	OfferedWith string   `json:"offeredWith,omitempty"`
	Contains    []string `json:"contains"`
	Included    bool     `json:"included"`
	Installs    []string `json:"installs"`
	NeededBy    []string `json:"neededBy"`
	Update      bool     `json:"update"`
	Version     int      `json:"version"`
	Grants      int      `json:"grants"`
	ByHand      bool     `json:"byHand"`
	Personal    bool     `json:"personal,omitempty"` // the Personal plan has it, and is paid for here (forge 79b-2)
	Paid        *Paid    `json:"paid,omitempty"`
	Seats       *Seats   `json:"seats,omitempty"`
}

// Seats are the people named for an application that has named users
// (forge 88j-5).
type Seats struct {
	Limit int        `json:"limit"` // 0 is as many as there are
	Users []SeatUser `json:"users"`
}

// SeatUser is a person named, the first named first.
type SeatUser struct {
	UserID  uint64 `json:"userId,string"`
	Covered bool   `json:"covered"` // false for one more than the subscriptions include
}

type SetSeatRequest struct {
	App      string `json:"app"`
	TenantID uint64 `json:"tenantId,string"`
	UserID   uint64 `json:"userId,string"`
	Given    bool   `json:"given"`
}

// ToArgs is the service's request.
func (r SetSeatRequest) ToArgs(args features.ServiceArgs) appcatalogservice.SetSeatArgs {
	return appcatalogservice.SetSeatArgs{ServiceArgs: args, App: r.App, TenantID: r.TenantID, UserID: r.UserID, Given: r.Given}
}

// Paid is a subscription as it includes an application (forge 88j-2).
type Paid struct {
	With     string     `json:"with"`
	Standing string     `json:"standing,omitempty"` // paid, grace or stopped
	Until    *time.Time `json:"until,omitempty"`
	Ends     bool       `json:"ends"`
	Trial    bool       `json:"trial,omitempty"` // its free trial, or was canceled in it
}

// PaidFrom is a service's Paid.
func PaidFrom(p appcatalogservice.Paid) Paid {
	out := Paid{With: p.With, Standing: p.Standing, Ends: p.Ends, Trial: p.Trial}
	if !p.Until.IsZero() {
		out.Until = &p.Until
	}
	return out
}

// OfferItem is an application and who it is offered to.
type OfferItem struct {
	App         string   `json:"app"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Icon        string   `json:"icon,omitempty"`
	Kind        string   `json:"kind"`
	Audience    string   `json:"audience"`
	Tenants     []string `json:"tenants"`
	Paying      []string `json:"paying"` // the tenants that have it by a subscription
	Named       bool     `json:"named"`  // it, or an app it holds, is only for those a tenant names
}

// ItemsFrom are the items of a List.
func ItemsFrom(items []appcatalogservice.Item) []Item {
	out := make([]Item, len(items))
	for i, it := range items {
		out[i] = Item{App: it.App, Name: it.Name, Description: it.Description, Icon: it.Icon, Kind: it.Kind, State: it.State,
			Offered: it.Offered, OfferedAll: it.OfferedAll, OfferedWith: it.OfferedWith, Contains: it.Contains, Included: it.Included,
			Installs: it.Installs, NeededBy: it.NeededBy, Update: it.Update, Version: it.Version, Grants: it.Grants, ByHand: it.ByHand, Personal: it.Personal}
		if it.Paid != nil {
			paid := PaidFrom(*it.Paid)
			out[i].Paid = &paid
		}
		if it.Seats != nil {
			seats := Seats{Limit: it.Seats.Limit, Users: make([]SeatUser, len(it.Seats.Users))}
			for j, u := range it.Seats.Users {
				seats.Users[j] = SeatUser(u)
			}
			out[i].Seats = &seats
		}
	}
	return out
}

// OffersFrom are the items of an Offers.
func OffersFrom(items []appcatalogservice.OfferItem) []OfferItem {
	out := make([]OfferItem, len(items))
	for i, it := range items {
		out[i] = OfferItem{App: it.App, Name: it.Name, Description: it.Description, Icon: it.Icon, Kind: it.Kind, Audience: it.Audience, Tenants: ids(it.Tenants), Paying: ids(it.Paying), Named: it.Named}
	}
	return out
}

func ids(tenants []uint64) []string {
	out := make([]string, len(tenants))
	for i, t := range tenants {
		out[i] = strconv.FormatUint(t, 10)
	}
	return out
}

type ListRequest struct {
	TenantID uint64 `json:"tenantId,string"`
}

type ListResponse struct {
	rest.Status
	Apps []Item `json:"apps"`
}

type OffersResponse struct {
	rest.Status
	Apps []OfferItem `json:"apps"`
}

type SetOfferRequest struct {
	App      string   `json:"app"`
	Audience string   `json:"audience"`
	Tenants  []string `json:"tenants"`
}

// ToArgs fails on a tenant id that is no number.
func (r SetOfferRequest) ToArgs(args features.ServiceArgs) (appcatalogservice.SetOfferArgs, error) {
	out := appcatalogservice.SetOfferArgs{ServiceArgs: args, App: r.App, Audience: r.Audience}
	for _, t := range r.Tenants {
		id, err := strconv.ParseUint(t, 10, 64)
		if err != nil {
			return out, err
		}
		out.Tenants = append(out.Tenants, id)
	}
	return out, nil
}

type OfferTenantRequest struct {
	App      string `json:"app"`
	TenantID uint64 `json:"tenantId,string"`
	Offered  bool   `json:"offered"`
}

type InstallRequest struct {
	App      string `json:"app"`
	TenantID uint64 `json:"tenantId,string"`
	Update   bool   `json:"update"`
	Picks    []Pick `json:"picks,omitempty"`
	Reset    bool   `json:"reset,omitempty"`
}

type InstallResponse struct {
	rest.Status
	Installed []string `json:"installed"`
}

type UninstallRequest struct {
	App      string `json:"app"`
	TenantID uint64 `json:"tenantId,string"`
	WithApps bool   `json:"withApps"`
}

type UninstallResponse struct {
	rest.Status
	Uninstalled []string `json:"uninstalled"`
}
