package appcataloghandlers

import (
	"github.com/SgtFlame/foundation/backend/features/apps/rest/appcatalogdto"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// PersonalPlans handles GET /api/v1/apps/catalog/personal.
func (h *AppCatalogHandler) PersonalPlans(c *gin.Context) {
	resp := h.service.PersonalPlans(appcatalogservice.PersonalPlansArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), appcatalogdto.PersonalPlansResponseFrom(resp))
}

// PayPersonal handles POST /api/v1/apps/catalog/pay-personal.
func (h *AppCatalogHandler) PayPersonal(c *gin.Context) {
	var req appcatalogdto.PayPersonalRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.PayPersonal(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), appcatalogdto.PayPersonalResponse{Status: rest.StatusFrom(resp.Common), URL: resp.URL})
}

// SetPersonalBill handles POST /api/v1/apps/catalog/personal-bill.
func (h *AppCatalogHandler) SetPersonalBill(c *gin.Context) {
	var req appcatalogdto.SetPersonalBillRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.SetPersonalBill(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}
