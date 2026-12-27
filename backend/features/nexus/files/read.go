package files

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/reader"
	"github.com/SgtFlame/foundation/backend/features/records/files/kind"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Where a book in a message is read (forge 81n-1), under the paths the
// sessions' cookies are sent to.
const (
	GuestReadPath  = "/api/v1/guest/read/"
	MemberReadPath = "/api/v1/nexus/read/"
)

const (
	guestRefresh  = "/api/v1/guest/refresh"
	memberRefresh = "/api/v1/identity/refresh"
)

// RegisterReader adds the pages of the EPUB files in messages. Whoever may
// open the message's file may read it, asked again for every page.
func RegisterReader(router gin.IRouter, deps func() Deps, s Sessions, books *reader.Server) {
	const book = ":tenant/:message/:file"
	books.Mount(router.Group(GuestReadPath+book), func(c *gin.Context) (reader.Visit, error) {
		p, err := s.guestOf(c)
		if err != nil {
			return reader.Visit{}, unread(err, guestRefresh)
		}
		return visit(c, deps(), p, GuestReadPath, guestRefresh)
	})
	books.Mount(router.Group(MemberReadPath+book), func(c *gin.Context) (reader.Visit, error) {
		if rest.Args(c).Principal.UserID == 0 {
			return reader.Visit{}, unread(refusal{status: http.StatusUnauthorized, message: "Sign in to read this book."}, memberRefresh)
		}
		p, failed := s.memberOf(c)
		if failed != nil {
			return reader.Visit{}, reader.Refusal{Status: int(failed.Code), Message: failed.Message}
		}
		return visit(c, deps(), p, MemberReadPath, memberRefresh)
	})
}

func visit(c *gin.Context, d Deps, p features.Principal, path, refresh string) (reader.Visit, error) {
	ref, err := d.may(c.Request.Context(), p, c.Param("message"), c.Param("file"))
	if err != nil {
		return reader.Visit{}, unread(err, refresh)
	}
	if ref.ContentType != kind.EPUB {
		return reader.Visit{}, unread(errNoFile, refresh)
	}
	return reader.Visit{
		Base:   path + c.Param("tenant") + "/" + c.Param("message") + "/" + c.Param("file"),
		Reader: "u" + strconv.FormatUint(p.UserID, 10), Tenant: p.TenantID, File: ref.ID, Refresh: refresh,
		Open: func(ctx context.Context) (io.ReadCloser, error) {
			content, _, ok, err := d.Files.Open(ctx, p.TenantID, ref.ID)
			if err == nil && !ok {
				err = unread(errNoFile, refresh)
			}
			return content, err
		},
	}, nil
}

// unread is why a book is not shown, in the reader's words.
func unread(err error, refresh string) error {
	var r refusal
	if !errors.As(err, &r) {
		return err
	}
	switch r.status {
	case http.StatusUnauthorized:
		return reader.Refusal{Status: r.status, Message: "Sign in to read this book.", Refresh: refresh}
	case http.StatusNotFound:
		return reader.Refusal{Status: r.status, Message: "This book is not here any more, or it is not shared with you."}
	}
	return reader.Refusal{Status: r.status, Message: r.message}
}
