package files

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/rest/recordhandlers"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Where the files are, for a guest's session and a member's; both name the
// tenant, since a message in a global space keeps its files there; a member's own
// may be written own.
const (
	GuestPath  = "/api/v1/guest/files/"
	MemberPath = "/api/v1/nexus/files/"
)

// Sessions tell who asks.
type Sessions struct {
	// Guest is the guest session of a request.
	Guest func(*http.Request) (features.Principal, error)
	// Member is what a member's request naming a tenant runs as
	// (liveservice.MemberArgs).
	Member func(args features.ServiceArgs, tenant string) (features.ServiceArgs, *features.ServiceResponse)
}

// Response is an upload's answer.
type Response struct {
	rest.Status
	File *records.FileRef `json:"file,omitempty"`
}

// guestOf is the guest a request naming a tenant is, or why it is nobody.
func (s Sessions) guestOf(c *gin.Context) (features.Principal, error) {
	tenant, err := strconv.ParseUint(c.Param("tenant"), 10, 64)
	g, authErr := s.Guest(c.Request)
	if authErr != nil || g.UserID == 0 {
		return g, refusal{status: http.StatusUnauthorized, code: "unauthenticated", message: "Sign in first"}
	}
	p := authz.MarkGuest(c.Request.Context(), features.Principal{Kind: features.PrincipalUser, UserID: g.UserID, TenantID: tenant})
	if err != nil || tenant == 0 || !p.Guest {
		return features.Principal{}, errNoFile
	}
	return p, nil
}

// memberOf is what a member's request naming a tenant runs as.
func (s Sessions) memberOf(c *gin.Context) (features.Principal, *features.ServiceResponse) {
	args, failed := s.Member(rest.Args(c), c.Param("tenant"))
	if failed == nil && c.Param("tenant") != "own" && strconv.FormatUint(args.Principal.TenantID, 10) != c.Param("tenant") {
		failed = args.Fail(http.StatusNotFound, refused(errNoChannel))
	}
	return args.Principal, failed
}

// Groups are the routes under guest, for guests, and under member, for
// signed-in members, each path followed by :tenant: a request that gets past
// them runs as Principal. The library's pictures use them too (forge 170j-11).
func (s Sessions) Groups(router gin.IRouter, guest, member string) []*gin.RouterGroup {
	return []*gin.RouterGroup{
		router.Group(guest, func(c *gin.Context) {
			p, err := s.guestOf(c)
			var r refusal
			if errors.As(err, &r) {
				c.AbortWithStatusJSON(r.status, Response{Status: rest.Status{Message: r.message, ErrorCode: r.code}})
				return
			}
			c.Set(principalKey, p)
		}),
		router.Group(member, rest.RequireUser(), func(c *gin.Context) {
			p, failed := s.memberOf(c)
			if failed != nil {
				c.AbortWithStatusJSON(int(failed.Code), Response{Status: rest.StatusFrom(*failed)})
				return
			}
			c.Set(principalKey, p)
		}),
	}
}

// Register adds the routes: POST …/<tenant>/upload (multipart: channel,
// file) and GET …/<tenant>/<message>/<file>.
func Register(router gin.IRouter, deps func() Deps, s Sessions) {
	for _, g := range s.Groups(router, GuestPath, MemberPath) {
		g.POST(":tenant/upload", func(c *gin.Context) { upload(c, deps()) })
		g.GET(":tenant/:message/:file", func(c *gin.Context) { open(c, deps()) })
	}
}

const principalKey = "nexus.files.principal"

// Principal is who a request past Groups runs as.
func Principal(c *gin.Context) features.Principal { return principal(c) }

func principal(c *gin.Context) features.Principal {
	p, _ := c.Get(principalKey)
	out, _ := p.(features.Principal)
	return out
}

func refused(r refusal) error { return log.Code(r.code).Public(r.message).New(r.message) }

// answer writes a refusal as it is and logs a failure.
func answer(c *gin.Context, err error) {
	args := features.ServiceArgs{Ctx: c.Request.Context(), Principal: principal(c)}
	var r refusal
	if !errors.As(err, &r) {
		c.JSON(http.StatusInternalServerError, Response{Status: rest.StatusFrom(*args.Fail(http.StatusInternalServerError, log.Wrap(err)))})
		return
	}
	if r.retry > 0 {
		c.Header("Retry-After", strconv.Itoa(int(r.retry.Seconds())+1))
	}
	c.JSON(r.status, Response{Status: rest.StatusFrom(*args.Fail(uint16(r.status), refused(r)))})
}

func upload(c *gin.Context, d Deps) {
	c.Header("Cache-Control", "no-store")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, MaxFile+64<<10)
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		var over *http.MaxBytesError
		if errors.As(err, &over) {
			answer(c, refusal{status: 413, code: "file_too_large", message: "The file is larger than " + sizeText(MaxFile) + "."})
			return
		}
		answer(c, refusal{status: 400, code: "bad_request", message: "Send the file under file, as multipart/form-data."})
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	parts := c.Request.MultipartForm.File["file"]
	if len(parts) != 1 {
		answer(c, refusal{status: 400, code: "bad_request", message: "Send one file under file."})
		return
	}
	f, err := parts[0].Open()
	if err != nil {
		answer(c, err)
		return
	}
	defer f.Close()
	ref, err := d.Upload(c.Request.Context(), principal(c), c.Request.PostFormValue("channel"), parts[0].Filename, parts[0].Size, f)
	if err != nil {
		answer(c, err)
		return
	}
	c.JSON(http.StatusOK, Response{File: &ref})
}

func open(c *gin.Context, d Deps) {
	content, ref, err := d.Open(c.Request.Context(), principal(c), c.Param("message"), c.Param("file"))
	if err != nil {
		c.Header("Cache-Control", "no-store")
		answer(c, err)
		return
	}
	defer content.Close()
	// kept by this browser alone, and asked for again, so a removed
	// message's file is gone at once
	c.Header("Cache-Control", "private, no-cache")
	recordhandlers.Serve(c, ref, content)
}
