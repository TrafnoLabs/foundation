package indexhandlers

import (
	"github.com/SgtFlame/foundation/backend/features/index/rest/indexdto"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// Status handles GET /api/v1/index/status.
func (ih *IndexHandler) Status(c *gin.Context) {
	resp := ih.service.Status(indexservice.StatusArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), indexdto.StatusResponseFrom(resp))
}
