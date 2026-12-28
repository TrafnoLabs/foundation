package identitydto

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// PasskeyAnswer is what an authenticator said to a question (forge 88l-5).
type PasskeyAnswer struct {
	Asked  string          `json:"asked,omitempty"` // the question's id
	Answer json.RawMessage `json:"answer,omitempty"`
}

// From is the answer given on a page of origin.
func (a PasskeyAnswer) From(origin string) identityservice.PasskeyAnswer {
	return identityservice.PasskeyAnswer{ID: a.Asked, Answer: a.Answer, Origin: origin}
}

type AskPasskeyRequest struct {
	For    string `json:"for"`
	StepID string `json:"stepId,omitempty"`
}

func (r AskPasskeyRequest) ToArgs(args features.ServiceArgs) identityservice.AskPasskeyArgs {
	return identityservice.AskPasskeyArgs{ServiceArgs: args, For: r.For, StepID: r.StepID}
}

type AskPasskeyResponse struct {
	rest.Status
	Asked   string          `json:"asked,omitempty"`
	Options json.RawMessage `json:"options,omitempty"`
}

func AskPasskeyResponseFrom(resp identityservice.AskPasskeyResponse) AskPasskeyResponse {
	return AskPasskeyResponse{Status: rest.StatusFrom(resp.Common), Asked: resp.ID, Options: resp.Options}
}

type AddPasskeyRequest struct {
	Name string `json:"name,omitempty"`
	PasskeyAnswer
}

type PasskeySignInRequest struct {
	TenantID uint64 `json:"tenantId,string,omitempty"`
	PasskeyAnswer
}
