package identityhandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/gin-gonic/gin"
)

type IdentityHandler struct {
	service identityservice.Service
}

// Register maps the identity routes. They work signed out, so serve.go
// registers them outside rest.RequireUser; the operations check the
// principal themselves.
func (ih *IdentityHandler) Register(router gin.IRouter, service identityservice.Service) {
	ih.service = service

	group := router.Group("/identity")

	group.GET("/status", ih.Status)
	group.GET("/agreement", ih.Agreement)
	group.POST("/agreement/accept", ih.AcceptAgreement)
	group.POST("/setup", ih.Setup)
	group.POST("/login", ih.Login)
	group.POST("/refresh", ih.Refresh)
	group.POST("/logout", ih.Logout)
	group.POST("/switch-tenant", ih.SwitchTenant)
	group.POST("/account", ih.UpdateAccount)
	group.POST("/step", ih.GiveStep)
	group.POST("/step/set-up", ih.SetUpStep)
	group.POST("/confirm", ih.Confirm)
	group.POST("/factors/list", ih.Factors)
	group.POST("/factors/begin", ih.BeginFactor)
	group.POST("/factors/confirm", ih.ConfirmFactor)
	group.POST("/factors/rename", ih.RenameFactor)
	group.POST("/factors/remove", ih.RemoveFactor)
	group.POST("/factors/recovery-codes", ih.RecoveryCodes)
	group.POST("/step/mail", ih.MailStep)
	group.POST("/password/forgot", ih.ForgotPassword)
	group.POST("/password/new", ih.NewPassword)
	group.POST("/private-address", ih.PrivateAddress)
	group.POST("/private-address/give", ih.GiveAddress)
	group.POST("/private-address/confirm", ih.ConfirmAddress)
	group.POST("/step/lost", ih.LoseStep)
	group.POST("/lost", ih.Lost)
	group.POST("/lost/return", ih.ReturnLost)
	group.GET("/leaving", ih.Leaving)
	group.POST("/leave", ih.Leave)
	group.POST("/leaving/link", ih.LeavingLink)
	group.POST("/come-back", ih.ComeBack)
	group.POST("/passkeys/ask", ih.AskPasskey)
	group.POST("/passkeys/add", ih.AddPasskey)
	group.POST("/passkeys/sign-in", ih.PasskeySignIn)
}
