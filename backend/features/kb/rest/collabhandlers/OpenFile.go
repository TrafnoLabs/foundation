package collabhandlers

import (
	"github.com/SgtFlame/foundation/backend/features/kb/rest/collabdto"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// OpenFile handles POST /api/v1/kb/collab/files/open.
func (ch *CollabHandler) OpenFile(c *gin.Context) {
	var req collabdto.OpenFileRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}

	resp := ch.service.OpenFile(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), collabdto.OpenFileResponseFrom(resp))
}

// RenameFile handles POST /api/v1/kb/collab/files/rename.
func (ch *CollabHandler) RenameFile(c *gin.Context) {
	var req collabdto.RenameFileRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := ch.service.RenameFile(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), collabdto.RenameFileResponseFrom(resp))
}

// DeleteFile handles POST /api/v1/kb/collab/files/delete.
func (ch *CollabHandler) DeleteFile(c *gin.Context) {
	var req collabdto.DeleteFileRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := ch.service.DeleteFile(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// SaveText handles POST /api/v1/kb/collab/files/text.
func (ch *CollabHandler) SaveText(c *gin.Context) {
	var req collabdto.SaveTextRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := ch.service.SaveText(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), collabdto.SaveTextResponseFrom(resp))
}

// OpenDoc handles POST /api/v1/collab/docs/open.
func (ch *CollabHandler) OpenDoc(c *gin.Context) {
	var req collabdto.OpenDocRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	if req.Tenant != "" {
		as, refused := liveservice.MemberArgs(args, req.Tenant)
		if refused != nil {
			c.JSON(int(refused.Code), collabdto.OpenFileResponse{Status: rest.StatusFrom(*refused)})
			return
		}
		args = as
	}
	resp := ch.service.OpenDoc(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), collabdto.OpenFileResponseFrom(resp))
}
