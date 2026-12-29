package identityhandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// PrivateAddress handles POST /api/v1/identity/private-address.
func (ih *IdentityHandler) PrivateAddress(c *gin.Context) {
	resp := ih.service.PrivateAddress(identityservice.PrivateAddressArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), identitydto.PrivateAddressResponseFrom(resp))
}

// GiveAddress handles POST /api/v1/identity/private-address/give.
func (ih *IdentityHandler) GiveAddress(c *gin.Context) {
	var req identitydto.GiveAddressRequest
	if args, ok := rest.Bind(c, &req); ok {
		resp := ih.service.GiveAddress(identityservice.GiveAddressArgs{ServiceArgs: args, Address: req.Address, Mine: req.Mine, Token: refreshToken(c)})
		c.JSON(int(resp.Common.Code), identitydto.PrivateAddressResponseFrom(resp))
	}
}

// ConfirmAddress handles POST /api/v1/identity/private-address/confirm.
func (ih *IdentityHandler) ConfirmAddress(c *gin.Context) {
	var req identitydto.ConfirmAddressRequest
	if args, ok := rest.Bind(c, &req); ok {
		resp := ih.service.ConfirmAddress(identityservice.ConfirmAddressArgs{ServiceArgs: args, Code: req.Code})
		c.JSON(int(resp.Common.Code), identitydto.PrivateAddressResponseFrom(resp))
	}
}

// MailStep handles POST /api/v1/identity/step/mail.
func (ih *IdentityHandler) MailStep(c *gin.Context) {
	if refusedOnGuestHost(c) {
		return
	}
	var req identitydto.MailStepRequest
	if args, ok := rest.Bind(c, &req); ok {
		resp := ih.service.MailStep(identityservice.MailStepArgs{ServiceArgs: args, ID: req.ID})
		c.JSON(int(resp.Common.Code), identitydto.MailStepResponse{Status: rest.StatusFrom(resp.Common), Address: resp.Address})
	}
}

// ForgotPassword handles POST /api/v1/identity/password/forgot.
func (ih *IdentityHandler) ForgotPassword(c *gin.Context) {
	if refusedOnGuestHost(c) {
		return
	}
	var req identitydto.ForgotPasswordRequest
	if args, ok := rest.Bind(c, &req); ok {
		resp := ih.service.ForgotPassword(identityservice.ForgotPasswordArgs{ServiceArgs: args, Username: req.Username, Visitor: rest.Visitor(c)})
		RetryAfter(c, resp.RetryAfter)
		c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
	}
}

// NewPassword handles POST /api/v1/identity/password/new.
func (ih *IdentityHandler) NewPassword(c *gin.Context) {
	if refusedOnGuestHost(c) {
		return
	}
	var req identitydto.NewPasswordRequest
	if args, ok := rest.Bind(c, &req); ok {
		resp := ih.service.NewPassword(identityservice.NewPasswordArgs{ServiceArgs: args, Token: req.Token, Password: req.Password})
		c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
	}
}
