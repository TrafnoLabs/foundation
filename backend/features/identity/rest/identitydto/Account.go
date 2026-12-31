package identitydto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
)

// Account is the signed-in user, the active tenant and the tenants they may
// switch to.
type Account struct {
	User     User     `json:"user"`
	TenantID uint64   `json:"tenantId,string"`
	Tenants  []Tenant `json:"tenants"`
	// LostUntil: somebody gets in without the second step then (88l-6).
	LostUntil *time.Time `json:"lostUntil,omitempty"`
	// Asks is how many questions wait in Account › Tenants (forge 79a-1).
	Asks int `json:"asks,omitempty"`
	// Agreement is what they must accept before they go on (forge 88n).
	Agreement *Agreement `json:"agreement,omitempty"`
}

// User is a user as their own account and the User editor show them; it
// never carries the password hash.
type User struct {
	ID          uint64 `json:"id,string"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email,omitempty"`
	SuperAdmin  bool   `json:"superAdmin"` // holds Super Administrator on the application
	Disabled    bool   `json:"disabled,omitempty"`
}

type Tenant struct {
	ID   uint64 `json:"id,string"`
	Name string `json:"name"`
	// Personal tells that it is a person's own rather than a business's
	// (forge 79a-1).
	Personal bool `json:"personal,omitempty"`
}

// UserFrom converts a user, leaving out the password hash.
func UserFrom(u identity.User) User {
	return User{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, Email: u.Email, SuperAdmin: u.SuperAdmin, Disabled: u.Disabled}
}

func TenantFrom(t identity.Tenant) Tenant {
	return Tenant{ID: t.ID, Name: t.Name, Personal: t.Personal()}
}

func AccountFrom(a identityservice.Account) Account {
	out := Account{User: UserFrom(a.User), TenantID: a.TenantID, LostUntil: a.LostUntil, Asks: a.Asks, Tenants: make([]Tenant, len(a.Tenants))}
	if a.Agreement != nil {
		due := AgreementFrom(*a.Agreement)
		out.Agreement = &due
	}
	for i, t := range a.Tenants {
		out.Tenants[i] = TenantFrom(t)
	}
	return out
}
