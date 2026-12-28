package volumehandlers

import (
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/kb/rest/volumedto"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// The handlers of the PDF and Word files people add to a Volume (forge
// 84b-2), under /api/v1/kb/files.

// UploadPiece handles POST /api/v1/kb/files/pieces/:upload/:index?folder=:
// the piece's bytes are the body, folder the path of the folder the file
// goes into.
func (vh *VolumeHandler) UploadPiece(c *gin.Context) {
	args := rest.Args(c)
	index, err := strconv.Atoi(c.Param("index"))
	if err != nil {
		c.JSON(http.StatusBadRequest, rest.Status{Message: "a piece is named by its place, from 0", ErrorCode: "bad_request"})
		return
	}
	folder := kbservice.NewVolumePath().Folder(strings.Split(strings.Trim(c.Query("folder"), "/"), "/")...)
	resp := vh.service.UploadPiece(volumeservice.UploadPieceArgs{ServiceArgs: args, Path: *folder, Upload: c.Param("upload"), Index: index, Content: c.Request.Body})
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// AddFile handles POST /api/v1/kb/files/add.
func (vh *VolumeHandler) AddFile(c *gin.Context) {
	var req volumedto.AddFileRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := vh.service.AddFile(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), volumedto.AddFileResponseFrom(resp))
}

// RenameFile handles POST /api/v1/kb/files/rename.
func (vh *VolumeHandler) RenameFile(c *gin.Context) {
	var req volumedto.RenameFileRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := vh.service.RenameFile(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), volumedto.RenameFileResponseFrom(resp))
}

// DeleteFile handles POST /api/v1/kb/files/delete.
func (vh *VolumeHandler) DeleteFile(c *gin.Context) {
	var req volumedto.DeleteFileRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := vh.service.DeleteFile(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// ReadAgain handles POST /api/v1/kb/files/read: a file that could not be read
// is read again (forge 84b-3).
func (vh *VolumeHandler) ReadAgain(c *gin.Context) {
	var req volumedto.ReadAgainRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := vh.service.ReadAgain(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// FileSpace handles GET /api/v1/kb/files/space.
func (vh *VolumeHandler) FileSpace(c *gin.Context) {
	resp := vh.service.FileSpace(volumeservice.FileSpaceArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), volumedto.FileSpaceResponseFrom(resp))
}

// FileOf is the file ?path= names, with its extension; false when it has
// answered that there is none.
func FileOf(c *gin.Context) (kbservice.VolumePath, string, bool) {
	folder, name := path.Split(strings.Trim(c.Query("path"), "/"))
	base, typ, ok := kbservice.SplitFile(name)
	if !ok {
		c.JSON(http.StatusNotFound, rest.Status{Message: "there is no such file", ErrorCode: "file_not_found"})
		return kbservice.VolumePath{}, "", false
	}
	file := kbservice.NewVolumePath()
	if folder != "" {
		file.Folder(strings.Split(strings.Trim(folder, "/"), "/")...)
	}
	file.Folder(base)
	return *file, typ, true
}

// ReadFile handles GET /api/v1/kb/files/content?path=handbook/Lease.pdf, with
// ranges: a download, unless inline=1 asks for a PDF to be shown.
func (vh *VolumeHandler) ReadFile(c *gin.Context) {
	args := rest.Args(c)
	file, typ, ok := FileOf(c)
	if !ok {
		return
	}
	resp := vh.service.ReadFile(volumeservice.ReadFileArgs{ServiceArgs: args, Path: file, Type: typ})
	if resp.Common.Code != http.StatusOK {
		c.Header("Cache-Control", "no-store")
		c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
		return
	}
	defer resp.Content.Close()
	ServeFile(c, resp, c.Query("inline") == "1")
}

// ServeFile sends a file somebody added, which nobody checked for what it
// might do in a browser: only a PDF is ever shown, by the browser's own
// viewer, and nothing in it runs as a page of ours.
func ServeFile(c *gin.Context, resp volumeservice.ReadFileResponse, inline bool) {
	t, _ := volumeservice.FileTypeOf(resp.Entry.Type)
	disposition := "attachment"
	if inline && t.ID == "pdf" {
		disposition = "inline"
	}
	c.Header("Content-Type", t.ContentType)
	c.Header("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": resp.Name}))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'")
	c.Header("Cache-Control", "private, no-cache") // asked for again, so one replaced or no longer theirs is gone at once
	c.Header("ETag", `"`+strconv.FormatInt(resp.Entry.Modified.UnixNano(), 36)+"-"+strconv.FormatInt(resp.Entry.Size, 36)+`"`)
	http.ServeContent(c.Writer, c.Request, "", resp.Entry.Modified, resp.Content)
}
