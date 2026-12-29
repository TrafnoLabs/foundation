package identityhandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

func leavingAnswer(c *gin.Context, resp identityservice.LeavingResponse) {
	c.JSON(int(resp.Common.Code), identitydto.LeavingResponseFrom(resp))
}

// Leaving handles GET /api/v1/identity/leaving.
func (ih *IdentityHandler) Leaving(c *gin.Context) {
	leavingAnswer(c, ih.service.Leaving(identityservice.LeavingArgs{ServiceArgs: rest.Args(c)}))
}

// Leave handles POST /api/v1/identity/leave.
func (ih *IdentityHandler) Leave(c *gin.Context) {
	var req identitydto.LeaveRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := ih.service.Leave(identityservice.LeaveArgs{ServiceArgs: args, Session: refreshToken(c), With: identitydto.IDs(req.With)})
	if resp.Common.Code < 300 {
		clearSession(c)
	}
	leavingAnswer(c, resp)
}

// LeavingLink handles POST /api/v1/identity/leaving/link, on guest hosts too:
// a guest's letter may be opened anywhere, and it starts no session.
func (ih *IdentityHandler) LeavingLink(c *gin.Context) {
	var req identitydto.LeavingLinkRequest
	if args, ok := rest.Bind(c, &req); ok {
		leavingAnswer(c, ih.service.LeavingLink(req.ToArgs(args)))
	}
}

// ComeBack handles POST /api/v1/identity/come-back.
func (ih *IdentityHandler) ComeBack(c *gin.Context) {
	if refusedOnGuestHost(c) {
		return
	}
	var req identitydto.ComeBackRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := ih.service.ComeBack(identityservice.ComeBackArgs{ServiceArgs: args, Username: req.Username, Password: req.Password, Visitor: rest.Visitor(c)})
	RetryAfter(c, resp.RetryAfter)
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}
