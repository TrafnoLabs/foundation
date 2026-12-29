package uihandlers

import (
	"context"
	"encoding/json"
	"slices"
	"sync"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/rest/uidto"
	"github.com/SgtFlame/foundation/backend/features/ui/services/uiservice"
)

// ContributeLive handles the ui.* frames on every live connection, given
// the service once made. A connection's sessions end with it; their
// records stay, so the browser resumes them when it reconnects. It also
// registers the ui.editorKinds query (forge 05d).
func ContributeLive(reg *extensions.Registry, service func() uiservice.Service) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "ui.editorKinds", Source: "ui"}, Title: "Apps and their editor kinds",
		Description: "The apps of this tenant, Go and installed, and the kinds of top-level tab their pages open as: {apps: [{id, title, description, icon, reach, version, installedAt, updatedAt}], kinds: [{id, app, kind, title, icon, page}]}. Replaced whole when an app is installed, upgraded or uninstalled. reach is what a user needs to use an app, any one of them.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Action:      "ui.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			ctx, cancel := context.WithCancel(f.Context())
			defer cancel()
			var changed []<-chan struct{}
			for _, src := range ui.AppSources.All(reg) {
				if src.Changed != nil {
					changed = append(changed, src.Changed(ctx, f.Args().Principal.TenantID))
				}
			}
			kinds := func() (any, bool) {
				resp := service().EditorKinds(uiservice.EditorKindsArgs{ServiceArgs: f.Args()})
				v := uidto.EditorKindsResponseFrom(resp)
				return struct {
					Apps  []uidto.App        `json:"apps"`
					Kinds []uidto.EditorKind `json:"kinds"`
				}{v.Apps, v.Kinds}, resp.Common.Code < 300
			}
			v, _ := kinds()
			f.Snapshot(v, live.Position{})
			merged := make(chan struct{}, 1)
			for _, c := range changed {
				go func() {
					for range c {
						select {
						case merged <- struct{}{}:
						default:
						}
					}
				}()
			}
			for {
				select {
				case <-ctx.Done():
					return nil
				case <-merged:
					v, ok := kinds()
					if !ok {
						continue
					}
					raw, _ := json.Marshal(v)
					f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
				}
			}
		},
	})

	live.Extensions.Register(reg, live.Extension{
		Descriptor: extensions.Descriptor{ID: "ui", Source: "ui"},
		Frames:     []string{"ui.open", "ui.event", "ui.client", "ui.inspect", "ui.close"},
		// On a guest's connection only pages marked for guests open, each in
		// the tenant its ui.open names (forge 68d-1)
		Guests: true,
		Attach: func(c live.Conn) live.ConnHandler {
			return &uiConn{c: c, service: service(), sessions: map[string]*ui.Session{}, tenants: map[string]features.ServiceArgs{}, opening: map[string]*opening{}}
		},
	})
}

type uiConn struct {
	c        live.Conn
	service  uiservice.Service
	mu       sync.Mutex
	sessions map[string]*ui.Session
	// tenants are the args each session runs with: a guest's in the tenant
	// its ui.open named (forge 68d-1)
	tenants map[string]features.ServiceArgs
	// opening are the sessions being opened. The browser has the tree before
	// Open returns, so what it asks next may come first: it waits here in
	// order, and is not refused as asked of a session that is not open
	opening map[string]*opening
	closed  bool // the connection ended: what opens now ends at once
}

type opening struct {
	opens int
	waits []waiting
}

// waiting is a frame kept until its session is open; closes tells that it
// ends the session, which it no longer does once the session is opened again.
type waiting struct {
	run    func()
	closes bool
}

// later keeps f until session is open, when it is being opened.
func (u *uiConn) later(session string, closes bool, f func()) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	o := u.opening[session]
	if o != nil {
		o.waits = append(o.waits, waiting{f, closes})
	}
	return o != nil
}

// opened puts what one Open of session made in place, nil when it failed,
// and runs what waited for it.
func (u *uiConn) opened(session string, s *ui.Session, args features.ServiceArgs) {
	u.mu.Lock()
	o := u.opening[session]
	o.opens--
	if u.closed {
		u.mu.Unlock()
		if s != nil {
			u.service.Close(uiservice.CloseArgs{ServiceArgs: args, Session: s})
		}
		return
	}
	// Opened twice, the one that ended when the other took over may come last
	if s != nil && (u.sessions[session] == nil || !s.Closed()) {
		u.sessions[session], u.tenants[session] = s, args
	}
	for o.opens == 0 {
		waits := o.waits
		if o.waits = nil; len(waits) == 0 {
			delete(u.opening, session)
			break
		}
		u.mu.Unlock()
		for _, w := range waits {
			w.run()
		}
		u.mu.Lock()
	}
	u.mu.Unlock()
}

// sessionArgs are the args a session's frames run with.
func (u *uiConn) sessionArgs(session, trace string) features.ServiceArgs {
	u.mu.Lock()
	args, ok := u.tenants[session]
	u.mu.Unlock()
	if !ok {
		args = u.c.Args()
	}
	return withTrace(args, trace)
}

func withTrace(args features.ServiceArgs, trace string) features.ServiceArgs {
	if trace != "" {
		args.Ctx = logging.WithContext(args.Context(), logging.FromContext(args.Context()).Trace(trace))
	}
	return args
}

func (u *uiConn) Handle(frameType string, raw json.RawMessage) {
	switch frameType {
	case "ui.open":
		var f uidto.OpenFrame
		if json.Unmarshal(raw, &f) != nil {
			return
		}
		// Opening waits for the page's queries, so it does not hold up the
		// connection's other frames
		base, refused := u.c.ArgsFor(f.Tenant)
		if refused != nil {
			u.c.Send(ui.ErrorFrame{Type: "ui.error", Session: f.Session, Code: refused.Code, Message: refused.Message, ErrorCode: refused.ErrorCode})
			return
		}
		u.mu.Lock()
		if u.opening[f.Session] == nil {
			u.opening[f.Session] = &opening{}
		}
		o := u.opening[f.Session]
		o.opens++
		// Closed and opened again before it was open: the close was meant for
		// the one before, not for this one
		o.waits = slices.DeleteFunc(o.waits, func(w waiting) bool { return w.closes })
		u.mu.Unlock()
		go func() {
			resp := u.service.Open(uiservice.OpenArgs{ServiceArgs: withTrace(base, f.Trace), Session: f.Session, Tab: f.Tab, Connection: u.c.ID(), Page: f.Page, Params: f.Params, Client: f.Client, Inspect: f.Inspect, Send: u.c.Send})
			if resp.Common.Code >= 300 {
				u.c.Send(ui.ErrorFrame{Type: "ui.error", Session: f.Session, Code: resp.Common.Code, Message: resp.Common.Message, ErrorCode: resp.Common.ErrorCode})
				resp.Session = nil
			}
			u.opened(f.Session, resp.Session, base)
		}()
	case "ui.event":
		var f uidto.EventFrame
		if json.Unmarshal(raw, &f) != nil {
			return
		}
		event := func() {
			s := u.session(f.Session)
			if s == nil {
				u.c.Send(ui.ErrorFrame{Type: "ui.error", Session: f.Session, Code: 404, Message: "this session is not open", ErrorCode: "session_not_open"})
				return
			}
			u.service.Event(uiservice.EventArgs{ServiceArgs: u.sessionArgs(f.Session, f.Trace), Session: s, Handler: f.Handler, Path: f.Path, Payload: f.Payload})
		}
		if !u.later(f.Session, false, event) {
			event()
		}
	case "ui.client":
		var f uidto.ClientFrame
		if json.Unmarshal(raw, &f) != nil {
			return
		}
		client := func() {
			if s := u.session(f.Session); s != nil {
				s.SetClient(f.Client)
			}
		}
		if !u.later(f.Session, false, client) {
			client()
		}
	case "ui.inspect":
		var f uidto.InspectFrame
		if json.Unmarshal(raw, &f) != nil {
			return
		}
		inspect := func() {
			s := u.session(f.Session)
			if s == nil {
				u.c.Send(ui.ErrorFrame{Type: "ui.error", Session: f.Session, Code: 404, Message: "this session is not open", ErrorCode: "session_not_open"})
				return
			}
			if resp := u.service.Inspect(uiservice.InspectArgs{ServiceArgs: u.sessionArgs(f.Session, f.Trace), Session: s, On: f.On}); resp.Common.Code >= 300 {
				u.c.Send(ui.ErrorFrame{Type: "ui.error", Session: f.Session, Code: resp.Common.Code, Message: resp.Common.Message, ErrorCode: resp.Common.ErrorCode})
			}
		}
		if !u.later(f.Session, false, inspect) {
			inspect()
		}
	case "ui.close":
		var f uidto.CloseFrame
		if json.Unmarshal(raw, &f) != nil {
			return
		}
		end := func() {
			args := u.sessionArgs(f.Session, "")
			u.mu.Lock()
			s := u.sessions[f.Session]
			delete(u.sessions, f.Session)
			delete(u.tenants, f.Session)
			u.mu.Unlock()
			if s != nil && !s.Closed() {
				u.service.Close(uiservice.CloseArgs{ServiceArgs: args, Session: s, Forget: true})
			}
		}
		if !u.later(f.Session, true, end) {
			end()
		}
	}
}

// session is an open session of the connection; one another connection
// took is not, so what is asked of it is refused rather than ignored.
func (u *uiConn) session(id string) *ui.Session {
	u.mu.Lock()
	s := u.sessions[id]
	u.mu.Unlock()
	if s != nil && s.Closed() {
		return nil
	}
	return s
}

func (u *uiConn) Close() {
	u.mu.Lock()
	open, tenants := u.sessions, u.tenants
	u.closed = true
	u.sessions, u.tenants = map[string]*ui.Session{}, map[string]features.ServiceArgs{}
	u.mu.Unlock()
	for id, s := range open {
		args, ok := tenants[id]
		if !ok {
			args = u.c.Args()
		}
		u.service.Close(uiservice.CloseArgs{ServiceArgs: args, Session: s})
	}
}
