package identitydto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Agreement is the license agreement (forge 88n). Text is Markdown.
type Agreement struct {
	Version int    `json:"version"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	Hash    string `json:"hash"`
}

func AgreementFrom(a identity.Agreement) Agreement {
	return Agreement{Version: a.Version, Title: a.Title, Text: a.Text, Hash: a.Hash()}
}

type AcceptAgreementRequest struct {
	Version int    `json:"version"`
	Hash    string `json:"hash"`
}

// AgreementResponse has no agreement while the server has none.
type AgreementResponse struct {
	rest.Status
	Agreement  *Agreement `json:"agreement,omitempty"`
	AcceptedAt *time.Time `json:"acceptedAt,omitempty"`
}

func AgreementResponseFrom(resp identityservice.AgreementResponse) AgreementResponse {
	out := AgreementResponse{Status: rest.StatusFrom(resp.Common), AcceptedAt: resp.AcceptedAt}
	if resp.Agreement.Version > 0 {
		a := AgreementFrom(resp.Agreement)
		out.Agreement = &a
	}
	return out
}
