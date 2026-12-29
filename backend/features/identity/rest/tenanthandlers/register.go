package tenanthandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/gin-gonic/gin"
)

type TenantHandler struct {
	service tenantservice.Service
}

func (th *TenantHandler) Register(router gin.IRouter, service tenantservice.Service) {
	th.service = service

	group := router.Group("/identity/tenants")

	group.POST("/list", th.List)
	group.POST("/create", th.Create)
	group.POST("/rename", th.Rename)
	group.POST("/delete", th.Delete)
	group.POST("/suspend", th.Suspend) // forge 88k-5
	group.POST("/lift", th.Lift)
	group.POST("/members", th.Members)
	group.POST("/second-factor", th.SecondFactor)
	group.POST("/add-member", th.AddMember)
	group.POST("/add-guest", th.AddGuest)
	group.POST("/remove-member", th.RemoveMember)
	group.POST("/help", th.Help)
	group.POST("/end-help", th.EndHelp)
	group.POST("/helping", th.Helping)
	group.GET("/mine", th.MySides)
	group.POST("/make-personal", th.MakePersonal)
	group.POST("/ask", th.AskPersonal)
	group.POST("/hand-over", th.HandOver)
	group.POST("/answer", th.AnswerPersonal)
	group.POST("/withdraw", th.WithdrawPersonal)
	group.POST("/leave", th.Leave)
	group.POST("/close-personal", th.ClosePersonal)
	group.POST("/keep-personal", th.KeepPersonal)
	group.POST("/later-personal", th.LaterPersonal)
	group.POST("/sponsor", th.Sponsor)

	removals := router.Group("/identity/removals") // deleted tenants (forge 88k-10)
	removals.POST("/list", th.Removals)
	removals.POST("/restore", th.Restore)
	removals.POST("/now", th.RemoveNow)

	exports := router.Group("/identity/exports") // what people take with them (forge 88k-11)
	exports.POST("/ask", th.Export)
	exports.GET("", th.Exports)
	exports.GET("/:id/file", th.OpenExport)
}
