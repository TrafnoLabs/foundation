package uidto

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/ui"
)

// The ui.* frames the browser sends on the live connection; the server's
// (ui.tree, ui.patch, ui.error) are ui.TreeFrame, ui.PatchFrame and
// ui.ErrorFrame.

// OpenFrame → ui.open: opens (or resumes) Session, an id the browser
// chose and keeps in its tab, on Page.
type OpenFrame struct {
	Session string `json:"session"`
	// Tab is the id the workspace keeps for the tab, the same in every
	// window of its person showing it; Session is this window's own.
	Tab    string          `json:"tab,omitempty"`
	Page   string          `json:"page"`
	Params json.RawMessage `json:"params,omitempty"`
	Client ui.Client       `json:"client,omitempty"`
	// Inspect opens the page inspected, as it was before the connection
	// was lost (forge 97c-1).
	Inspect bool   `json:"inspect,omitempty"`
	Trace   string `json:"trace,omitempty"`
	// Tenant is the tenant a guest's session opens in (forge 68d-1); the
	// session's later frames run there too.
	Tenant string `json:"tenant,omitempty"`
}

// ClientFrame → ui.client: what the browser says about itself changed
// (its form factor, forge 87a-1).
type ClientFrame struct {
	Session string    `json:"session"`
	Client  ui.Client `json:"client"`
}

// InspectFrame → ui.inspect: the person begins or ends changing the
// page's app: while they do, each node says where it came from (forge
// 97c-1).
type InspectFrame struct {
	Session string `json:"session"`
	On      bool   `json:"on"`
	Trace   string `json:"trace,omitempty"`
}

// EventFrame → ui.event: a component event on the node at Path.
type EventFrame struct {
	Session string         `json:"session"`
	Handler string         `json:"handler"`
	Path    []string       `json:"path"`
	Payload map[string]any `json:"payload,omitempty"`
	Rev     int64          `json:"rev"`
	Trace   string         `json:"trace,omitempty"`
}

// CloseFrame → ui.close: its tab was closed.
type CloseFrame struct {
	Session string `json:"session"`
}
