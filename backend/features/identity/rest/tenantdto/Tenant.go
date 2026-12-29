package tenantdto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Tenant is a tenant in the Tenant editor's list.
type Tenant struct {
	ID      uint64 `json:"id,string"`
	Name    string `json:"name"`
	Members int64  `json:"members"`
	// Personal tells that it is a person's own (forge 79a-1)
	Personal bool `json:"personal,omitempty"`
	// Suspensions, the last first, for whoever may suspend (forge 88k-5)
	Suspensions []Suspension `json:"suspensions,omitempty"`
	// Sponsors tells whoever may change it that the members have what a paid
	// seat includes without a subscription (forge 79b-2)
	Sponsors bool `json:"sponsors,omitempty"`
}

// TenantID names the tenant of an operation.
type TenantID struct {
	TenantID uint64 `json:"tenantId,string"`
}

// SponsorRequest gives a tenant's members what a paid seat includes, or stops it.
type SponsorRequest struct {
	TenantID uint64 `json:"tenantId,string"`
	On       bool   `json:"on"`
}

func (r SponsorRequest) ToArgs(args features.ServiceArgs) tenantservice.SponsorArgs {
	return tenantservice.SponsorArgs{ServiceArgs: args, TenantID: r.TenantID, On: r.On}
}

// Member names a tenant and a user.
type Member struct {
	TenantID uint64 `json:"tenantId,string"`
	UserID   uint64 `json:"userId,string"`
}

type ListResponse struct {
	rest.Status
	Tenants []Tenant `json:"tenants"`
}

func ListResponseFrom(resp tenantservice.ListResponse) ListResponse {
	out := ListResponse{Status: rest.StatusFrom(resp.Common), Tenants: make([]Tenant, len(resp.Tenants))}
	for i, t := range resp.Tenants {
		out.Tenants[i] = Tenant{ID: t.ID, Name: t.Name, Members: t.Members, Personal: t.Personal(), Suspensions: suspensionsFrom(t.Suspensions), Sponsors: t.Sponsors}
	}
	return out
}

// TenantResponse is the response of Create and Rename.
type TenantResponse struct {
	rest.Status
	Tenant *identitydto.Tenant `json:"tenant,omitempty"`
}

// MemberUser is a member with the roles they hold on the tenant.
type MemberUser struct {
	identitydto.User
	Roles []string `json:"roles"`
	// Guest tells that they are a guest of the tenant (forge 26j-4a).
	Guest bool `json:"guest,omitempty"`
	// HelpingUntil is set for an account that helps the tenant for a while
	// rather than being a member (forge 77b-4).
	HelpingUntil *time.Time `json:"helpingUntil,omitempty"`
	// Unseated is a member past the tenant's last seat, who stays (forge
	// 79b-1).
	Unseated bool `json:"unseated,omitempty"`
}

// Seats are what a tenant's subscriptions hold for its members.
type Seats struct {
	Total int `json:"total"`
	Taken int `json:"taken"`
	// Personal tells that each paid one includes a personal tenant (forge 79b-2)
	Personal bool `json:"personal,omitempty"`
}

type MembersResponse struct {
	rest.Status
	Users []MemberUser `json:"users"`
	Seats *Seats       `json:"seats,omitempty"` // none: as many as there are
}

func MembersResponseFrom(resp tenantservice.MembersResponse) MembersResponse {
	out := MembersResponse{Status: rest.StatusFrom(resp.Common), Users: make([]MemberUser, len(resp.Users))}
	if resp.Seats.Limited {
		out.Seats = &Seats{Total: resp.Seats.Total, Taken: resp.Taken, Personal: resp.Personal}
	}
	for i, u := range resp.Users {
		out.Users[i] = MemberUser{User: identitydto.UserFrom(u), Roles: resp.Roles[u.ID], Guest: resp.Guests[u.ID], Unseated: resp.Unseated[u.ID]}
		if until, ok := resp.Until[u.ID]; ok {
			out.Users[i].HelpingUntil = &until
		}
		if out.Users[i].Roles == nil {
			out.Users[i].Roles = []string{}
		}
	}
	return out
}

// AddGuestResponse names the guest's user (forge 26j-4a).
type AddGuestResponse struct {
	rest.Status
	UserID uint64 `json:"userId,string,omitempty"`
}

func AddGuestResponseFrom(resp tenantservice.AddGuestResponse) AddGuestResponse {
	return AddGuestResponse{Status: rest.StatusFrom(resp.Common), UserID: resp.UserID}
}
