package tenanthandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity/rest/tenantdto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// Personal sides (forge 79a-1): what a person decides for themselves in
// Account › Tenants.

// MySides handles GET /api/v1/identity/tenants/mine.
func (th *TenantHandler) MySides(c *gin.Context) {
	args := rest.Args(c)
	resp := th.service.MySides(tenantservice.MySidesArgs{ServiceArgs: args})
	c.JSON(int(resp.Common.Code), tenantdto.MySidesResponseFrom(resp, args.Principal.UserID))
}

// MakePersonal handles POST /api/v1/identity/tenants/make-personal.
func (th *TenantHandler) MakePersonal(c *gin.Context) {
	var req tenantdto.MakePersonalRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := th.service.MakePersonal(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), tenantdto.MakePersonalResponseFrom(resp))
}

// AskPersonal handles POST /api/v1/identity/tenants/ask.
func (th *TenantHandler) AskPersonal(c *gin.Context) {
	var req tenantdto.AskPersonalRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := th.service.AskPersonal(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// HandOver handles POST /api/v1/identity/tenants/hand-over.
func (th *TenantHandler) HandOver(c *gin.Context) {
	var req tenantdto.Member
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := th.service.HandOver(req.ToHandOverArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// AnswerPersonal handles POST /api/v1/identity/tenants/answer.
func (th *TenantHandler) AnswerPersonal(c *gin.Context) {
	var req tenantdto.QuestionRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := th.service.AnswerPersonal(req.ToAnswerArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// WithdrawPersonal handles POST /api/v1/identity/tenants/withdraw.
func (th *TenantHandler) WithdrawPersonal(c *gin.Context) {
	var req tenantdto.QuestionRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := th.service.WithdrawPersonal(req.ToWithdrawArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// Leave handles POST /api/v1/identity/tenants/leave.
func (th *TenantHandler) Leave(c *gin.Context) {
	var req tenantdto.TenantID
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := th.service.Leave(req.ToLeaveArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// ClosePersonal handles POST /api/v1/identity/tenants/close-personal (forge
// 79a-4).
func (th *TenantHandler) ClosePersonal(c *gin.Context) {
	var req tenantdto.TenantID
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := th.service.ClosePersonal(req.ToClosePersonalArgs(args))
	c.JSON(int(resp.Common.Code), tenantdto.ClosePersonalResponseFrom(resp))
}

// KeepPersonal handles POST /api/v1/identity/tenants/keep-personal.
func (th *TenantHandler) KeepPersonal(c *gin.Context) {
	var req tenantdto.TenantID
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := th.service.KeepPersonal(req.ToKeepPersonalArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// LaterPersonal handles POST /api/v1/identity/tenants/later-personal.
func (th *TenantHandler) LaterPersonal(c *gin.Context) {
	resp := th.service.LaterPersonal(tenantservice.LaterPersonalArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// Sponsor handles POST /api/v1/identity/tenants/sponsor.
func (th *TenantHandler) Sponsor(c *gin.Context) {
	var req tenantdto.SponsorRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := th.service.Sponsor(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}
