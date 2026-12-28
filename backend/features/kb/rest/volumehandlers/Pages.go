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

// FilePages are the handlers of what a viewer shows of a PDF (forge 84c-1)
// or a Word file (84c-3), for whichever file a request names: one of a Volume,
// or of a space's Library.
type FilePages struct {
	Service volumeservice.Service
	// File is the file a request is about, without its extension, its type
	// and who asks; false when it has answered itself.
	File func(c *gin.Context) (features.ServiceArgs, kbservice.VolumePath, string, bool)
}

// Register adds the routes to a group.
func (h FilePages) Register(files gin.IRouter) {
	files.GET("/pages", h.OpenPages)
	files.GET("/pages/:page", h.ReadPage)
	files.GET("/pages/:page/picture", h.DrawPage)
	files.GET("/find", h.FindInPages)
	files.GET("/document", h.ReadDocument)
	files.POST("/passage", h.MarkPassage)
}

// typed is the file when it is of a type; false when it has answered.
func (h FilePages) typed(c *gin.Context, want, message string) (features.ServiceArgs, kbservice.VolumePath, bool) {
	args, file, typ, ok := h.File(c)
	if ok && typ != want {
		c.JSON(http.StatusBadRequest, rest.Status{Message: message, ErrorCode: "unsupported_file_type"})
		return args, file, false
	}
	return args, file, ok
}

func (h FilePages) pdf(c *gin.Context) (features.ServiceArgs, kbservice.VolumePath, bool) {
	return h.typed(c, "pdf", "only a PDF has pages")
}

func number(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0 // no page has it
	}
	return n
}

// OpenPages handles GET /pages.
func (h FilePages) OpenPages(c *gin.Context) {
	args, file, ok := h.pdf(c)
	if !ok {
		return
	}
	resp := h.Service.OpenPages(volumeservice.OpenPagesArgs{ServiceArgs: args, Path: file})
	c.JSON(int(resp.Common.Code), volumedto.OpenPagesResponseFrom(resp))
}

// ReadPage handles GET /pages/:page, the page's words.
func (h FilePages) ReadPage(c *gin.Context) {
	args, file, ok := h.pdf(c)
	if !ok {
		return
	}
	resp := h.Service.ReadPage(volumeservice.ReadPageArgs{ServiceArgs: args, Path: file, Page: number(c.Param("page"))})
	c.JSON(int(resp.Common.Code), volumedto.ReadPageResponseFrom(resp))
}

// DrawPage handles GET /pages/:page/picture?width=1400. The
// browser keeps the picture but asks again each time, so that whoever may no
// longer read the file sees no more of it.
func (h FilePages) DrawPage(c *gin.Context) {
	args, file, ok := h.pdf(c)
	if !ok {
		return
	}
	resp := h.Service.DrawPage(volumeservice.DrawPageArgs{ServiceArgs: args, Path: file, Page: number(c.Param("page")), Width: number(c.Query("width"))})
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

// FindInPages handles GET /find?q=.
func (h FilePages) FindInPages(c *gin.Context) {
	args, file, ok := h.pdf(c)
	if !ok {
		return
	}
	resp := h.Service.FindInPages(volumeservice.FindInPagesArgs{ServiceArgs: args, Path: file, Query: c.Query("q")})
	c.JSON(int(resp.Common.Code), volumedto.FindInPagesResponseFrom(resp))
}

// ReadDocument handles GET /document, a Word file's.
func (h FilePages) ReadDocument(c *gin.Context) {
	args, file, ok := h.typed(c, "word", "only a Word file is read as a document")
	if !ok {
		return
	}
	resp := h.Service.ReadDocument(volumeservice.ReadDocumentArgs{ServiceArgs: args, Path: file})
	c.Header("Cache-Control", "no-store")
	c.JSON(int(resp.Common.Code), volumedto.ReadDocumentResponseFrom(resp))
}

// MarkPassage handles POST /passage, of either.
func (h FilePages) MarkPassage(c *gin.Context) {
	var req volumedto.MarkPassageRequest
	if _, ok := rest.Bind(c, &req); !ok {
		return
	}
	args, file, typ, ok := h.File(c)
	if !ok {
		return
	}
	resp := h.Service.MarkPassage(req.ToArgs(args, file, typ))
	c.JSON(int(resp.Common.Code), volumedto.MarkPassageResponseFrom(resp))
}
