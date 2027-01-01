// Package share serves reading links at /b/<token> (forge 81n-4): a book, or
// some of its chapters, that its author sent to one person, or to anybody
// (forge 81n-5), to read in a browser with no account, app or file to open. Whoever has the link may
// read, and the link gives nothing but its own copy of the book: nobody
// comes into the author's tenant by it. The pages are the EPUB reader's
// (features/reader), whose settings and place are kept for the link of one
// person, so a phone that forgets its cookies loses nothing, and in the
// browser's own cookies for a link for anybody, so that its readers do not
// move each other.
package share

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/reader"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/records/files/kind"
)

var log = logging.In("manuscript").Tags("share")

const readCommand = "manuscript.link.read"

// Deps are what the pages read and write through.
type Deps struct {
	Records data.Deps
	Files   recordsfiles.Files
	Now     func() time.Time // the clock; time.Now when nil
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC()
	}
	return time.Now().UTC()
}

// Register adds the pages to router, outside /api/v1: no session.
func Register(router gin.IRouter, deps func() Deps, books *reader.Server) {
	const link = story.LinkPath + ":token"
	visit := func(c *gin.Context) (reader.Visit, error) {
		v, _, err := find(c, deps())
		return v, err
	}
	router.GET(link, books.Welcome(func(c *gin.Context) (reader.Visit, reader.Welcome, error) { return find(c, deps()) }))
	router.GET(link+"/file", func(c *gin.Context) { download(c, deps(), books) })
	books.Mount(router.Group(link+"/read"), visit)
}

// TenantOfToken is the tenant a token names, or false for one that is no
// reading link's: b<tenant>_ and 43 characters of base64url.
func TenantOfToken(token string) (uint64, bool) {
	t, r, ok := strings.Cut(token, "_")
	if !ok || len(t) < 2 || t[0] != 'b' || len(r) != 43 {
		return 0, false
	}
	if _, err := base64.RawURLEncoding.DecodeString(r); err != nil {
		return 0, false
	}
	id, err := strconv.ParseUint(t[1:], 10, 64)
	return id, err == nil && id != 0
}

// gone is all that is said of a link that is wrong or was taken back.
var gone = reader.Refusal{Status: http.StatusNotFound, Message: "There is no book at this link. It may have been taken back, or a part of the address is missing. Ask whoever sent it to you."}

type link struct {
	ID       string          `json:"_id"`
	Token    string          `json:"token"`
	To       string          `json:"to"`
	From     string          `json:"from"`
	Title    string          `json:"title"`
	File     records.FileRef `json:"file"`
	Download bool            `json:"download"`
	Ended    bool            `json:"ended"`
	OpenedAt time.Time       `json:"openedAt"`
	Percent  int             `json:"percent"`
	Many     bool            `json:"many"`
	Chapters []string        `json:"chapters"`
}

// read finds the link a token names, as the app's service.
func read(ctx context.Context, d Deps, token string) (uint64, link, error) {
	tenant, ok := TenantOfToken(token)
	if !ok || authz.HeldWhy(tenant, manuscript.AppID) != "" {
		return 0, link{}, gone
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, manuscript.AppID)}
	raw, _ := json.Marshal(token)
	res, err := data.Find(args, d.Records, data.Query{Entity: manuscript.EntityLink, Where: map[string]json.RawMessage{"token": raw}, Limit: 1})
	if err != nil {
		// a tenant with no such app, or none at all, is told as any other
		log.Debug(ctx, "a reading link was not looked up: %v", err)
		return 0, link{}, gone
	}
	if len(res.Records) == 0 {
		return 0, link{}, gone
	}
	var l link
	all, err := json.Marshal(res.Records[0])
	if err == nil {
		err = json.Unmarshal(all, &l)
	}
	if err != nil {
		return 0, link{}, err
	}
	if l.Ended || l.Token != token || l.File.ID == "" {
		return 0, link{}, gone
	}
	return tenant, l, nil
}

func find(c *gin.Context, d Deps) (reader.Visit, reader.Welcome, error) {
	token := c.Param("token")
	tenant, l, err := read(c.Request.Context(), d, token)
	if err != nil {
		return reader.Visit{}, reader.Welcome{}, err
	}
	who := l.From
	if who == "" {
		who = "Whoever sent it"
	}
	v := reader.Visit{
		Base: story.LinkPath + token + "/read", Reader: "l" + l.ID, Book: l.ID, Tenant: tenant, File: l.File.ID,
		Note: who + " can see how far you have read.",
		Open: func(ctx context.Context) (io.ReadCloser, error) {
			in, _, ok, err := d.Files.Open(ctx, tenant, l.File.ID)
			if err == nil && !ok {
				err = gone
			}
			return in, err
		},
		Moved: func(ctx context.Context, percent int) { moved(ctx, d, tenant, l, percent) },
	}
	if len(l.Chapters) > 0 {
		v.Last = "This is as far as it goes for now. When more is added, this same link has it."
	}
	if l.Many {
		v.Reader, v.Browser = "", reader.InBrowser(c, story.LinkPath+token, story.LinkPath)
		v.Note = "Your place is kept in this browser, in a cookie, and nobody sees how far you are."
		v.Moved = func(ctx context.Context, _ int) { opened(ctx, d, tenant, l) }
	}
	if l.Download {
		v.Download = story.LinkPath + token + "/file"
	}
	return v, reader.Welcome{Many: l.Many, From: l.From, To: l.To}, nil
}

// moved keeps how far the reader is for the author to see, when that
// changed or the last time is an hour old.
func moved(ctx context.Context, d Deps, tenant uint64, l link, percent int) {
	now := d.now()
	if percent == l.Percent && now.Sub(l.OpenedAt) < time.Hour || d.Records.Bus == nil {
		return
	}
	tell(ctx, d, tenant, l, percent, now, fmt.Sprintf("reading-%d", features.NewTSID()))
}

// opened keeps when a link for anybody was last read, once an hour however
// many read it at once: the hour is the command's id.
func opened(ctx context.Context, d Deps, tenant uint64, l link) {
	if now := d.now(); now.Sub(l.OpenedAt) >= time.Hour && d.Records.Bus != nil {
		tell(ctx, d, tenant, l, l.Percent, now, fmt.Sprintf("reading-%s-%d", l.ID, now.Unix()/3600))
	}
}

func tell(ctx context.Context, d Deps, tenant uint64, l link, percent int, now time.Time, id string) {
	args, _ := json.Marshal(map[string]any{"percent": percent, "at": now.Format(time.RFC3339)})
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, manuscript.AppID)}, ID: id, Type: readCommand, Target: l.ID, Args: args})
	if res.Common.Code >= 300 {
		log.Warn(ctx, "how far a reader is was not kept: %s", res.Common.Message)
	}
}

func download(c *gin.Context, d Deps, books *reader.Server) {
	tenant, l, err := read(c.Request.Context(), d, c.Param("token"))
	if err == nil && !l.Download {
		err = gone
	}
	if err != nil {
		books.Refuse(c, err)
		return
	}
	in, ref, ok, err := d.Files.Open(c.Request.Context(), tenant, l.File.ID)
	if err == nil && !ok {
		err = gone
	}
	if err != nil {
		books.Refuse(c, err)
		return
	}
	defer in.Close()
	c.DataFromReader(http.StatusOK, ref.Size, kind.EPUB, in, map[string]string{"Content-Disposition": mime.FormatMediaType("attachment", map[string]string{"filename": ref.Name}),
		"X-Content-Type-Options": "nosniff", "Cache-Control": "no-store", "X-Robots-Tag": "noindex", "Referrer-Policy": "no-referrer"})
}
