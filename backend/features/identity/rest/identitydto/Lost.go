package identitydto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// LoseStepRequest names the sign-in whose second step was lost (forge
// 88l-6).
type LoseStepRequest struct {
	ID string `json:"id"`
}

// LostRequest looks at, starts or stops getting back in.
type LostRequest struct {
	Token string `json:"token,omitempty"`
	Do    string `json:"do"`
}

func (r LostRequest) ToArgs(args features.ServiceArgs) identityservice.LostArgs {
	return identityservice.LostArgs{ServiceArgs: args, Token: r.Token, Do: r.Do}
}

type LostResponse struct {
	rest.Status
	Does  string     `json:"does,omitempty"`
	Until *time.Time `json:"until,omitempty"`
	// Username is whose password the link changes.
	Username string `json:"username,omitempty"`
}

func LostResponseFrom(resp identityservice.LostResponse) LostResponse {
	return LostResponse{Status: rest.StatusFrom(resp.Common), Does: resp.Does, Until: resp.Until, Username: resp.Username}
}

type ReturnLostRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}
