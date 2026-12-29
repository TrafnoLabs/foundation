// Package appcataloghandlers is the application catalog over REST, and its
// lists as live queries (forge 88a).
package appcataloghandlers

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features/apps/rest/appcatalogdto"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

type AppCatalogHandler struct {
	service appcatalogservice.Service
}

func (h *AppCatalogHandler) Register(router gin.IRouter, service appcatalogservice.Service) {
	h.service = service

	group := router.Group("/apps/catalog")

	group.POST("/list", h.List)
	group.POST("/offers", h.Offers)
	group.POST("/set-offer", h.SetOffer)
	group.POST("/offer-tenant", h.OfferTenant)
	group.POST("/install", h.Install)
	group.POST("/review-update", h.ReviewUpdate)
	group.POST("/uninstall", h.Uninstall)
	group.POST("/set-seller", h.SetSeller)
	group.POST("/set-sale", h.SetSale)
	group.POST("/set-seat", h.SetSeat)
	group.POST("/seat-price", h.SeatPrice)
	group.POST("/add-seat", h.AddSeat)
	group.POST("/join-subscription", h.JoinSubscription)
	group.GET("/personal", h.PersonalPlans)
	group.POST("/pay-personal", h.PayPersonal)
	group.POST("/personal-bill", h.SetPersonalBill)
	group.POST("/pay-link", h.PayLink)
	group.POST("/cancel-trial", h.CancelTrial)
	group.POST("/start-now", h.StartNow)
	group.POST("/again", h.Again)
	group.POST("/start-again", h.StartAgain)
	group.POST("/changes", h.Changes)
	group.POST("/preview-change", h.PreviewChange)
	group.POST("/change-bundle", h.ChangeBundle)
	group.POST("/end-subscription", h.EndSubscription)
	group.POST("/subscribe-link", h.SubscribeLink)
	group.POST("/change-subscription", h.ChangeSubscription)
	group.POST("/save-discount", h.SaveDiscount)
	group.POST("/stop-discount", h.StopDiscount)
}

// List handles POST /api/v1/apps/catalog/list.
func (h *AppCatalogHandler) List(c *gin.Context) {
	var req appcatalogdto.ListRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.List(appcatalogservice.ListArgs{ServiceArgs: args, TenantID: req.TenantID})
	c.JSON(int(resp.Common.Code), appcatalogdto.ListResponse{Status: rest.StatusFrom(resp.Common), Apps: appcatalogdto.ItemsFrom(resp.Apps)})
}

// Offers handles POST /api/v1/apps/catalog/offers.
func (h *AppCatalogHandler) Offers(c *gin.Context) {
	resp := h.service.Offers(appcatalogservice.OffersArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), appcatalogdto.OffersResponse{Status: rest.StatusFrom(resp.Common), Apps: appcatalogdto.OffersFrom(resp.Apps)})
}

// SetOffer handles POST /api/v1/apps/catalog/set-offer.
func (h *AppCatalogHandler) SetOffer(c *gin.Context) {
	var req appcatalogdto.SetOfferRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	a, err := req.ToArgs(args)
	if err != nil {
		f := args.Fail(http.StatusBadRequest, logging.Code("bad_tenant").Public("A tenant id is not a number").Wrap(err))
		c.JSON(int(f.Code), rest.StatusFrom(*f))
		return
	}
	resp := h.service.SetOffer(a)
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// OfferTenant handles POST /api/v1/apps/catalog/offer-tenant.
func (h *AppCatalogHandler) OfferTenant(c *gin.Context) {
	var req appcatalogdto.OfferTenantRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.OfferTenant(appcatalogservice.OfferTenantArgs{ServiceArgs: args, App: req.App, TenantID: req.TenantID, Offered: req.Offered})
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// Install handles POST /api/v1/apps/catalog/install.
func (h *AppCatalogHandler) Install(c *gin.Context) {
	var req appcatalogdto.InstallRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.Install(appcatalogservice.InstallArgs{ServiceArgs: args, App: req.App, TenantID: req.TenantID, Update: req.Update, Picks: appcatalogdto.PicksOf(req.Picks), Reset: req.Reset})
	if resp.Installed == nil {
		resp.Installed = []string{}
	}
	c.JSON(int(resp.Common.Code), appcatalogdto.InstallResponse{Status: rest.StatusFrom(resp.Common), Installed: resp.Installed})
}

// ReviewUpdate handles POST /api/v1/apps/catalog/review-update.
func (h *AppCatalogHandler) ReviewUpdate(c *gin.Context) {
	var req appcatalogdto.ReviewUpdateRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.ReviewUpdate(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), appcatalogdto.ReviewUpdateResponseFrom(resp))
}

// Uninstall handles POST /api/v1/apps/catalog/uninstall.
func (h *AppCatalogHandler) Uninstall(c *gin.Context) {
	var req appcatalogdto.UninstallRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.Uninstall(appcatalogservice.UninstallArgs{ServiceArgs: args, App: req.App, TenantID: req.TenantID, WithApps: req.WithApps})
	if resp.Uninstalled == nil {
		resp.Uninstalled = []string{}
	}
	c.JSON(int(resp.Common.Code), appcatalogdto.UninstallResponse{Status: rest.StatusFrom(resp.Common), Uninstalled: resp.Uninstalled})
}
