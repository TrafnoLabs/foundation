package tenanthandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity/rest/tenantdto"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// Suspend handles POST /api/v1/identity/tenants/suspend.
func (th *TenantHandler) Suspend(c *gin.Context) {
	var req tenantdto.SuspendRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := th.service.Suspend(req.ToSuspendArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// Lift handles POST /api/v1/identity/tenants/lift.
func (th *TenantHandler) Lift(c *gin.Context) {
	var req tenantdto.SuspendRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := th.service.Lift(req.ToLiftArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}
