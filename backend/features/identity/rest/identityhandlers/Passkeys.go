package identityhandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// AskPasskey handles POST /api/v1/identity/passkeys/ask.
func (ih *IdentityHandler) AskPasskey(c *gin.Context) {
	if refusedOnGuestHost(c) {
		return
	}
	var req identitydto.AskPasskeyRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	in := req.ToArgs(args)
	in.Token, in.Origin = refreshToken(c), c.GetHeader("Origin")
	resp := ih.service.AskPasskey(in)
	c.JSON(int(resp.Common.Code), identitydto.AskPasskeyResponseFrom(resp))
}

// AddPasskey handles POST /api/v1/identity/passkeys/add.
func (ih *IdentityHandler) AddPasskey(c *gin.Context) {
	var req identitydto.AddPasskeyRequest
	if args, ok := rest.Bind(c, &req); ok {
		ih.factors(c, ih.service.AddPasskey(identityservice.AddPasskeyArgs{ServiceArgs: args, Token: refreshToken(c), Name: req.Name, Passkey: req.From(c.GetHeader("Origin"))}))
	}
}

// PasskeySignIn handles POST /api/v1/identity/passkeys/sign-in.
func (ih *IdentityHandler) PasskeySignIn(c *gin.Context) {
	if refusedOnGuestHost(c) {
		return
	}
	var req identitydto.PasskeySignInRequest
	if args, ok := rest.Bind(c, &req); ok {
		begun(c, ih.service.PasskeySignIn(identityservice.PasskeySignInArgs{ServiceArgs: args, TenantID: req.TenantID, Visitor: rest.Visitor(c), Browser: browser(c), Passkey: req.From(c.GetHeader("Origin"))}))
	}
}
