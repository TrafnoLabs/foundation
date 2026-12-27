package library

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/volumehandlers"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Where the pictures of a library's files are (forge 170j-11), under the
// paths the sessions' cookies are sent to: …/<tenant>/<space>/<volume>/<path>.
const (
	GuestPicturePath  = "/api/v1/guest/library/"
	MemberPicturePath = "/api/v1/nexus/library/"
)

// Picture is a picture of a Volume the space attaches, for whoever reads the
// space, as File is for its text.
func Picture(ctx context.Context, d Deps, p features.Principal, space, volume, rel string) ([]byte, string, error) {
	o, _ := open(ctx, d, p, space)
	if o == nil || o.dirs[volume] == "" {
		return nil, "", volumeservice.ErrNoPicture
	}
	return volumeservice.PictureAt(o.dirs[volume], rel)
}

// RegisterPictures adds the routes.
func RegisterPictures(router gin.IRouter, deps func() Deps, s files.Sessions) {
	for _, g := range s.Groups(router, GuestPicturePath, MemberPicturePath) {
		g.GET(":tenant/:space/:volume/*path", func(c *gin.Context) {
			p := files.Principal(c)
			data, t, err := Picture(c.Request.Context(), deps(), p, c.Param("space"), c.Param("volume"), strings.TrimPrefix(c.Param("path"), "/"))
			if err == nil {
				volumehandlers.ServePicture(c, t, data)
				return
			}
			status := http.StatusInternalServerError
			if errors.Is(err, volumeservice.ErrNoPicture) {
				status = http.StatusNotFound
			} else if errors.Is(err, volumeservice.ErrPictureTooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			args := features.ServiceArgs{Ctx: c.Request.Context(), Principal: p}
			c.Header("Cache-Control", "no-store")
			c.JSON(status, rest.StatusFrom(*args.Fail(uint16(status), log.Code("no_picture").Wrap(err))))
		})
	}
}
