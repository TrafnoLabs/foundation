package recordhandlers

import (
	"net/http"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features/records/rest/recorddto"
	"github.com/SgtFlame/foundation/backend/features/records/services/recordservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// UploadPiece handles POST /api/v1/records/files/pieces/:upload/:index
// ?entity=: the piece's bytes are the body.
func (rh *RecordHandler) UploadPiece(c *gin.Context) {
	args := rest.Args(c)
	index, err := strconv.Atoi(c.Param("index"))
	if err != nil {
		c.JSON(http.StatusBadRequest, rest.Status{Message: "a piece is named by its place, from 0", ErrorCode: "bad_request"})
		return
	}
	resp := rh.service.UploadPiece(recordservice.UploadPieceArgs{ServiceArgs: args, Entity: c.Query("entity"), Upload: c.Param("upload"), Index: index, Content: c.Request.Body})
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// JoinPieces handles POST /api/v1/records/files/pieces/:upload.
func (rh *RecordHandler) JoinPieces(c *gin.Context) {
	var req recorddto.JoinPiecesRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := rh.service.JoinPieces(req.ToArgs(args, c.Param("upload")))
	c.JSON(int(resp.Common.Code), recorddto.UploadFileResponseFrom(resp))
}
