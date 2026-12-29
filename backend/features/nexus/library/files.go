package library

import (
	"net/http"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/volumehandlers"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Where a PDF or Word file of a library is shown from (forge 84c-3), under
// the paths the sessions' cookies are sent to:
// …/<tenant>/<space>/<volume>/pages?path=<the file in the Volume>.
const (
	GuestFilePath  = "/api/v1/guest/library-files/"
	MemberFilePath = "/api/v1/nexus/library-files/"
)

// RegisterFiles adds the routes. Each request opens the space again as
// whoever asks, so that one who left it, or a Volume no longer attached, is
// refused at once; the file itself is not given.
func RegisterFiles(router gin.IRouter, deps func() Deps, volumes func() volumeservice.Service, s files.Sessions) {
	for _, g := range s.Groups(router, GuestFilePath, MemberFilePath) {
		volumes := volumes()
		if volumes == nil {
			return
		}
		volumehandlers.FilePages{Service: volumes, File: func(c *gin.Context) (features.ServiceArgs, kbservice.VolumePath, string, bool) {
			args := features.ServiceArgs{Ctx: c.Request.Context(), Principal: files.Principal(c)}
			file, typ, why := fileIn(args, deps(), c.Param("space"), c.Param("volume"), c.Query("path"))
			if why != "" {
				c.Header("Cache-Control", "no-store")
				c.JSON(http.StatusNotFound, rest.StatusFrom(*args.Fail(http.StatusNotFound, log.Code("file_not_found").Errorf("%s", why))))
				return args, file, "", false
			}
			return args, file, typ, true
		}}.Register(g.Group(":tenant/:space/:volume"))
	}
}

// fileIn is a file of a Volume the space attaches, as the volume service
// names it, or why there is none for whoever asks.
func fileIn(args features.ServiceArgs, d Deps, space, volume, rel string) (kbservice.VolumePath, string, string) {
	o, why := open(args.Context(), d, args.Principal, space)
	if o == nil {
		return kbservice.VolumePath{}, "", why
	}
	dir := o.dirs[volume]
	if dir == "" {
		return kbservice.VolumePath{}, "", "the space does not hold this Library"
	}
	at, ok := inside(dir, rel)
	base, typ, known := kbservice.SplitFile(path.Base(filepath.ToSlash(at)))
	folder, err := filepath.Rel(o.root, filepath.Dir(at))
	if !ok || !known || at == dir || err != nil {
		return kbservice.VolumePath{}, "", "there is no such file"
	}
	file := kbservice.NewVolumePath()
	file.Folder(strings.Split(filepath.ToSlash(folder), "/")...)
	file.Folder(base)
	return *file, typ, ""
}
