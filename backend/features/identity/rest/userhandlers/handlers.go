package userhandlers

import (
	"github.com/SgtFlame/foundation/backend/features/identity/rest/userdto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/userservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// List handles POST /api/v1/identity/users/list.
func (uh *UserHandler) List(c *gin.Context) {
	resp := uh.service.List(userservice.ListArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), userdto.ListResponseFrom(resp))
}

// Create handles POST /api/v1/identity/users/create.
func (uh *UserHandler) Create(c *gin.Context) {
	var req userdto.CreateRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := uh.service.Create(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), userdto.UserResponseFrom(resp.Common, resp.User))
}

// Update handles POST /api/v1/identity/users/update.
func (uh *UserHandler) Update(c *gin.Context) {
	var req userdto.UpdateRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := uh.service.Update(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), userdto.UserResponseFrom(resp.Common, resp.User))
}

// ResetFactors handles POST /api/v1/identity/users/reset-factors.
func (uh *UserHandler) ResetFactors(c *gin.Context) {
	var req userdto.ResetFactorsRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := uh.service.ResetFactors(userservice.ResetFactorsArgs{ServiceArgs: args, UserID: req.UserID})
	c.JSON(int(resp.Common.Code), userdto.UserResponseFrom(resp.Common, resp.User))
}

// AskToLeave handles POST /api/v1/identity/users/ask-to-leave.
func (uh *UserHandler) AskToLeave(c *gin.Context) {
	var req userdto.AskToLeaveRequest
	if args, ok := rest.Bind(c, &req); ok {
		resp := uh.service.AskToLeave(userservice.AskToLeaveArgs{ServiceArgs: args, UserID: req.UserID})
		c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
	}
}

// Leavers handles GET /api/v1/identity/users/leavers.
func (uh *UserHandler) Leavers(c *gin.Context) {
	resp := uh.service.Leavers(userservice.LeaversArgs{ServiceArgs: rest.Args(c)})
	c.JSON(int(resp.Common.Code), userdto.LeaversResponseFrom(resp))
}
