package invitationhandlers

import (
	"net/http"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identityhandlers"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/invitationdto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// Options handles POST /api/v1/identity/invitations/options.
func (h *InvitationHandler) Options(c *gin.Context) {
	resp := h.service.Options(invitationservice.OptionsArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), invitationdto.OptionsResponseFrom(resp))
}

// base is the address the caller's browser has the workbench at, for the
// link when the server was not told its own (serve --public-url).
func base(r *http.Request) string {
	scheme, host := "http", r.Host
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	if fwd, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Host"), ","); strings.TrimSpace(fwd) != "" {
		host = strings.TrimSpace(fwd)
	}
	return scheme + "://" + host
}

// Create handles POST /api/v1/identity/invitations/create.
func (h *InvitationHandler) Create(c *gin.Context) {
	var req invitationdto.CreateRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.Create(req.ToArgs(args, base(c.Request)))
	c.JSON(int(resp.Common.Code), invitationdto.CreateResponse{Status: rest.StatusFrom(resp.Common), ID: resp.Invitation.ID})
}

// List handles POST /api/v1/identity/invitations/list.
func (h *InvitationHandler) List(c *gin.Context) {
	resp := h.service.List(invitationservice.ListArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), invitationdto.ListResponseFrom(resp))
}

// Link handles POST /api/v1/identity/invitations/link.
func (h *InvitationHandler) Link(c *gin.Context) {
	var req invitationdto.IDRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.Link(invitationservice.LinkArgs{ServiceArgs: args, ID: req.ID})
	c.JSON(int(resp.Common.Code), invitationdto.LinkResponse{Status: rest.StatusFrom(resp.Common), URL: resp.URL})
}

// Send handles POST /api/v1/identity/invitations/send.
func (h *InvitationHandler) Send(c *gin.Context) {
	var req invitationdto.IDRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.Send(invitationservice.SendArgs{ServiceArgs: args, ID: req.ID})
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// Retry handles POST /api/v1/identity/invitations/retry.
func (h *InvitationHandler) Retry(c *gin.Context) {
	var req invitationdto.IDRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.Retry(invitationservice.RetryArgs{ServiceArgs: args, ID: req.ID})
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// Cancel handles POST /api/v1/identity/invitations/cancel.
func (h *InvitationHandler) Cancel(c *gin.Context) {
	var req invitationdto.IDRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.Cancel(invitationservice.CancelArgs{ServiceArgs: args, ID: req.ID})
	c.JSON(int(resp.Common.Code), invitationdto.CancelResponse{Status: rest.StatusFrom(resp.Common), TenantKept: resp.TenantKept})
}

// Look handles POST /api/v1/identity/invitation/look, signed out.
func (h *InvitationHandler) Look(c *gin.Context) {
	if identityhandlers.RefusedOnGuestHost(c) {
		return
	}
	var req invitationdto.LookRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := h.service.Look(invitationservice.LookArgs{ServiceArgs: args, Token: req.Token})
	c.JSON(int(resp.Common.Code), invitationdto.LookResponseFrom(resp))
}

// Accept handles POST /api/v1/identity/invitation/accept, signed out: it
// starts the person's session, as signing in does.
func (h *InvitationHandler) Accept(c *gin.Context) {
	if identityhandlers.RefusedOnGuestHost(c) {
		return
	}
	var req invitationdto.AcceptRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	in := req.ToArgs(args)
	in.Visitor, in.Refresh = rest.Visitor(c), identityhandlers.RefreshToken(c)
	resp := h.service.Accept(in)
	if resp.Common.Code >= 300 {
		identityhandlers.RetryAfter(c, resp.RetryAfter)
		c.JSON(int(resp.Common.Code), identitydto.SessionResponseFrom(resp.Common, resp.Session, nil))
		return
	}
	if resp.Step != nil {
		c.JSON(int(resp.Common.Code), identitydto.StepResponse(resp.Common, *resp.Step))
		return
	}
	if resp.Session.Access == "" { // they joined as they are, or said no
		c.JSON(int(resp.Common.Code), identitydto.SessionResponse{Status: rest.StatusFrom(resp.Common), Joined: resp.Joined})
		return
	}
	identityhandlers.SetSession(c, resp.Session)
	account := identitydto.AccountFrom(resp.Account)
	c.JSON(int(resp.Common.Code), identitydto.SessionResponseFrom(resp.Common, resp.Session, &account))
}
