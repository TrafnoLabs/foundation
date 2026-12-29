package identitydto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// SessionResponse is the response of every operation that starts or
// renews a session: the tokens travel as cookies, so the body has only the
// access token's expiry and, when it changed, the account.
type SessionResponse struct {
	rest.Status
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
	Account   *Account  `json:"account,omitempty"`
	// LostUntil is as in Account, in the response of a refresh.
	LostUntil *time.Time `json:"lostUntil,omitempty"`
	// Step is set in place of the rest when a second step is left.
	Step *Step `json:"step,omitempty"`
	// Codes are the recovery codes, once, after a step that set one up.
	Codes []string `json:"codes,omitempty"`
	// Joined is the tenant somebody signed in joined with a link, in the
	// session they have (forge 79a-3).
	Joined uint64 `json:"joined,string,omitempty"`
}

// Step is a sign-in's second step (forge 88l-2).
type Step struct {
	ID        string    `json:"id"`
	Methods   []string  `json:"methods"`
	SetUp     bool      `json:"setUp,omitempty"`
	ExpiresAt time.Time `json:"expiresAt"`
	// ForTenant is the tenant that asks to set one up, when it is the only
	// reason, and Elsewhere those the person may enter as they are.
	ForTenant uint64   `json:"forTenant,string,omitempty"`
	Elsewhere []Tenant `json:"elsewhere,omitempty"`
}

// StepResponse is a right password's response when a second step is left.
func StepResponse(common features.ServiceResponse, s identity.Step, elsewhere ...identity.Tenant) SessionResponse {
	methods := s.Methods
	if methods == nil {
		methods = []string{}
	}
	out := &Step{ID: s.ID, Methods: methods, SetUp: s.SetUp, ExpiresAt: s.ExpiresAt, ForTenant: s.ForTenant}
	for _, t := range elsewhere {
		out.Elsewhere = append(out.Elsewhere, TenantFrom(t))
	}
	return SessionResponse{Status: rest.StatusFrom(common), Step: out}
}

// SessionResponseFrom converts what a session operation returned; account
// is nil when it did not change.
func SessionResponseFrom(common features.ServiceResponse, session identity.Session, account *Account) SessionResponse {
	return SessionResponse{Status: rest.StatusFrom(common), ExpiresAt: session.AccessExpires, Account: account}
}
