package impl

import (
	"encoding/json"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/services/uiservice"
)

// Open opens a page as a session, resuming the stored view state of the
// same session id, else of its tab in the person's other windows, when it is
// the same user's and page's. A session open on another connection moves to
// this one: that connection dropped, or it is a duplicated browser tab's,
// which is told so and opens a session of its own.
func (s *service) Open(args uiservice.OpenArgs) uiservice.OpenResponse {
	fail := func(f *features.ServiceResponse) uiservice.OpenResponse { return uiservice.OpenResponse{Common: *f} }
	var page *ui.Page
	for _, p := range ui.Pages.All(s.reg) {
		if p.ID == args.Page {
			page = &p
			break
		}
	}
	// An installed app's (forge 05d)
	for _, src := range ui.AppSources.All(s.reg) {
		if page != nil || src.Page == nil {
			break
		}
		p, mine, err := src.Page(args.ServiceArgs, args.Page)
		switch {
		case err != nil:
			return fail(args.Fail(http.StatusNotFound, log.Code("app_page_gone").Public(err.Error()).Wrap(err)))
		case mine:
			page = &p
		}
	}
	if page == nil {
		return fail(args.Fail(http.StatusNotFound, log.Code("page_not_found").Errorf("there is no page %q", args.Page)))
	}
	if args.Principal.Guest && !page.Guests {
		return fail(live.NotForGuests(args.ServiceArgs, "the page "+page.ID))
	}
	if !live.ValidToken(args.Session) {
		return fail(args.Fail(http.StatusBadRequest, log.Code("invalid_session").Errorf("%q is not a session id", args.Session)))
	}
	if args.Tab != "" && !live.ValidToken(args.Tab) {
		return fail(args.Fail(http.StatusBadRequest, log.Code("invalid_session").Errorf("%q is not a tab id", args.Tab)))
	}
	// A page marked for guests is theirs to open in a tenant they are a
	// guest of (the connection checked that): what it shows is guarded by
	// its queries and commands, as for anyone, since a guest holds no
	// app-wide grant its reach could name (forge 68g-2)
	if !args.Principal.Guest || !page.Guests {
		if err := reach(args.ServiceArgs, *page); err != nil {
			return fail(args.Fail(authz.Status, err))
		}
	}
	if len(args.Params) == 0 {
		args.Params = json.RawMessage(`{}`)
	}

	s.mu.Lock()
	old := s.sessions[args.Session]
	s.mu.Unlock()
	if old.Session != nil {
		if old.Principal().UserID != args.Principal.UserID {
			return fail(args.Fail(http.StatusForbidden, log.Code("session_taken").New("this session is someone else's")))
		}
		old.Close(false)
		if old.connection != args.Connection {
			old.send(ui.ErrorFrame{Type: "ui.error", Session: args.Session, Code: http.StatusConflict, Message: "This page is open in another window. Reload to use it here.", ErrorCode: "session_moved"})
		}
	}
	var rec *ui.Record
	if s.store != nil {
		for _, id := range []string{args.Session, args.Tab} {
			if id == "" {
				continue
			}
			r, err := s.store.Load(args.Context(), args.Principal.TenantID, id)
			if err != nil {
				log.Error(args.Context(), err, "cannot read UI session %s; opening afresh", id)
			}
			if r != nil && r.UserID != args.Principal.UserID {
				return fail(args.Fail(http.StatusForbidden, log.Code("session_taken").New("this session is someone else's")))
			}
			if rec == nil && r != nil && r.Page == page.ID && string(r.Params) == string(args.Params) {
				rec = r
			}
		}
	}
	sess, f := ui.Open(args.ServiceArgs, args.Session, *page, args.Params, rec, ui.Options{
		Tab: args.Tab, Client: args.Client, MayInspect: mayInspect(args.ServiceArgs, *page) == nil, Inspect: args.Inspect, Catalog: ui.Catalog(s.reg), Commander: commander{s.bus}, Graphs: s.graphs, Subs: s.subs, Store: s.store, Send: args.Send, Recorder: s.recorder,
	})
	if f != nil {
		return fail(f)
	}
	s.mu.Lock()
	s.sessions[args.Session] = openSession{Session: sess, connection: args.Connection, send: args.Send}
	s.mu.Unlock()
	return uiservice.OpenResponse{Common: features.OK(), Session: sess}
}

// commander decides a handler's commands on the bus.
type commander struct{ b *bus.Bus }

func (c commander) Execute(args features.ServiceArgs, r ui.CommandRequest) ([]live.Problem, *features.ServiceResponse) {
	if c.b == nil {
		return nil, args.Fail(http.StatusServiceUnavailable, log.New("commands are not available"))
	}
	res := c.b.Execute(bus.Request{ServiceArgs: args, ID: r.ID, Type: r.Type, Target: r.Target, RequestID: r.Request, App: r.App, Args: r.Args})
	if res.Common.Code >= 300 {
		return res.Problems, &res.Common
	}
	return nil, nil
}

// reach checks that the principal may open the page: its Action on the
// tenant, or any one of its Reach (an installed app's).
func reach(args features.ServiceArgs, page ui.Page) error {
	tenant := authz.Tenant(args.Principal)
	if len(page.Reach) == 0 {
		if page.Action == "" {
			return nil
		}
		return authz.Check(args.Context(), args.Principal, page.Action, tenant).Err(page.Action, tenant)
	}
	var first error
	for _, r := range page.Reach {
		resource := tenant
		if r.Resource != "" {
			resource += "/" + r.Resource
		}
		err := authz.Check(args.Context(), args.Principal, r.Action, resource).Err(r.Action, resource)
		if err == nil {
			return nil
		}
		if first == nil {
			first = err
		}
	}
	return first
}
