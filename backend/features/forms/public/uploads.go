package public

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/forms"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/files/kind"
	"github.com/gin-gonic/gin"
)

// File uploads (forge 45b-2). A visitor's file is kept in the tenant's file
// bucket as uploaded by the form's publisher, whose submission writes it,
// and marked for that form alone (records/files.Store.PutForForm), so
// form.submit takes it only for that form. A file comes with the
// submission (a multipart body, which works without JavaScript) or before
// it through POST /f/<token>/upload, which the page's script uses; either
// way the visitor is given a reference signed for this form, which a page
// sent again (after a problem) carries in place of the file.

// Accepted is what a file field takes when it lists nothing: documents and
// images, never a type a browser would run (HTML, SVG, scripts).
var Accepted = []string{"application/pdf", "image/png", "image/jpeg", "image/gif", "image/webp", "text/plain", "text/csv", ".docx", ".xlsx", ".pptx"}

// Takes tells whether a file named name whose content is of type t is one of
// Accepted, for other pages a stranger sends a file to (forge 60j-3).
func Takes(name, t string) bool { return accepts(forms.Field{}, name, t) }

// accepts tells whether a field takes a file of type t named name.
func accepts(f forms.Field, name, t string) bool {
	list := Accepted
	if f.Validation != nil && len(f.Validation.Accept) > 0 {
		list = f.Validation.Accept
	}
	ext := strings.ToLower(filepath.Ext(name))
	for _, a := range list {
		a = strings.ToLower(strings.TrimSpace(a))
		switch {
		case strings.HasPrefix(a, "."):
			if a == ext && kind.ByExtension[a] == t {
				return true
			}
		case strings.HasSuffix(a, "/*"):
			if strings.HasPrefix(t, strings.TrimSuffix(a, "*")) && t != "image/svg+xml" {
				return true
			}
		case a == t:
			return true
		}
	}
	return false
}

// acceptAttr is a field's accept attribute for the file input.
func acceptAttr(f forms.Field) string {
	list := Accepted
	if f.Validation != nil && len(f.Validation.Accept) > 0 {
		list = f.Validation.Accept
	}
	return strings.Join(list, ",")
}

// maxOf is the largest file a field takes.
func maxOf(f forms.Field, l Limits) int64 {
	if f.Validation != nil && f.Validation.MaxMB > 0 {
		if m := int64(f.Validation.MaxMB * (1 << 20)); m < l.MaxFile {
			return m
		}
	}
	return l.MaxFile
}

// errFile is a file a field refuses, with the visitor's message.
type errFile struct{ msg string }

func (e errFile) Error() string { return e.msg }

// keep stores one visitor's file for field f of p.
func keep(ctx context.Context, d Deps, l Limits, p published, f forms.Field, name string, r io.Reader) (records.FileRef, error) {
	name = strings.TrimSpace(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	if name == "" || name == "." || len(name) > 255 {
		return records.FileRef{}, errFile{"choose a file with a name"}
	}
	head := make([]byte, kind.Head)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return records.FileRef{}, err
	}
	head = head[:n]
	if n == 0 {
		return records.FileRef{}, errFile{"the file is empty"}
	}
	t := kind.Of(name, head)
	if !accepts(f, name, t) {
		return records.FileRef{}, errFile{"this kind of file is not taken here"}
	}
	ff, _ := d.Records.Files.(forms.FormFiles)
	if ff == nil {
		return records.FileRef{}, errFile{"files cannot be attached here"}
	}
	var publisher string
	_ = json.Unmarshal(p.form["publishedBy"], &publisher)
	pub, _ := strconv.ParseUint(publisher, 10, 64)
	if pub == 0 {
		return records.FileRef{}, errFile{"this form cannot take files right now"}
	}
	max := maxOf(f, l)
	ref, err := ff.PutForForm(ctx, p.tenant, pub, p.def.ID, name, t, io.MultiReader(bytes.NewReader(head), r), max)
	if errors.Is(err, data.ErrTooLarge) {
		return ref, errFile{fmt.Sprintf("the file is larger than %s", sizeText(max))}
	}
	return ref, err
}

func sizeText(n int64) string {
	switch {
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', -1, 64) + " MB"
	case n >= 1<<10:
		return strconv.FormatInt(n>>10, 10) + " KB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

// signRef is a file reference signed for one form: "<json b64>.<mac>".
func signRef(k []byte, form string, ref records.FileRef) string {
	b, _ := json.Marshal(ref)
	body := base64.RawURLEncoding.EncodeToString(b)
	return body + "." + mac(k, form, "file|"+body)
}

// readRef reads a reference signRef made for this form.
func readRef(k []byte, form, s string) (records.FileRef, bool) {
	body, sig, ok := strings.Cut(s, ".")
	if !ok || !hmac.Equal([]byte(mac(k, form, "file|"+body)), []byte(sig)) {
		return records.FileRef{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(body)
	var ref records.FileRef
	if err != nil || json.Unmarshal(b, &ref) != nil || ref.ID == "" {
		return records.FileRef{}, false
	}
	return ref, true
}

// files reads the submission's file fields: a part with a file is kept, a
// signed reference is taken as it is; refs are the signed references to
// draw again, problems the files refused.
func (s *Server) files(ctx context.Context, d Deps, l Limits, p published, form *multipart.Form, values map[string][]string) (answers map[string]json.RawMessage, refs map[string]string, probs []forms.Problem, err error) {
	answers, refs = map[string]json.RawMessage{}, map[string]string{}
	k, err := key(ctx, d, p.tenant)
	if err != nil {
		return nil, nil, nil, err
	}
	kept := 0
	for _, f := range p.def.Fields {
		if f.Kind != forms.KindFile {
			continue
		}
		var ref records.FileRef
		got := false
		if form != nil && len(form.File[f.ID]) > 0 && form.File[f.ID][0].Filename != "" {
			if kept >= l.MaxFiles {
				probs = append(probs, forms.Problem{Path: "answers." + f.ID, Code: "invalid_answer", Message: fmt.Sprintf("%s: at most %d files may be sent at once", label(f), l.MaxFiles)})
				continue
			}
			fh := form.File[f.ID][0]
			r, err := fh.Open()
			if err != nil {
				return nil, nil, nil, err
			}
			ref, err = keep(ctx, d, l, p, f, fh.Filename, r)
			r.Close()
			var bad errFile
			if errors.As(err, &bad) {
				probs = append(probs, forms.Problem{Path: "answers." + f.ID, Code: "invalid_answer", Message: label(f) + ": " + bad.msg})
				continue
			}
			if err != nil {
				return nil, nil, nil, err
			}
			kept++
			got = true
		} else if vs := values[f.ID]; len(vs) > 0 && vs[0] != "" {
			ref, got = readRef(k, p.def.ID, vs[0])
		}
		if got {
			answers[f.ID], _ = json.Marshal(ref)
			refs[f.ID] = signRef(k, p.def.ID, ref)
		}
	}
	return answers, refs, probs, nil
}

func label(f forms.Field) string {
	if f.Label != "" {
		return f.Label
	}
	return f.ID
}

// upload takes one file before the submission (the page's script):
// multipart fields "field", "_stamp" (the page's, not used up) and
// "file"; it answers {ref, name, size} or {error}.
func (s *Server) upload(c *gin.Context) {
	d := s.Deps()
	l := d.Limits.withDefaults()
	ctx := c.Request.Context()
	p, ok := find(ctx, d, c.Param("token"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "This form does not exist or is not taking answers."})
		return
	}
	c.Header("Cache-Control", "no-store")
	now := s.now(d)
	if allowed, err := s.allow(ctx, d, l, p, "upload."+p.def.ID+"."+visitorOf(c, p.tenant), l.PerVisitor*4, now); err != nil {
		log.Error(ctx, err, "forms: rate limits unavailable")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Files cannot be taken right now."})
		return
	} else if !allowed {
		c.Header("Retry-After", "60")
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Too many files. Please wait a minute and try again."})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, l.MaxFile+64<<10)
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": fmt.Sprintf("The file is larger than %s.", sizeText(l.MaxFile))})
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	if !s.validStamp(ctx, d, p, c.Request.PostFormValue(StampField), now, l) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Reload the page and attach the file again."})
		return
	}
	id := c.Request.PostFormValue("field")
	var field *forms.Field
	for i, f := range p.def.Fields {
		if f.ID == id && f.Kind == forms.KindFile {
			field = &p.def.Fields[i]
		}
	}
	fhs := c.Request.MultipartForm.File["file"]
	if field == nil || len(fhs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Choose a file to attach."})
		return
	}
	r, err := fhs[0].Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The file could not be read."})
		return
	}
	defer r.Close()
	ref, err := keep(ctx, d, l, p, *field, fhs[0].Filename, r)
	var bad errFile
	if errors.As(err, &bad) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": label(*field) + ": " + bad.msg})
		return
	}
	if err != nil {
		log.Error(ctx, err, "forms: cannot keep a visitor's file")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Files cannot be taken right now."})
		return
	}
	k, err := key(ctx, d, p.tenant)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Files cannot be taken right now."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ref": signRef(k, p.def.ID, ref), "name": ref.Name, "size": ref.Size, "sizeText": sizeText(ref.Size)})
}

// validStamp checks a page's stamp without using it up: signed for this
// form and not older than MaxAge.
func (s *Server) validStamp(ctx context.Context, d Deps, p published, raw string, now time.Time, l Limits) bool {
	st, ok := readStamp(ctx, d, p, raw)
	if !ok {
		return false
	}
	age := now.Sub(st.at)
	return age >= -time.Minute && age <= l.MaxAge
}
