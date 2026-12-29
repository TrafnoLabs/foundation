package gamefiles

import (
	"errors"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Path is where the files are put in and read.
const Path = "/api/v1/game/files"

// Response is what putting a file in answers.
type Response struct {
	rest.Status
	File *Kept `json:"file,omitempty"`
}

// Register adds the routes: POST with the file as the body, and GET by a
// file's hash. Who may see games may read their files, who may change games
// may put one in; it becomes a game's by an asset part that names it.
func Register(router gin.IRouter, store func() Store) {
	g := router.Group(Path, rest.RequireUser())
	g.POST("", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		args, ok := may(c, "game.write")
		if !ok {
			return
		}
		kept, err := store().Put(args.Context(), args.Principal.TenantID, c.Request.Body)
		var wrong *ErrWrong
		switch {
		case errors.As(err, &wrong):
			fail(c, args, http.StatusUnprocessableEntity, log.Code("game_file_wrong").Public(wrong.Message).New(wrong.Message))
		case trial.Refused(err):
			fail(c, args, http.StatusConflict, err)
		case err != nil:
			fail(c, args, http.StatusInternalServerError, err)
		default:
			c.JSON(http.StatusOK, Response{File: &kept})
		}
	})
	g.GET(":hash", func(c *gin.Context) {
		args, ok := may(c, "game.read")
		if !ok {
			return
		}
		content, kept, ok, err := store().Open(args.Context(), args.Principal.TenantID, c.Param("hash"))
		switch {
		case err != nil:
			fail(c, args, http.StatusInternalServerError, err)
			return
		case !ok:
			fail(c, args, http.StatusNotFound, log.Code("game_file_missing").New("this file is not kept here"))
			return
		}
		defer content.Close()
		c.Header("Cache-Control", "private, max-age=31536000, immutable")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
		c.DataFromReader(http.StatusOK, kept.Size, ContentType(kept.Type), content, nil)
	})
}

func may(c *gin.Context, action string) (features.ServiceArgs, bool) {
	args := rest.Args(c)
	resource := authz.Tenant(args.Principal)
	if err := authz.Check(args.Context(), args.Principal, action, resource).Err(action, resource); err != nil {
		fail(c, args, authz.Status, err)
		return args, false
	}
	return args, true
}

func fail(c *gin.Context, args features.ServiceArgs, status uint16, err error) {
	c.JSON(int(status), Response{Status: rest.StatusFrom(*args.Fail(status, err))})
}
