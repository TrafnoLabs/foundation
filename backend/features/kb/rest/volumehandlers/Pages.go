package volumehandlers

import (
	"net/http"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/volumedto"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// The handlers of a PDF's pages (forge 84c-1), under /api/v1/kb/files. The
// file is named as ReadFile's is: ?path=handbook/Lease.pdf.

// pdfOf is the PDF ?path= names; false when it has answered that there is none.
func pdfOf(c *gin.Context) (features.ServiceArgs, kbservice.VolumePath, bool) {
	args := rest.Args(c)
	file, typ, ok := fileOf(c)
	if ok && typ != "pdf" {
		c.JSON(http.StatusBadRequest, rest.Status{Message: "only a PDF has pages", ErrorCode: "unsupported_file_type"})
		return args, file, false
	}
	return args, file, ok
}

func number(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0 // no page has it
	}
	return n
}

// OpenPages handles GET /api/v1/kb/files/pages.
func (vh *VolumeHandler) OpenPages(c *gin.Context) {
	args, file, ok := pdfOf(c)
	if !ok {
		return
	}
	resp := vh.service.OpenPages(volumeservice.OpenPagesArgs{ServiceArgs: args, Path: file})
	c.JSON(int(resp.Common.Code), volumedto.OpenPagesResponseFrom(resp))
}

// ReadPage handles GET /api/v1/kb/files/pages/:page, the page's words.
func (vh *VolumeHandler) ReadPage(c *gin.Context) {
	args, file, ok := pdfOf(c)
	if !ok {
		return
	}
	resp := vh.service.ReadPage(volumeservice.ReadPageArgs{ServiceArgs: args, Path: file, Page: number(c.Param("page"))})
	c.JSON(int(resp.Common.Code), volumedto.ReadPageResponseFrom(resp))
}

// DrawPage handles GET /api/v1/kb/files/pages/:page/picture?width=1400. The
// browser keeps the picture but asks again each time, so that whoever may no
// longer read the file sees no more of it.
func (vh *VolumeHandler) DrawPage(c *gin.Context) {
	args, file, ok := pdfOf(c)
	if !ok {
		return
	}
	resp := vh.service.DrawPage(volumeservice.DrawPageArgs{ServiceArgs: args, Path: file, Page: number(c.Param("page")), Width: number(c.Query("width"))})
	if resp.Common.Code != http.StatusOK {
		c.Header("Cache-Control", "no-store")
		c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
		return
	}
	etag := `"` + resp.Version[:16] + "-" + c.Param("page") + "-" + strconv.Itoa(len(resp.Picture)) + `"`
	c.Header("Cache-Control", "private, no-cache")
	c.Header("ETag", etag)
	c.Header("X-Content-Type-Options", "nosniff")
	if c.GetHeader("If-None-Match") == etag {
		c.Status(http.StatusNotModified)
		return
	}
	c.Data(http.StatusOK, resp.ContentType, resp.Picture)
}

// FindInPages handles GET /api/v1/kb/files/find?q=.
func (vh *VolumeHandler) FindInPages(c *gin.Context) {
	args, file, ok := pdfOf(c)
	if !ok {
		return
	}
	resp := vh.service.FindInPages(volumeservice.FindInPagesArgs{ServiceArgs: args, Path: file, Query: c.Query("q")})
	c.JSON(int(resp.Common.Code), volumedto.FindInPagesResponseFrom(resp))
}

// MarkPassage handles POST /api/v1/kb/files/passage.
func (vh *VolumeHandler) MarkPassage(c *gin.Context) {
	var req volumedto.MarkPassageRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := vh.service.MarkPassage(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), volumedto.MarkPassageResponseFrom(resp))
}
