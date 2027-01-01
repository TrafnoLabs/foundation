package programs

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// Work is where a connected program keeps its own work without its person
// saying yes to each change: one project of the Tasks app. Every other change
// it makes is still approved one by one. Only the person sets it, signed in to
// Axiom; no program can.
type Work struct {
	TenantID uint64 `json:"tenantId,string"`
	Project  string `json:"project"` // a tasksProject's id
}

var projectID = regexp.MustCompile(`^[0-9A-Za-z_-]{1,128}$`)

// ParseWork reads ConnectedProgram.Work; nil is nowhere, as is what cannot be
// read.
func ParseWork(raw string) *Work {
	var w Work
	if raw == "" || json.Unmarshal([]byte(raw), &w) != nil || w.TenantID == 0 || !projectID.MatchString(w.Project) {
		return nil
	}
	return &w
}

// work sets where a connection keeps its own work. Letting it is for somebody
// who just proved who they are, where they have a second step, since nothing
// is asked afterwards; stopping it never waits for that. Whether the person
// may change the project is asked of them at each change, as always.
func (s server) work(c *gin.Context) {
	var req struct {
		ID   uint64 `json:"id,string"`
		Work *Work  `json:"work"` // null is nowhere
	}
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	d, ctx, user := s.deps(), c.Request.Context(), args.Principal.UserID
	raw := ""
	if req.Work != nil {
		if !projectID.MatchString(req.Work.Project) {
			refuse(c, http.StatusBadRequest, "bad_project", "Choose a project in Tasks.")
			return
		}
		tenants, err := d.tenants(ctx, user)
		if err != nil {
			s.failed(c, err)
			return
		}
		if at := strconv.FormatUint(req.Work.TenantID, 10); !slices.ContainsFunc(tenants, func(t tenantDTO) bool { return t.ID == at }) {
			refuse(c, http.StatusForbidden, "tenant_not_for_programs", "This account cannot let a program work in that tenant.")
			return
		}
		sure, err := confirmed(c, d, user)
		if err != nil {
			s.failed(c, err)
			return
		}
		if !sure {
			refuse(c, http.StatusForbidden, "confirm_needed", "Confirm that it is you first")
			return
		}
		b, err := json.Marshal(req.Work)
		if err != nil {
			s.failed(c, err)
			return
		}
		raw = string(b)
	}
	done, err := d.Programs.SetWork(ctx, user, req.ID, raw)
	if err != nil {
		s.failed(c, err)
		return
	}
	if !done {
		refuse(c, http.StatusNotFound, "program_not_found", "That program is not connected any more, or may only look.")
		return
	}
	log.With("userId", user, "programId", req.ID, "allowed", raw != "").Info(ctx, "where a program keeps its own work was changed")
	c.JSON(http.StatusOK, rest.Status{})
}
