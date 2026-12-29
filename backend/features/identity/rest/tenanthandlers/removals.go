package tenanthandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/tenantdto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// Removals handles POST /api/v1/identity/removals/list.
func (th *TenantHandler) Removals(c *gin.Context) {
	resp := th.service.Removals(tenantservice.RemovalsArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), tenantdto.RemovalsResponseFrom(resp))
}

// Restore handles POST /api/v1/identity/removals/restore.
func (th *TenantHandler) Restore(c *gin.Context) {
	var req tenantdto.TenantID
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := th.service.Restore(req.ToRestoreArgs(args))
	out := tenantdto.TenantResponse{Status: rest.StatusFrom(resp.Common)}
	if resp.Common.Code < 300 {
		t := identitydto.TenantFrom(resp.Tenant)
		out.Tenant = &t
	}
	c.JSON(int(resp.Common.Code), out)
}

// RemoveNow handles POST /api/v1/identity/removals/now. It is under
// /identity, where the browser sends the refresh cookie.
func (th *TenantHandler) RemoveNow(c *gin.Context) {
	var req tenantdto.TenantID
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	session, _ := c.Cookie(identity.RefreshCookie)
	resp := th.service.RemoveNow(req.ToRemoveNowArgs(args, session))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}
