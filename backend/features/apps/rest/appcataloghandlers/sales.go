package appcataloghandlers

import (
	"github.com/SgtFlame/foundation/backend/features/apps/rest/appcatalogdto"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// SetSeller handles POST /api/v1/apps/catalog/set-seller.
func (h *AppCatalogHandler) SetSeller(c *gin.Context) {
	var req appcatalogdto.SetSellerRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.SetSeller(appcatalogservice.SetSellerArgs{ServiceArgs: args, TenantID: req.TenantID})
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// SetSale handles POST /api/v1/apps/catalog/set-sale.
func (h *AppCatalogHandler) SetSale(c *gin.Context) {
	var req appcatalogdto.SetSaleRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: args, Item: req.Item, App: req.App, Seats: req.Seats, Extra: req.Extra})
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// SetSeat handles POST /api/v1/apps/catalog/set-seat.
func (h *AppCatalogHandler) SetSeat(c *gin.Context) {
	var req appcatalogdto.SetSeatRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.SetSeat(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// JoinSubscription handles POST /api/v1/apps/catalog/join-subscription.
func (h *AppCatalogHandler) JoinSubscription(c *gin.Context) {
	var req appcatalogdto.JoinSubscriptionRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.JoinSubscription(appcatalogservice.JoinSubscriptionArgs{ServiceArgs: args, Subscription: req.Subscription, TenantID: req.TenantID})
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// PayLink handles POST /api/v1/apps/catalog/pay-link.
func (h *AppCatalogHandler) PayLink(c *gin.Context) {
	var req appcatalogdto.PayLinkRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.PayLink(appcatalogservice.PayLinkArgs{ServiceArgs: args, TenantID: req.TenantID, Subscription: req.Subscription})
	c.JSON(int(resp.Common.Code), appcatalogdto.PayLinkResponse{Status: rest.StatusFrom(resp.Common), URL: resp.URL})
}
