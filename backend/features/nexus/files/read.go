package files

import (
	"cmp"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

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

// RegisterReader adds the pages of the EPUB files in messages, and of the
// books shared in channels (forge 81n-2). Whoever may open the message's
// file, or reads the shared book's card, may read it, asked again for every
// page.
func RegisterReader(router gin.IRouter, deps func() Deps, s Sessions, books *reader.Server) {
	const book = ":tenant/:message/:file"
	type finder func(c *gin.Context, d Deps, p features.Principal, path, refresh string) (reader.Visit, error)
	guest := func(f finder) reader.Find {
		return func(c *gin.Context) (reader.Visit, error) {
			p, err := s.guestOf(c)
			if err != nil {
				return reader.Visit{}, unread(err, guestRefresh)
			}
			return f(c, deps(), p, GuestReadPath, guestRefresh)
		}
	}
	member := func(f finder) reader.Find {
		return func(c *gin.Context) (reader.Visit, error) {
			if rest.Args(c).Principal.UserID == 0 {
				return reader.Visit{}, unread(refusal{status: http.StatusUnauthorized, message: "Sign in to read this book."}, memberRefresh)
			}
			p, failed := s.memberOf(c)
			if failed != nil {
				return reader.Visit{}, reader.Refusal{Status: int(failed.Code), Message: failed.Message}
			}
			return f(c, deps(), p, MemberReadPath, memberRefresh)
		}
	}
	const shared = ":tenant/book/:book"
	for path, as := range map[string]func(finder) reader.Find{GuestReadPath: guest, MemberReadPath: member} {
		books.Mount(router.Group(path+book), as(visit))
		books.Mount(router.Group(path+shared), as(visitBook))
		router.GET(path+shared+"/file", func(c *gin.Context) { downloadBook(c, deps(), books, as(visitBook)) })
	}
}

// visitBook is a request for a book shared in a channel.
func visitBook(c *gin.Context, d Deps, p features.Principal, path, refresh string) (reader.Visit, error) {
	id := c.Param("book")
	b, err := d.OpenBook(c.Request.Context(), p, id)
	if err != nil {
		return reader.Visit{}, unread(err, refresh)
	}
	v := reader.Visit{
		Base:   path + c.Param("tenant") + "/book/" + id,
		Reader: "u" + strconv.FormatUint(p.UserID, 10), Tenant: p.TenantID, File: b.File, Book: id, Adult: b.Adult, Refresh: refresh,
		Open: func(ctx context.Context) (io.ReadCloser, error) {
			content, err := d.openCopy(ctx, p.TenantID, b)
			if err != nil {
				err = unread(err, refresh)
			}
			return content, err
		},
		Opened: func(ctx context.Context, part int) { d.noteOpened(ctx, p, id, b, part) },
		Quote: func(ctx context.Context, q reader.Quoted) error {
			err := d.quoteBook(ctx, p, id, b, bookPassage{Part: q.Part, Page: q.Page, Block: q.Block, Text: q.Text, Words: q.Words})
			var r refusal
			if errors.As(err, &r) {
				return reader.Refusal{Status: r.status, Message: r.message}
			}
			return err
		},
	}
	if b.User != v.Reader[1:] {
		v.Note = "Its author sees how many people opened each chapter, and not who."
	}
	if b.Download {
		v.Download = v.Base + "/file"
	}
	return v, nil
}

// downloadBook gives the file itself, when its author lets readers have it.
func downloadBook(c *gin.Context, d Deps, books *reader.Server, find reader.Find) {
	v, err := find(c)
	if err == nil && v.Download == "" {
		err = reader.Refusal{Status: http.StatusForbidden, Message: "The author has this book read here only."}
	}
	var b Book
	if err == nil {
		b, _, err = d.SharedBook(c.Request.Context(), v.Tenant, v.Book)
	}
	if err != nil {
		books.Refuse(c, err)
		return
	}
	content, err := v.Open(c.Request.Context())
	if err != nil {
		books.Refuse(c, err)
		return
	}
	defer content.Close()
	c.Header("Content-Type", kind.EPUB)
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": bookFile(b.Title)}))
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, content)
}

// bookFile is a file's name for a title, in letters every system takes.
func bookFile(title string) string {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`\/:*?"<>|`, r) {
			return -1
		}
		return r
	}, title))
	if r := []rune(name); len(r) > 80 {
		name = strings.TrimSpace(string(r[:80]))
	}
	return cmp.Or(name, "Book") + ".epub"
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
		if r.code == "book_not_ready" {
			break
		}
		return reader.Refusal{Status: r.status, Message: "This book is not here any more, or it is not shared with you."}
	}
	return reader.Refusal{Status: r.status, Message: r.message}
}
