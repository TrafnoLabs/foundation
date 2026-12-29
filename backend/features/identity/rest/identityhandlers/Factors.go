package identityhandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// GiveStep handles POST /api/v1/identity/step: a sign-in's second step.
func (ih *IdentityHandler) GiveStep(c *gin.Context) {
	if refusedOnGuestHost(c) {
		return
	}
	var req identitydto.GiveStepRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	in := req.ToArgs(args)
	in.Visitor, in.Passkey.Origin, in.Browser = rest.Visitor(c), c.GetHeader("Origin"), browser(c)
	begun(c, ih.service.GiveStep(in))
}

// begun answers with a session that began, or why it did not.
func begun(c *gin.Context, resp identityservice.LoginResponse) {
	if resp.Common.Code >= 300 {
		c.JSON(int(resp.Common.Code), identitydto.SessionResponseFrom(resp.Common, resp.Session, nil))
		return
	}
	if resp.Step != nil { // another one is left
		c.JSON(int(resp.Common.Code), identitydto.StepResponse(resp.Common, *resp.Step, resp.Elsewhere...))
		return
	}
	setSession(c, resp.Session)
	keepDevice(c, resp.Device)
	account := identitydto.AccountFrom(resp.Account)
	out := identitydto.SessionResponseFrom(resp.Common, resp.Session, &account)
	out.Codes = resp.Codes
	c.JSON(int(resp.Common.Code), out)
}

// SetUpStep handles POST /api/v1/identity/step/set-up.
func (ih *IdentityHandler) SetUpStep(c *gin.Context) {
	if refusedOnGuestHost(c) {
		return
	}
	var req identitydto.SetUpStepRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := ih.service.SetUpStep(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), identitydto.BeginFactorResponseFrom(resp))
}

// Confirm handles POST /api/v1/identity/confirm.
func (ih *IdentityHandler) Confirm(c *gin.Context) {
	var req identitydto.ConfirmRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	in := req.ToArgs(args)
	in.Token, in.Visitor, in.Passkey.Origin = refreshToken(c), rest.Visitor(c), c.GetHeader("Origin")
	resp := ih.service.Confirm(in)
	RetryAfter(c, resp.RetryAfter)
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// Factors handles POST /api/v1/identity/factors/list.
func (ih *IdentityHandler) Factors(c *gin.Context) {
	ih.factors(c, ih.service.Factors(identityservice.FactorsArgs{ServiceArgs: rest.Args(c), Token: refreshToken(c)}))
}

// BeginFactor handles POST /api/v1/identity/factors/begin.
func (ih *IdentityHandler) BeginFactor(c *gin.Context) {
	resp := ih.service.BeginFactor(identityservice.BeginFactorArgs{ServiceArgs: rest.Args(c), Token: refreshToken(c)})
	c.JSON(int(resp.Common.Code), identitydto.BeginFactorResponseFrom(resp))
}

// ConfirmFactor handles POST /api/v1/identity/factors/confirm. The first
// method comes with a new session, since it ends the others.
func (ih *IdentityHandler) ConfirmFactor(c *gin.Context) {
	var req identitydto.FactorRequest
	if args, ok := rest.Bind(c, &req); ok {
		ih.factors(c, ih.service.ConfirmFactor(identityservice.ConfirmFactorArgs{ServiceArgs: args, Token: refreshToken(c), FactorID: req.FactorID, Name: req.Name, Code: req.Code}))
	}
}

// RenameFactor handles POST /api/v1/identity/factors/rename.
func (ih *IdentityHandler) RenameFactor(c *gin.Context) {
	var req identitydto.FactorRequest
	if args, ok := rest.Bind(c, &req); ok {
		ih.factors(c, ih.service.RenameFactor(identityservice.RenameFactorArgs{ServiceArgs: args, Token: refreshToken(c), FactorID: req.FactorID, Name: req.Name}))
	}
}

// RemoveFactor handles POST /api/v1/identity/factors/remove.
func (ih *IdentityHandler) RemoveFactor(c *gin.Context) {
	var req identitydto.FactorRequest
	if args, ok := rest.Bind(c, &req); ok {
		ih.factors(c, ih.service.RemoveFactor(identityservice.RemoveFactorArgs{ServiceArgs: args, Token: refreshToken(c), FactorID: req.FactorID}))
	}
}

// RecoveryCodes handles POST /api/v1/identity/factors/recovery-codes.
func (ih *IdentityHandler) RecoveryCodes(c *gin.Context) {
	ih.factors(c, ih.service.RecoveryCodes(identityservice.RecoveryCodesArgs{ServiceArgs: rest.Args(c), Token: refreshToken(c)}))
}

func (ih *IdentityHandler) factors(c *gin.Context, resp identityservice.FactorsResponse) {
	if resp.Common.Code < 300 && resp.Session != nil {
		setSession(c, *resp.Session)
	}
	c.JSON(int(resp.Common.Code), identitydto.FactorsResponseFrom(resp))
}
