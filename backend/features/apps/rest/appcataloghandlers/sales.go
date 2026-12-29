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
	resp := h.service.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: args, Item: req.Item, App: req.App, Seats: req.Seats, Extra: req.Extra, Members: req.Members,
		Plan: req.Plan, SignUp: req.SignUp, Trial: req.Trial, Preset: req.Preset})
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

// SeatPrice handles POST /api/v1/apps/catalog/seat-price.
func (h *AppCatalogHandler) SeatPrice(c *gin.Context) {
	var req appcatalogdto.SeatPriceRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.SeatPrice(appcatalogservice.SeatPriceArgs{ServiceArgs: args, TenantID: req.TenantID})
	c.JSON(int(resp.Common.Code), appcatalogdto.SeatPriceResponseFrom(resp))
}

// AddSeat handles POST /api/v1/apps/catalog/add-seat.
func (h *AppCatalogHandler) AddSeat(c *gin.Context) {
	var req appcatalogdto.AddSeatRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.AddSeat(appcatalogservice.AddSeatArgs{ServiceArgs: args, TenantID: req.TenantID, Seats: req.Seats})
	c.JSON(int(resp.Common.Code), appcatalogdto.AddSeatResponse{Status: rest.StatusFrom(resp.Common), Seats: resp.Seats, URL: resp.URL})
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
	resp := h.service.PayLink(appcatalogservice.PayLinkArgs{ServiceArgs: args, TenantID: req.TenantID, Subscription: req.Subscription, Card: req.Card})
	c.JSON(int(resp.Common.Code), appcatalogdto.PayLinkResponse{Status: rest.StatusFrom(resp.Common), URL: resp.URL})
}

// CancelTrial handles POST /api/v1/apps/catalog/cancel-trial.
func (h *AppCatalogHandler) CancelTrial(c *gin.Context) {
	var req appcatalogdto.CancelTrialRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.CancelTrial(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), appcatalogdto.CancelTrialResponse{Status: rest.StatusFrom(resp.Common)})
}

// StartNow handles POST /api/v1/apps/catalog/start-now.
func (h *AppCatalogHandler) StartNow(c *gin.Context) {
	var req appcatalogdto.StartNowRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.StartNow(appcatalogservice.StartNowArgs{ServiceArgs: args, TenantID: req.TenantID})
	c.JSON(int(resp.Common.Code), appcatalogdto.StartNowResponse{Status: rest.StatusFrom(resp.Common)})
}

// SubscribeLink handles POST /api/v1/apps/catalog/subscribe-link.
func (h *AppCatalogHandler) SubscribeLink(c *gin.Context) {
	var req appcatalogdto.SubscribeLinkRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.SubscribeLink(appcatalogservice.SubscribeLinkArgs{ServiceArgs: args, TenantID: req.TenantID, Item: req.Item, Quantity: req.Quantity})
	c.JSON(int(resp.Common.Code), appcatalogdto.SubscribeLinkResponse{Status: rest.StatusFrom(resp.Common), URL: resp.URL, Discount: resp.Discount})
}

// ChangeSubscription handles POST /api/v1/apps/catalog/change-subscription.
func (h *AppCatalogHandler) ChangeSubscription(c *gin.Context) {
	var req appcatalogdto.ChangeSubscriptionRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.ChangeSubscription(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), appcatalogdto.ChangeSubscriptionResponse{Status: rest.StatusFrom(resp.Common), Changed: resp.Changed})
}

// SaveDiscount handles POST /api/v1/apps/catalog/save-discount.
func (h *AppCatalogHandler) SaveDiscount(c *gin.Context) {
	var req appcatalogdto.SaveDiscountRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.SaveDiscount(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), appcatalogdto.SaveDiscountResponse{Status: rest.StatusFrom(resp.Common), ID: resp.ID})
}

// StopDiscount handles POST /api/v1/apps/catalog/stop-discount.
func (h *AppCatalogHandler) StopDiscount(c *gin.Context) {
	var req appcatalogdto.StopDiscountRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.StopDiscount(appcatalogservice.StopDiscountArgs{ServiceArgs: args, ID: req.ID})
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// Again handles POST /api/v1/apps/catalog/again.
func (h *AppCatalogHandler) Again(c *gin.Context) {
	var req appcatalogdto.AgainRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.Again(appcatalogservice.AgainArgs{ServiceArgs: args, TenantID: req.TenantID, Subscription: req.Subscription})
	c.JSON(int(resp.Common.Code), appcatalogdto.AgainFrom(resp))
}

// StartAgain handles POST /api/v1/apps/catalog/start-again.
func (h *AppCatalogHandler) StartAgain(c *gin.Context) {
	var req appcatalogdto.StartAgainRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.StartAgain(appcatalogservice.StartAgainArgs{ServiceArgs: args, TenantID: req.TenantID, Subscription: req.Subscription, Total: req.Total})
	c.JSON(int(resp.Common.Code), appcatalogdto.StartAgainResponse{Status: rest.StatusFrom(resp.Common)})
}
