package volumehandlers

import (
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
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
	group.POST("/deploy", vh.Deploy)
	group.GET("/pictures/*path", vh.ReadPicture)

	// PDF and Word files (forge 84b-2, Files.go)
	files := router.Group("/kb/files")
	files.POST("/pieces/:upload/:index", vh.UploadPiece)
	files.POST("/add", vh.AddFile)
	files.POST("/rename", vh.RenameFile)
	files.POST("/delete", vh.DeleteFile)
	files.POST("/read", vh.ReadAgain)
	files.GET("/content", vh.ReadFile)
	// A PDF by its pages (forge 84c-1, Pages.go)
	files.GET("/pages", vh.OpenPages)
	files.GET("/pages/:page", vh.ReadPage)
	files.GET("/pages/:page/picture", vh.DrawPage)
	files.GET("/find", vh.FindInPages)
	files.POST("/passage", vh.MarkPassage)
	files.GET("/space", vh.FileSpace)
}
