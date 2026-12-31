package public

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/forms"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"github.com/gin-gonic/gin"
)

// MemberFiles is where somebody signed in sends a file for a form they fill
// in inside the app (forge 60e-4).
const MemberFiles = "/api/v1/forms/files"

// MemberFile answers it: the file as form.submit takes it, for that form
// alone.
type MemberFile struct {
	rest.Status
	File *records.FileRef `json:"file,omitempty"`
}

// fillable reads a published form that p may fill in, as the forms service:
// a member any form of their tenant, a guest a public one.
func (s *Server) fillable(c *gin.Context, d Deps, args features.ServiceArgs, form string) (published, bool) {
	p := args.Principal
	if !live.ValidToken(form) || p.Kind != features.PrincipalUser || authz.HeldWhy(p.TenantID, "forms") != "" {
		return published{}, false
	}
	r, _, err := data.Get(features.ServiceArgs{Ctx: args.Ctx, Principal: features.ServicePrincipalFor(p.TenantID, "forms")}, d.Records, forms.EntityForm, form)
	if err != nil || r == nil {
		return published{}, false
	}
	var audience string
	_ = json.Unmarshal(r["audience"], &audience)
	var def forms.Definition
	if (audience != "public" && p.Guest) || len(r["published"]) == 0 || json.Unmarshal(r["published"], &def) != nil || def.Entity == "" {
		return published{}, false
	}
	return published{tenant: p.TenantID, form: r, def: def}, true
}

// memberUpload keeps a file for a question of a form: a multipart body with
// form, field and file. It is checked and kept as a visitor's is.
func (s *Server) memberUpload(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	args, d := rest.Args(c), s.Deps()
	l := d.Limits.withDefaults()
	ctx := args.Context()
	refuse := func(status int, code, msg string) {
		c.JSON(status, MemberFile{Status: rest.Status{Message: msg, ErrorCode: code}})
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, l.MaxFile+64<<10)
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		var large *http.MaxBytesError
		if !errors.As(err, &large) {
			refuse(http.StatusBadRequest, "bad_request", "Choose a file to attach")
			return
		}
		refuse(http.StatusRequestEntityTooLarge, "file_too_large", fmt.Sprintf("The file is larger than %s", sizeText(l.MaxFile)))
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	p, ok := s.fillable(c, d, args, c.Request.PostFormValue("form"))
	if !ok {
		refuse(http.StatusNotFound, "form_not_found", "There is no such form, or it takes no answers")
		return
	}
	if allowed, err := s.allow(ctx, d, l, p, "upload."+p.def.ID+".u"+strconv.FormatUint(args.Principal.UserID, 10), l.PerVisitor*4, s.now(d)); err != nil {
		log.Error(ctx, err, "forms: rate limits unavailable")
		refuse(http.StatusServiceUnavailable, "files_unavailable", "Files cannot be taken right now")
		return
	} else if !allowed {
		c.Header("Retry-After", "60")
		refuse(http.StatusTooManyRequests, "too_many_files", "Too many files. Wait a minute and try again")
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
		refuse(http.StatusBadRequest, "bad_request", "Choose a file to attach")
		return
	}
	r, err := fhs[0].Open()
	if err != nil {
		refuse(http.StatusBadRequest, "bad_request", "The file could not be read")
		return
	}
	defer r.Close()
	ref, err := keep(ctx, d, l, p, *field, fhs[0].Filename, r)
	var bad errFile
	switch {
	case errors.As(err, &bad):
		refuse(http.StatusUnprocessableEntity, "file_refused", strings.ToUpper(bad.msg[:1])+bad.msg[1:]) // it stands under its question
	case trial.Refused(err):
		res := args.Fail(http.StatusConflict, err)
		c.JSON(int(res.Code), MemberFile{Status: rest.StatusFrom(*res)})
	case err != nil:
		log.Error(ctx, err, "forms: cannot keep a member's file")
		refuse(http.StatusServiceUnavailable, "files_unavailable", "Files cannot be taken right now")
	default:
		c.JSON(http.StatusOK, MemberFile{File: &ref})
	}
}
