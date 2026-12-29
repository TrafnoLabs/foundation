package appcataloghandlers

import (
	"github.com/SgtFlame/foundation/backend/features/apps/rest/appcatalogdto"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// Changes handles POST /api/v1/apps/catalog/changes.
func (h *AppCatalogHandler) Changes(c *gin.Context) {
	var req appcatalogdto.ChangesRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.Changes(appcatalogservice.ChangesArgs{ServiceArgs: args, TenantID: req.TenantID, Subscription: req.Subscription})
	c.JSON(int(resp.Common.Code), appcatalogdto.ChangesFrom(resp))
}

// PreviewChange handles POST /api/v1/apps/catalog/preview-change.
func (h *AppCatalogHandler) PreviewChange(c *gin.Context) {
	var req appcatalogdto.PreviewChangeRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.PreviewChange(appcatalogservice.PreviewChangeArgs{ServiceArgs: args, TenantID: req.TenantID, Subscription: req.Subscription, Item: req.Item})
	c.JSON(int(resp.Common.Code), appcatalogdto.PreviewChangeFrom(resp))
}

// ChangeBundle handles POST /api/v1/apps/catalog/change-bundle.
func (h *AppCatalogHandler) ChangeBundle(c *gin.Context) {
	var req appcatalogdto.ChangeBundleRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.ChangeBundle(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), appcatalogdto.ChangeBundleResponse{Status: rest.StatusFrom(resp.Common)})
}

// EndSubscription handles POST /api/v1/apps/catalog/end-subscription.
func (h *AppCatalogHandler) EndSubscription(c *gin.Context) {
	var req appcatalogdto.EndSubscriptionRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.EndSubscription(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), appcatalogdto.EndSubscriptionResponse{Status: rest.StatusFrom(resp.Common)})
}
