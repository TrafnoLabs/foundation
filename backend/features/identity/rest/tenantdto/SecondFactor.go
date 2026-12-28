package tenantdto

import (
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// SecondFactorRequest reads whom a tenant asks for two-factor sign-in, and
// sets it when For is there: "" (nobody), "administrators" or "members"
// (forge 88l-6).
type SecondFactorRequest struct {
	TenantID uint64  `json:"tenantId,string"`
	For      *string `json:"for,omitempty"`
}

func (r SecondFactorRequest) ToArgs(args features.ServiceArgs) tenantservice.SecondFactorArgs {
	return tenantservice.SecondFactorArgs{ServiceArgs: args, TenantID: r.TenantID, For: r.For}
}

type SecondFactorResponse struct {
	rest.Status
	For  string     `json:"for"`
	From *time.Time `json:"from,omitempty"`
	// Owner: the caller may change it, and Without is who has no second step.
	Owner   bool     `json:"owner,omitempty"`
	Without []string `json:"without,omitempty"`
}

func SecondFactorResponseFrom(resp tenantservice.SecondFactorResponse) SecondFactorResponse {
	out := SecondFactorResponse{Status: rest.StatusFrom(resp.Common), For: resp.For, From: resp.From, Owner: resp.Owner}
	for _, id := range resp.Without {
		out.Without = append(out.Without, strconv.FormatUint(id, 10))
	}
	return out
}
