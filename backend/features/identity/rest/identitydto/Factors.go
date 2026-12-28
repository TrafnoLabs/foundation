package identitydto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/ui/qrcode"
)

// Factor is a method of the second step, without what it checks.
type Factor struct {
	ID         uint64     `json:"id,string"`
	Kind       string     `json:"kind"`
	Name       string     `json:"name"`
	AddedAt    *time.Time `json:"addedAt,omitempty"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	Synced     bool       `json:"synced,omitempty"`
}

func FactorFrom(f identity.Factor) Factor {
	return Factor{ID: f.ID, Kind: f.Kind, Name: f.Name, AddedAt: f.ConfirmedAt, LastUsedAt: f.LastUsedAt, Synced: f.Synced}
}

type FactorsResponse struct {
	rest.Status
	Factors   []Factor `json:"factors"`
	CodesLeft int      `json:"codesLeft"`
	Confirmed bool     `json:"confirmed"`
	// Codes are recovery codes just made, given this once.
	Codes []string `json:"codes,omitempty"`
	// ExpiresAt is the new session's access token's, when there is one.
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
	// Needed: they must have one before Axiom keeps a password or key.
	Needed    bool        `json:"needed,omitempty"`
	Kept      []string    `json:"kept,omitempty"`
	AskedFrom *time.Time  `json:"askedFrom,omitempty"`
	AskedBy   []TenantAsk `json:"askedBy,omitempty"`
}

// TenantAsk is a tenant that asks for two-factor sign-in from a day on.
type TenantAsk struct {
	Name string    `json:"name"`
	From time.Time `json:"from"`
}

func FactorsResponseFrom(resp identityservice.FactorsResponse) FactorsResponse {
	out := FactorsResponse{Status: rest.StatusFrom(resp.Common), Factors: make([]Factor, len(resp.Factors)),
		CodesLeft: resp.CodesLeft, Confirmed: resp.Confirmed, Codes: resp.Codes,
		Needed: resp.Needed, Kept: resp.Kept, AskedFrom: resp.AskedFrom}
	for i, f := range resp.Factors {
		out.Factors[i] = FactorFrom(f)
	}
	for _, a := range resp.AskedBy {
		out.AskedBy = append(out.AskedBy, TenantAsk(a))
	}
	if resp.Session != nil {
		out.ExpiresAt = resp.Session.AccessExpires
	}
	return out
}

// BeginFactorResponse is an authenticator app's key, given this once.
type BeginFactorResponse struct {
	rest.Status
	FactorID uint64 `json:"factorId,string,omitempty"`
	Key      string `json:"key,omitempty"`
	URI      string `json:"uri,omitempty"`
	// Picture is the URI as a QR code to scan, an SVG data URL.
	Picture string `json:"picture,omitempty"`
}

func BeginFactorResponseFrom(resp identityservice.BeginFactorResponse) BeginFactorResponse {
	out := BeginFactorResponse{Status: rest.StatusFrom(resp.Common), FactorID: resp.FactorID, Key: resp.Key, URI: resp.URI}
	if resp.URI != "" {
		if svg, _, err := qrcode.SVG(resp.URI, "M"); err == nil { // the key is there as text without it
			out.Picture = qrcode.DataURL(svg)
		}
	}
	return out
}

type GiveStepRequest struct {
	ID       string `json:"id"`
	Method   string `json:"method"`
	Code     string `json:"code"`
	FactorID uint64 `json:"factorId,string,omitempty"`
	Name     string `json:"name,omitempty"`
	PasskeyAnswer
}

func (r GiveStepRequest) ToArgs(args features.ServiceArgs) identityservice.GiveStepArgs {
	return identityservice.GiveStepArgs{ServiceArgs: args, ID: r.ID, Method: r.Method, Code: r.Code, FactorID: r.FactorID, Name: r.Name, Passkey: r.PasskeyAnswer.From("")}
}

type SetUpStepRequest struct {
	ID string `json:"id"`
}

func (r SetUpStepRequest) ToArgs(args features.ServiceArgs) identityservice.SetUpStepArgs {
	return identityservice.SetUpStepArgs{ServiceArgs: args, ID: r.ID}
}

type ConfirmRequest struct {
	Password string `json:"password,omitempty"`
	Method   string `json:"method,omitempty"`
	Code     string `json:"code,omitempty"`
	PasskeyAnswer
}

func (r ConfirmRequest) ToArgs(args features.ServiceArgs) identityservice.ConfirmArgs {
	return identityservice.ConfirmArgs{ServiceArgs: args, Password: r.Password, Method: r.Method, Code: r.Code, Passkey: r.PasskeyAnswer.From("")}
}

// FactorRequest names a method, and what to do it with.
type FactorRequest struct {
	FactorID uint64 `json:"factorId,string"`
	Name     string `json:"name,omitempty"`
	Code     string `json:"code,omitempty"`
}
