package supportchat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	formspublic "github.com/SgtFlame/foundation/backend/features/forms/public"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/files/kind"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// Files, ending and rating (forge 60j-3). A visitor's file comes with a
// message and is kept as the Support app's, for the entry the message
// becomes; one whose message is not taken is deleted again.

// file is what a visitor is told of one.
type file struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func filesOf(refs []records.FileRef) []file {
	var out []file
	for _, r := range refs {
		out = append(out, file{ID: r.ID, Name: r.Name, Size: r.Size})
	}
	return out
}

// message reads what the window sends: JSON, or a form with the JSON in
// "message" and files beside it.
func (s *Server) message(c *gin.Context, l Limits) (m said, files []*multipart.FileHeader, ok bool) {
	kind, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if kind != "multipart/form-data" {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		return m, nil, json.NewDecoder(c.Request.Body).Decode(&m) == nil
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, int64(l.Files)*l.File+128<<10)
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		return m, nil, false
	}
	return m, c.Request.MultipartForm.File["file"], json.Unmarshal([]byte(c.Request.PostFormValue("message")), &m) == nil
}

type refusal string

func (r refusal) Error() string { return string(r) }

// keep stores a visitor's files; what was stored before one is refused is
// deleted again.
func keep(ctx context.Context, d Deps, ch chat, l Limits, files []*multipart.FileHeader) (refs []records.FileRef, err error) {
	defer func() {
		if err != nil {
			drop(ctx, d, ch, refs)
			refs = nil
		}
	}()
	if len(files) > l.Files {
		return nil, refusal(fmt.Sprintf("send at most %d files at once", l.Files))
	}
	for _, fh := range files {
		name := strings.TrimSpace(filepath.Base(strings.ReplaceAll(fh.Filename, "\\", "/")))
		if name == "" || name == "." || len(name) > 255 {
			return refs, refusal("choose a file with a name")
		}
		if fh.Size > l.File {
			return refs, refusal(fmt.Sprintf("the file %s is larger than %d MB", name, l.File>>20))
		}
		ref, err := keepOne(ctx, d, ch, name, fh)
		if err != nil {
			return refs, err
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

func keepOne(ctx context.Context, d Deps, ch chat, name string, fh *multipart.FileHeader) (records.FileRef, error) {
	r, err := fh.Open()
	if err != nil {
		return records.FileRef{}, err
	}
	defer r.Close()
	head := make([]byte, kind.Head)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return records.FileRef{}, err
	}
	if n == 0 {
		return records.FileRef{}, refusal("the file " + name + " is empty")
	}
	t := kind.Of(name, head[:n])
	if !formspublic.Takes(name, t) {
		return records.FileRef{}, refusal("the file " + name + " is not a kind of file taken here: send a picture, a PDF, a text or an Office document")
	}
	return data.Upload(as(ctx, ch.tenant), d.Records, entityEntry, name, t, io.MultiReader(bytes.NewReader(head[:n]), r))
}

func drop(ctx context.Context, d Deps, ch chat, refs []records.FileRef) {
	if len(refs) == 0 {
		return
	}
	var ids []string
	for _, r := range refs {
		ids = append(ids, r.ID)
	}
	ctx = context.WithoutCancel(ctx)
	if _, err := data.DropKept(as(ctx, ch.tenant), d.Records, entityEntry, "none", ids); err != nil {
		log.Error(ctx, err, "cannot delete a visitor's files that no message holds")
	}
}

// mine is the visitor a request is from, with their conversations; it has
// answered when there is none.
func (s *Server) mine(c *gin.Context, d Deps) (ch chat, visit string, had []ticket, ok bool) {
	if rest.FromElsewhere(c.Request) {
		fail(c, http.StatusForbidden, "not_the_window", "this is for the chat's own window")
		return ch, "", nil, false
	}
	if ch, ok = s.find(c, d); !ok {
		fail(c, http.StatusGone, "ended", "this chat has ended")
		return ch, "", nil, false
	}
	key := c.GetHeader(KeyHeader)
	if !visitorKey.MatchString(key) {
		fail(c, http.StatusBadRequest, "bad_request", "this window has no key")
		return ch, "", nil, false
	}
	l := d.Limits.withDefaults()
	if !s.allow(c, d, ch, "here."+visitorOf(c, ch.tenant), l.Heres/60, l.Heres) {
		return ch, "", nil, false
	}
	visit = visitOf(ch, key)
	had, err := conversations(c.Request.Context(), d, ch, visit)
	if err != nil {
		s.trouble(c, err, "a visitor's conversations could not be read")
		return ch, "", nil, false
	}
	if len(had) == 0 || had[len(had)-1].Spam {
		fail(c, http.StatusConflict, "not_started", "write a message first")
		return ch, "", nil, false
	}
	return ch, visit, had, true
}

// file gives a file of a message the visitor may read, as a download.
func (s *Server) file(c *gin.Context) {
	d := s.Deps()
	ctx := c.Request.Context()
	ch, visit, had, ok := s.mine(c, d)
	if !ok {
		return
	}
	none := func() { fail(c, http.StatusNotFound, "not_found", "there is no such file") }
	id, name := c.Param("entry"), c.Param("file")
	if !recordID.MatchString(id) || !recordID.MatchString(name) {
		none()
		return
	}
	args := as(ctx, ch.tenant)
	r, _, err := data.Get(args, d.Records, entityEntry, id)
	if err != nil {
		s.trouble(c, err, "a message could not be read")
		return
	}
	var e entry
	if r == nil || !into(r, &e) || !slices.ContainsFunc(view(had, []entry{e}, visit, func(string) string { return "" }), func(m message) bool { return m.ID == id }) {
		none()
		return
	}
	ref, body, problem, err := data.OpenHeld(args, d.Records, data.HeldBy{Entity: entityEntry, Record: id, Field: "files"}, name)
	if err != nil {
		s.trouble(c, err, "a file could not be read")
		return
	}
	if problem != "" {
		none()
		return
	}
	defer body.Close()
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": ref.Name}))
	c.Header("Content-Type", "application/octet-stream")
	if ref.Size > 0 {
		c.Header("Content-Length", strconv.FormatInt(ref.Size, 10))
	}
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, body)
}

// end solves the visitor's conversation, as they ask.
func (s *Server) end(c *gin.Context) {
	d := s.Deps()
	ch, _, had, ok := s.mine(c, d)
	if !ok {
		return
	}
	if r := send(c.Request.Context(), d, ch, "ticket.visitor", had[len(had)-1].ID, map[string]any{"done": true}); r.Common.Code >= 300 {
		s.trouble(c, errors.New(r.Common.Message), "a visitor's conversation could not be ended")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// asked reports whether a visitor is asked how a conversation went: it is
// solved, somebody answered it, and the desk asks (supSurvey).
func (t ticket) asked(asks bool) bool {
	return asks && !t.Spam && t.MergedInto == "" && t.Answered != "" && (t.Status == "solved" || t.Status == "closed")
}

// rate takes how it went.
func (s *Server) rate(c *gin.Context) {
	d := s.Deps()
	ctx := c.Request.Context()
	ch, _, had, ok := s.mine(c, d)
	if !ok {
		return
	}
	var m struct {
		Score   string `json:"score"`
		Comment string `json:"comment"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if json.NewDecoder(c.Request.Body).Decode(&m) != nil || m.Score != "good" && m.Score != "bad" || len([]rune(m.Comment)) > 2000 {
		fail(c, http.StatusBadRequest, "bad_request", "say good or bad, and at most 2000 characters")
		return
	}
	last := had[len(had)-1]
	if !last.asked(asks(ctx, d, ch)) {
		fail(c, http.StatusConflict, "not_asked", "there is nothing to rate just now")
		return
	}
	if r := send(ctx, d, ch, "ticket.rated", last.ID, map[string]any{"score": m.Score, "comment": m.Comment}); r.Common.Code >= 300 {
		s.trouble(c, errors.New(r.Common.Message), "a visitor's rating was refused")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// asks reports whether the desk asks how it went at all.
func asks(ctx context.Context, d Deps, ch chat) bool {
	r, _, err := data.Get(as(ctx, ch.tenant), d.Records, "supSurvey", "survey")
	var on struct {
		Active bool `json:"active"`
	}
	return err == nil && r != nil && into(r, &on) && on.Active
}
