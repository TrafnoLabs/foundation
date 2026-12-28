package identityhandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// LoseStep handles POST /api/v1/identity/step/lost.
func (ih *IdentityHandler) LoseStep(c *gin.Context) {
	if refusedOnGuestHost(c) {
		return
	}
	var req identitydto.LoseStepRequest
	if args, ok := rest.Bind(c, &req); ok {
		resp := ih.service.LoseStep(identityservice.LoseStepArgs{ServiceArgs: args, StepID: req.ID})
		c.JSON(int(resp.Common.Code), identitydto.LostResponseFrom(resp))
	}
}

// Lost handles POST /api/v1/identity/lost.
func (ih *IdentityHandler) Lost(c *gin.Context) {
	if refusedOnGuestHost(c) {
		return
	}
	var req identitydto.LostRequest
	if args, ok := rest.Bind(c, &req); ok {
		resp := ih.service.Lost(req.ToArgs(args))
		c.JSON(int(resp.Common.Code), identitydto.LostResponseFrom(resp))
	}
}

// ReturnLost handles POST /api/v1/identity/lost/return.
func (ih *IdentityHandler) ReturnLost(c *gin.Context) {
	if refusedOnGuestHost(c) {
		return
	}
	var req identitydto.ReturnLostRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := ih.service.ReturnLost(identityservice.ReturnLostArgs{ServiceArgs: args, Token: req.Token, Password: req.Password, Visitor: rest.Visitor(c)})
	if resp.Step == nil {
		RetryAfter(c, resp.RetryAfter)
		c.JSON(int(resp.Common.Code), identitydto.SessionResponseFrom(resp.Common, resp.Session, nil))
		return
	}
	c.JSON(int(resp.Common.Code), identitydto.StepResponse(resp.Common, *resp.Step))
}
