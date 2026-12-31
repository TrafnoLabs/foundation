package identityhandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// Agreement handles GET /api/v1/identity/agreement.
func (ih *IdentityHandler) Agreement(c *gin.Context) {
	resp := ih.service.Agreement(identityservice.AgreementArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), identitydto.AgreementResponseFrom(resp))
}

// AcceptAgreement handles POST /api/v1/identity/agreement/accept.
func (ih *IdentityHandler) AcceptAgreement(c *gin.Context) {
	var req identitydto.AcceptAgreementRequest
	if args, ok := rest.Bind(c, &req); ok {
		resp := ih.service.AcceptAgreement(identityservice.AcceptAgreementArgs{ServiceArgs: args, Version: req.Version, Hash: req.Hash})
		c.JSON(int(resp.Common.Code), identitydto.AgreementResponseFrom(resp))
	}
}
