package ui

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// What a page starts is asked for in the workspace its tab shows (forge
// 16e-3), always as one of the person's own, whatever the browser says.
func TestAPageStartsInItsWorkspace(t *testing.T) {
	person := features.Principal{Kind: features.PrincipalUser, UserID: 9, TenantID: 1}
	guest := person
	guest.Guest = true
	for name, c := range map[string]struct {
		as   features.Principal
		says string
		want features.WorkspaceRef
	}{
		"a person's":     {person, "spring", features.WorkspaceRef{UserID: 9, ID: "spring"}},
		"none said":      {person, "", features.WorkspaceRef{}},
		"another's key":  {person, "ws_7.spring", features.WorkspaceRef{}},
		"a guest's":      {guest, "spring", features.WorkspaceRef{}},
		"not a person's": {features.ServicePrincipal(1), "spring", features.WorkspaceRef{}},
	} {
		var opened, handled features.WorkspaceRef
		page := Page{Descriptor: extensions.Descriptor{ID: "t/main"}, App: "t",
			OnOpen:   func(h *Handle) error { opened = h.Meta.Workspace; return nil },
			Render:   func(r *Render) *Node { return N("box", "root") },
			Handlers: map[string]func(h *Handle) error{"go": func(h *Handle) error { handled = h.Meta.Workspace; return nil }},
		}
		args := features.ServiceArgs{Ctx: context.Background(), Principal: c.as}
		s, fail := Open(args, "s1", page, json.RawMessage(`{}`), nil, Options{Send: (&frames{}).send, Client: Client{Workspace: c.says}})
		if fail != nil {
			t.Fatal(fail)
		}
		s.Event(args, "go", nil, nil)
		if opened != c.want || handled != c.want {
			t.Errorf("%s: opened in %+v, ran in %+v, not %+v", name, opened, handled, c.want)
		}
		s.Close(true)
	}
}
