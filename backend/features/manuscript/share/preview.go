package share

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/reader"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

const memberRefresh = "/api/v1/identity/refresh"

// RegisterPreview adds the pages of a book's edition as it is now (forge
// 81d-2), in the reader its readers have, for whoever may read the book.
// The file is made when it is asked for, and again once anything in it has
// changed; none is kept.
func RegisterPreview(router gin.IRouter, deps func() story.Deps, books *reader.Server) {
	books.Mount(router.Group(story.PreviewPath+":edition"), func(c *gin.Context) (reader.Visit, error) {
		args := rest.Args(c)
		p := args.Principal
		if p.Kind != features.PrincipalUser || p.UserID == 0 {
			return reader.Visit{}, reader.Refusal{Status: http.StatusUnauthorized, Message: "Sign in to read this book.", Refresh: memberRefresh}
		}
		id := c.Param("edition")
		v, err := story.EditionPreview(args, deps(), id)
		if errors.Is(err, story.ErrNoEdition) {
			return reader.Visit{}, reader.Refusal{Status: http.StatusNotFound, Message: "This edition is not here any more, or you may not read its book."}
		}
		if err != nil {
			return reader.Visit{}, err
		}
		return reader.Visit{
			Base: story.PreviewPath + id, Reader: "u" + strconv.FormatUint(p.UserID, 10), Tenant: p.TenantID,
			// one who may read less of a book than another never gets the other's
			File: "preview/" + strconv.FormatUint(p.UserID, 10) + "/" + v.Stamp, Book: "e" + id, Refresh: memberRefresh,
			Open: func(context.Context) (io.ReadCloser, error) {
				raw, err := v.Write()
				return io.NopCloser(bytes.NewReader(raw)), err
			},
		}, nil
	})
}
