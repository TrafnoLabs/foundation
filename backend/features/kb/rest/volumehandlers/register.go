package volumehandlers

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

type VolumeHandler struct {
	service volumeservice.Service
}

func (vh *VolumeHandler) Register(router gin.IRouter, service volumeservice.Service) {
	vh.service = service

	group := router.Group("/kb/volumes")

	group.POST("/folders/list", vh.ListFolder)
	group.POST("/folders/make", vh.MakeFolder)
	group.POST("/folders/remove", vh.RemoveFolder)
	group.POST("/create", vh.CreateVolume)
	group.POST("/files/create", vh.CreateFile)
	group.POST("/class", vh.SetClass)
	group.POST("/scans", vh.SetScanRule)
	group.POST("/deploy", vh.Deploy)
	group.GET("/pictures/*path", vh.ReadPicture)

	// PDF and Word files (forge 84b-2, Files.go)
	files := router.Group("/kb/files")
	files.POST("/pieces/:upload/:index", vh.UploadPiece)
	files.POST("/add", vh.AddFile)
	files.POST("/rename", vh.RenameFile)
	files.POST("/delete", vh.DeleteFile)
	files.POST("/read", vh.ReadAgain)
	// Scanned pages read by an AI model (forge 84c-2, Scans.go)
	files.POST("/scan/quote", vh.QuoteScan)
	files.POST("/scan/start", vh.StartScan)
	files.POST("/scan/stop", vh.StopScan)
	files.GET("/content", vh.ReadFile)
	// What a viewer shows of them (forge 84c-1, 84c-3, Pages.go)
	FilePages{Service: service, File: func(c *gin.Context) (features.ServiceArgs, kbservice.VolumePath, string, bool) {
		file, typ, ok := FileOf(c)
		return rest.Args(c), file, typ, ok
	}}.Register(files)
	files.GET("/space", vh.FileSpace)
}
