package ui

import (
	"maps"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Client is what the browser tells a session about itself (forge 87a-1):
// its form factor, from the window's width and pointer, and the time zone
// its reader sees times in (forge 83a-2), sent on ui.open and again by
// ui.client when one changes. Render functions read it with
// Render.Client, prefabs as client.<field> bindings and in = expressions;
// queries never see it.
type Client struct {
	FormFactor string `json:"formFactor,omitempty"` // phone, tablet or desktop
	Zone       string `json:"zone,omitempty"`       // an IANA time zone, such as America/Chicago
	// Workspace is the workspace the tab shows (forge 16e-3), read on
	// opening: the browser opens a session again when it changes. What the
	// page starts carries it (features.Meta.Workspace), always as one of
	// the person's own, and pages never read it.
	Workspace string `json:"workspace,omitempty"`
	// Away tells that nobody can see the page now: its tab is behind
	// another, or its window is hidden (forge 099-113). It is no view state,
	// since nothing is drawn differently for it: logic reads it with *Page
	// seen* and is told by *On seen* when the page is looked at again.
	Away bool `json:"away,omitempty"`
}

// The form factors a browser may send.
const (
	FormPhone   = "phone"
	FormTablet  = "tablet"
	FormDesktop = "desktop"
)

// clientState is the view state a session keeps its client under, so a
// change re-renders exactly what read it.
const clientState = "__client"

// Normal is the client with what is not known left out.
func (c Client) Normal() Client {
	switch c.FormFactor {
	case FormPhone, FormTablet, FormDesktop:
	default:
		c.FormFactor = ""
	}
	if _, err := time.LoadLocation(c.Zone); err != nil || c.Zone == "Local" {
		c.Zone = ""
	}
	if !live.ValidToken(c.Workspace) {
		c.Workspace = ""
	}
	return c
}

func (c Client) value() map[string]any {
	out := map[string]any{}
	if c.FormFactor != "" {
		out["formFactor"] = c.FormFactor
	}
	if c.Zone != "" {
		out["zone"] = c.Zone
	}
	return out
}

// Client reads what the browser said about itself at a dotted path
// (formFactor, zone); nil when it said nothing.
func (r *Render) Client(path string) any {
	if path == "" {
		return r.State(clientState)
	}
	return r.State(clientState + "." + path)
}

// FormFactor is the viewer's form factor, "" when the browser sent none
// (a desktop page then).
func (r *Render) FormFactor() string {
	v, _ := r.Client("formFactor").(string)
	return v
}

// FormFactor is the viewer's form factor, as a handler sees it.
func (h *Handle) FormFactor() string {
	v, _ := getPath(h.s.state, clientState+".formFactor").(string)
	return v
}

// Seen tells whether somebody can see the page (forge 099-113): true unless
// the browser said its tab or its window is hidden.
func (h *Handle) Seen() bool { return !h.s.away }

// SetClient takes what the browser says about itself now (ui.client) and
// sends what that changes.
func (s *Session) SetClient(c Client) {
	c = c.Normal()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	back := s.away && !c.Away
	s.away = c.Away
	if back {
		for _, kp := range slices.Sorted(maps.Keys(s.instances)) {
			if inst := s.instances[kp]; inst.started {
				s.runs = append(s.runs, lifecycle{inst: inst, event: onSeen})
			}
		}
	}
	cur, _ := s.state[clientState].(map[string]any)
	if equalJSON(cur, c.value()) {
		if back {
			s.flush(nil)
		}
		return
	}
	s.state[clientState] = c.value()
	s.changed = append(s.changed, "state."+clientState)
	s.flush(nil)
}

// workspaceOf is the workspace a session's work is asked for in: the
// caller's own by that id, since a workspace is only ever looked up among
// theirs, and none for anyone but a person.
func workspaceOf(p features.Principal, c Client) features.WorkspaceRef {
	id := c.Normal().Workspace
	if p.Kind != features.PrincipalUser || p.UserID == 0 || p.Guest || id == "" {
		return features.WorkspaceRef{}
	}
	return features.WorkspaceRef{UserID: p.UserID, ID: id}
}
