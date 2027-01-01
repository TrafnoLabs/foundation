package programs

import (
	"context"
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

// Notes is where a connected program keeps what it learned and wrote: entries
// under one of the person's own Chronicles, and files in one Library. As with
// Work, nothing is asked for what it makes and changes there itself.
type Notes struct {
	TenantID  uint64 `json:"tenantId,string"`
	Chronicle uint64 `json:"chronicle,string"` // the entry its own go under
	Library   uint64 `json:"library,string"`   // the Volume's id
}

// ParseNotes reads ConnectedProgram.Notes as ParseWork does Work.
func ParseNotes(raw string) *Notes {
	var n Notes
	if raw == "" || json.Unmarshal([]byte(raw), &n) != nil || n.TenantID == 0 || n.Chronicle == 0 || n.Library == 0 {
		return nil
	}
	return &n
}

// work sets where a connection keeps its own work.
func (s server) work(c *gin.Context) {
	var req struct {
		ID   uint64 `json:"id,string"`
		Work *Work  `json:"work"` // null is nowhere
	}
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	if req.Work == nil {
		s.place(c, args.Principal.UserID, req.ID, 0, nil, s.deps().Programs.SetWork)
		return
	}
	if !projectID.MatchString(req.Work.Project) {
		refuse(c, http.StatusBadRequest, "bad_project", "Choose a project in Tasks.")
		return
	}
	s.place(c, args.Principal.UserID, req.ID, req.Work.TenantID, req.Work, s.deps().Programs.SetWork)
}

// notes sets where a connection keeps its notes.
func (s server) notes(c *gin.Context) {
	var req struct {
		ID    uint64 `json:"id,string"`
		Notes *Notes `json:"notes"` // null is nowhere
	}
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	if req.Notes == nil {
		s.place(c, args.Principal.UserID, req.ID, 0, nil, s.deps().Programs.SetNotes)
		return
	}
	if req.Notes.Chronicle == 0 || req.Notes.Library == 0 {
		refuse(c, http.StatusBadRequest, "bad_place", "Choose a Chronicle and a Library.")
		return
	}
	s.place(c, args.Principal.UserID, req.ID, req.Notes.TenantID, req.Notes, s.deps().Programs.SetNotes)
}

// place sets where a connection writes without asking, nil for nowhere.
// Letting it is for somebody who just proved who they are, where they have a
// second step, since nothing is asked afterwards; stopping it never waits for
// that. Whether the person may write there is asked of them at each change, as
// always.
func (s server) place(c *gin.Context, user, id, tenant uint64, where any, set func(ctx context.Context, user, id uint64, raw string) (bool, error)) {
	d, ctx := s.deps(), c.Request.Context()
	raw := ""
	if where != nil {
		tenants, err := d.tenants(ctx, user)
		if err != nil {
			s.failed(c, err)
			return
		}
		if at := strconv.FormatUint(tenant, 10); !slices.ContainsFunc(tenants, func(t tenantDTO) bool { return t.ID == at }) {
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
		b, err := json.Marshal(where)
		if err != nil {
			s.failed(c, err)
			return
		}
		raw = string(b)
	}
	done, err := set(ctx, user, id, raw)
	if err != nil {
		s.failed(c, err)
		return
	}
	if !done {
		refuse(c, http.StatusNotFound, "program_not_found", "That program is not connected any more, or may only look.")
		return
	}
	log.With("userId", user, "programId", id, "allowed", raw != "").Info(ctx, "where a program writes without asking was changed")
	c.JSON(http.StatusOK, rest.Status{})
}
