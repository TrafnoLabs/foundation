package identitydto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// The private address (forge 79a-3).

type GiveAddressRequest struct {
	Address string `json:"address"`
	Mine    bool   `json:"mine,omitempty"` // nobody else reads it, though it is the account's
}

type ConfirmAddressRequest struct {
	Code string `json:"code"`
}

type PrivateAddressResponse struct {
	rest.Status
	Address string     `json:"address,omitempty"`
	Since   *time.Time `json:"since,omitempty"`
	Pending string     `json:"pending,omitempty"` // waits for its code
}

func PrivateAddressResponseFrom(resp identityservice.PrivateAddressResponse) PrivateAddressResponse {
	return PrivateAddressResponse{Status: rest.StatusFrom(resp.Common), Address: resp.Address, Since: resp.Since, Pending: resp.Pending}
}

type MailStepRequest struct {
	ID string `json:"id"`
}

type MailStepResponse struct {
	rest.Status
	Address string `json:"address,omitempty"` // enough of it to know it by
}

type ForgotPasswordRequest struct {
	Username string `json:"username"`
}

type NewPasswordRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}
