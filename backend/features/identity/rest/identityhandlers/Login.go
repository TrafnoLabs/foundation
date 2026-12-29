package identityhandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// Login handles POST /api/v1/identity/login; on a guest host it answers
// 403 wrong_host (forge 68b-1).
func (ih *IdentityHandler) Login(c *gin.Context) {
	if refusedOnGuestHost(c) {
		return
	}
	var req identitydto.LoginRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}

	in := req.ToArgs(args)
	in.Visitor, in.Browser = rest.Visitor(c), browser(c)
	resp := ih.service.Login(in)
	if resp.Common.Code >= 300 {
		RetryAfter(c, resp.RetryAfter)
		c.JSON(int(resp.Common.Code), identitydto.SessionResponseFrom(resp.Common, resp.Session, nil))
		return
	}
	if resp.Step != nil { // no cookie before the second step
		c.JSON(int(resp.Common.Code), identitydto.StepResponse(resp.Common, *resp.Step, resp.Elsewhere...))
		return
	}
	setSession(c, resp.Session)
	keepDevice(c, resp.Device)
	account := identitydto.AccountFrom(resp.Account)
	c.JSON(int(resp.Common.Code), identitydto.SessionResponseFrom(resp.Common, resp.Session, &account))
}
