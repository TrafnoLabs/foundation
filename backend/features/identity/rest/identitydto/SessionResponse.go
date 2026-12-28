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
	// Step is set in place of the rest when a second step is left.
	Step *Step `json:"step,omitempty"`
	// Codes are the recovery codes, once, after a step that set one up.
	Codes []string `json:"codes,omitempty"`
}

// Step is a sign-in's second step (forge 88l-2).
type Step struct {
	ID        string    `json:"id"`
	Methods   []string  `json:"methods"`
	SetUp     bool      `json:"setUp,omitempty"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// StepResponse is a right password's response when a second step is left.
func StepResponse(common features.ServiceResponse, s identity.Step) SessionResponse {
	methods := s.Methods
	if methods == nil {
		methods = []string{}
	}
	return SessionResponse{Status: rest.StatusFrom(common), Step: &Step{ID: s.ID, Methods: methods, SetUp: s.SetUp, ExpiresAt: s.ExpiresAt}}
}

// SessionResponseFrom converts what a session operation returned; account
// is nil when it did not change.
func SessionResponseFrom(common features.ServiceResponse, session identity.Session, account *Account) SessionResponse {
	return SessionResponse{Status: rest.StatusFrom(common), ExpiresAt: session.AccessExpires, Account: account}
}
