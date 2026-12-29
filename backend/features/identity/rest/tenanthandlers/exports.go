package tenanthandlers

import (
	"mime"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/tenantdto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// Export handles POST /api/v1/identity/exports/ask. It is under /identity,
// where the browser sends the refresh cookie.
func (th *TenantHandler) Export(c *gin.Context) {
	var req tenantdto.ExportRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	session, _ := c.Cookie(identity.RefreshCookie)
	resp := th.service.Export(req.ToArgs(args, session))
	c.JSON(int(resp.Common.Code), tenantdto.ExportResponseFrom(resp))
}

// Exports handles GET /api/v1/identity/exports.
func (th *TenantHandler) Exports(c *gin.Context) {
	resp := th.service.Exports(tenantservice.ExportsArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), tenantdto.ExportsResponseFrom(resp))
}

// OpenExport handles GET /api/v1/identity/exports/:id/file.
func (th *TenantHandler) OpenExport(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64) // 0 is nobody's
	resp := th.service.OpenExport(tenantservice.OpenExportArgs{ServiceArgs: rest.Args(c), ID: id})
	if resp.Common.Code != 200 {
		c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
		return
	}
	defer resp.Content.Close()
	c.DataFromReader(200, resp.Size, "application/zip", resp.Content, map[string]string{
		"Content-Disposition":    mime.FormatMediaType("attachment", map[string]string{"filename": resp.Name}),
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
	})
}
