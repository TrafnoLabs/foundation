package volumehandlers

import (
	"bytes"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// ReadPicture handles GET /api/v1/kb/volumes/pictures/<path>, a picture a
// Volume's page shows (forge 170j-11).
func (vh *VolumeHandler) ReadPicture(c *gin.Context) {
	resp := vh.service.ReadPicture(volumeservice.ReadPictureArgs{ServiceArgs: rest.Args(c), Path: strings.TrimPrefix(c.Param("path"), "/")})
	if resp.Common.Code != http.StatusOK {
		c.Header("Cache-Control", "no-store")
		c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
		return
	}
	ServePicture(c, resp.Type, resp.Data)
}

// ServePicture answers with a picture, kept by this browser alone and asked
// for again, so one the reader may no longer see is gone at once.
func ServePicture(c *gin.Context, contentType string, data []byte) {
	c.Header("Content-Type", contentType)
	c.Header("Content-Disposition", "inline")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	c.Header("Cache-Control", "private, no-cache")
	c.Header("ETag", `"`+volumeservice.PictureHash(data)[:32]+`"`)
	http.ServeContent(c.Writer, c.Request, path.Base(c.Request.URL.Path), time.Time{}, bytes.NewReader(data))
}
