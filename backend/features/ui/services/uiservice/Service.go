package uiservice

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ui"
)

// Service runs server-driven UI: the component catalog, the installed
// apps' editor kinds, and UI sessions over the live connection.
type Service interface {
	Components(args ComponentsArgs) ComponentsResponse
	EditorKinds(args EditorKindsArgs) EditorKindsResponse
	// Open, Event, Inspect and Close are Go-only: the ui.* frames of the live
	// connection call them (uihandlers.ContributeLive).
	//svc:local
	Open(args OpenArgs) OpenResponse
	//svc:local
	Event(args EventArgs)
	//svc:local
	Inspect(args InspectArgs) InspectResponse
	//svc:local
	Close(args CloseArgs)
}

type ComponentsArgs struct {
	features.ServiceArgs
}

type ComponentsResponse struct {
	Common     features.ServiceResponse
	Components []ui.Component
}

type EditorKindsArgs struct {
	features.ServiceArgs
}

type EditorKindsResponse struct {
	Common features.ServiceResponse
	Apps   []ui.App
	Kinds  []ui.EditorKind
}

// OpenArgs opens (or resumes) session Session on Page for the connection
// whose frames Send delivers.
type OpenArgs struct {
	features.ServiceArgs
	Session string
	// Tab, when set, is what the person's windows showing the same tab
	// share: a window's new session resumes where the tab was last used.
	Tab string
	// Connection is the live connection the session opens on. A session
	// open on another one moves here, and that one is told session_moved.
	Connection string
	Page       string // "<appId>/<page>"
	Params     json.RawMessage
	// Client is what the browser says about itself: its form factor
	// (forge 87a-1).
	Client ui.Client
	// Inspect opens the page inspected (forge 97c-1), as it was before its
	// connection was lost; it is ignored where the caller may not.
	Inspect bool
	Send    func(frame any)
}

type OpenResponse struct {
	Common  features.ServiceResponse
	Session *ui.Session
}

type EventArgs struct {
	features.ServiceArgs
	Session *ui.Session
	Handler string
	Path    []string
	Payload map[string]any
}

// InspectArgs begins or ends inspecting an open session (forge 97c-1):
// while it lasts, each node says which prefab, version and template node it
// came from. It needs app.write on the page's app, checked again here.
type InspectArgs struct {
	features.ServiceArgs
	Session *ui.Session
	On      bool
}

type InspectResponse struct {
	Common features.ServiceResponse
}

// CloseArgs ends a session; Forget removes its record too (its tab was
// closed, rather than its connection lost).
type CloseArgs struct {
	features.ServiceArgs
	Session *ui.Session
	Forget  bool
}
