package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/metrics"
)

// ready is how long opening a page waits for its queries' first snapshots.
const ready = 3 * time.Second

// TreeFrame ← a session's whole tree: when it opens, and when an event
// arrived for a node the browser has but the server no longer does.
type TreeFrame struct {
	Type    string   `json:"type"` // ui.tree
	Session string   `json:"session"`
	Rev     int64    `json:"rev"`
	Tree    *Node    `json:"tree"`
	Title   string   `json:"title,omitempty"`
	Subject *Subject `json:"subject,omitempty"`
	Framed  bool     `json:"framed,omitempty"` // drawn in its app's frame (forge 05d)
	Stale   bool     `json:"stale,omitempty"`
	// MayInspect says its viewer may ask where the page's nodes came from,
	// and Inspecting that they have (forge 97c-1)
	MayInspect bool `json:"mayInspect,omitempty"`
	Inspecting bool `json:"inspecting,omitempty"`
}

// PatchFrame ← the patches and client actions of one change.
type PatchFrame struct {
	Type    string   `json:"type"` // ui.patch
	Session string   `json:"session"`
	Rev     int64    `json:"rev"`
	Patches []Patch  `json:"patches"`
	Actions []Action `json:"actions,omitempty"`
	// Title and Subject, when the page's Heading changed them
	Title   string   `json:"title,omitempty"`
	Subject *Subject `json:"subject,omitempty"`
}

// ErrorFrame ← a page that could not open, or a handler that failed.
type ErrorFrame struct {
	Type      string `json:"type"` // ui.error
	Session   string `json:"session"`
	Handler   string `json:"handler,omitempty"`
	Code      uint16 `json:"code"`
	Message   string `json:"message"`
	ErrorCode string `json:"errorCode,omitempty"`
}

// DoneFrame ← an event was handled, and what it changed at once is sent
// (forge 72e-2): a browser timing the click stops waiting for a change
// soon after.
type DoneFrame struct {
	Type    string `json:"type"` // ui.done
	Session string `json:"session"`
	Trace   string `json:"trace"` // the event's
}

// SentFrame tells the browser that a handler of its session sent a command
// that was accepted (forge 170k-2): a guide waiting for that command sees
// it here, since the page's handlers, not the browser, send it. Args are
// left out when they are long.
type SentFrame struct {
	Type    string          `json:"type"` // ui.sent
	Session string          `json:"session"`
	Command string          `json:"command"`
	Target  string          `json:"target,omitempty"`
	Args    json.RawMessage `json:"args,omitempty"`
}

// maxSentArgs is the most args a ui.sent frame carries.
const maxSentArgs = 2048

// Record is what a session keeps across restarts and instances: everything
// but the tree, which rendering rebuilds.
type Record struct {
	ID       string          `json:"id"`
	UserID   uint64          `json:"userId,string"`
	TenantID uint64          `json:"tenantId,string"`
	Page     string          `json:"page"`
	Params   json.RawMessage `json:"params,omitempty"`
	State    map[string]any  `json:"state"`
	Rev      int64           `json:"rev"`
}

// SessionStore keeps session records.
type SessionStore interface {
	Load(ctx context.Context, tenant uint64, id string) (*Record, error) // nil when there is none
	Save(ctx context.Context, r Record) error
	Delete(ctx context.Context, tenant uint64, id string) error
}

type region struct {
	fn   func(r *Render) *Node
	deps map[string]bool
}

type heldQuery struct {
	ref    QueryRef
	params json.RawMessage // as subscribed, with bound state
	data   any
	pos    live.Position
	ready  chan struct{}
	once   sync.Once
	cancel context.CancelFunc
	failed *features.ServiceResponse // why it ended, when it failed
	owner  *instance                 // the prefab instance holding it, if one does
	into   string                    // a subscription's: the state path its data is kept at
	def    *Prefab                   // a prefab definition's, read once per change
	quiet  bool                      // a window's page: its changes run no On query changed
	lazy   bool                      // opening does not wait for it: a window's count (forge 26d-4)
}

// Session is one viewer's open page.
type Session struct {
	mu        sync.Mutex
	id        string
	principal features.Principal
	page      Page
	params    json.RawMessage
	state     map[string]any
	rev       int64
	tree      *Node
	rootDeps  map[string]bool
	regions   map[*Node]*region
	pending   map[*Node]*region
	queries   map[string]*heldQuery
	changed   []string
	instances map[string]*instance // mounted prefab instances by key path
	seen      map[string]bool      // the instances the render under way met
	away      bool                 // nobody can see the page (Client.Away)
	runs      []lifecycle          // prefab.logic runs for after the tree is sent
	fresh     []*heldQuery         // queries held while rendering
	next      []goOn               // handlers to run by themselves after this event
	opened    bool
	closed    bool
	inspect   bool   // its nodes say where they came from (Inspect.go)
	failed    bool   // the event being handled failed
	title     string // the title and subject last sent
	subject   *Subject
	ctx       context.Context
	cancel    context.CancelFunc
	args      features.ServiceArgs // the opener's, for subscribing again
	o         Options
	drawn     time.Time     // when the page was last brought up to date
	cost      time.Duration // and what that took
	later     bool          // a draw is waiting for its turn
}

// HandlerRunner runs handlers that are graphs (forge 002-Blueprints): a
// handler id a page has no Go handler for names a published ui.handler
// graph, run at each event in its latest version.
type HandlerRunner interface {
	// RunHandler runs graph id for the event in h; found is false when
	// there is no such handler graph.
	RunHandler(h *Handle, id string) (found bool, err error)
}

// Options are what a session runs with.
type Options struct {
	// Tab is the id the person's windows showing the same tab share: its
	// record holds where the page was last used in any of them.
	Tab string
	// Client is what the browser said about itself on opening (forge
	// 87a-1); it replaces a resumed session's.
	Client Client
	// MayInspect is whether the opener may ask where the page's nodes came
	// from, and Inspect whether they did before they opened it again after a
	// lost connection (forge 97c-1).
	MayInspect, Inspect bool
	Catalog             map[string]Component
	Commander           Commander
	Graphs              HandlerRunner // nil runs Go handlers only
	Subs                *subscribe.Subscriptions
	Store               SessionStore
	Send                func(frame any) // to the session's live connection
	// Recorder, when set, hears a person's events on the page, for their
	// activity history (forge 15c); nil records nothing.
	Recorder Recorder
}

// Recorder hears the gestures people make on pages (forge 15c, the
// activity feature). It must not block: the session holds its lock.
type Recorder interface {
	Gesture(args features.ServiceArgs, g Gesture)
}

// Gesture is one event a person sent on a page, as their activity keeps
// it: never the event's payload, only where it happened and what the
// clicked node showed.
type Gesture struct {
	Request string   // the request its commands are sent under
	Page    string   // the page's id
	App     string   // the page's app
	Title   string   // the tab's title as last sent
	Subject *Subject // what the tab shows, as last sent
	Handler string   // the handler the event ran
	Event   string   // the component event (click, select, change…), when known
	Path    []string // the node's key path
	Node    string   // the node's type
	Label   string   // the node's visible label: its text, label or title
	Time    time.Time
}

// Open opens a page for args.Principal as session id, resuming its view
// state when rec is the stored record, runs OnOpen for a new one, waits for
// its queries and sends the first tree.
func Open(args features.ServiceArgs, id string, page Page, params json.RawMessage, rec *Record, o Options) (*Session, *features.ServiceResponse) {
	start := time.Now()
	ctx, step := metrics.Begin(args.Context(), metrics.KindPage, page.ID)
	args.Ctx = ctx
	s, fail := open(args, id, page, params, rec, o)
	if fail != nil {
		pages.Done(start, args.Principal.TenantID, "failed", page.App)
		step.End("failed")
		return nil, fail
	}
	pages.Done(start, args.Principal.TenantID, "ok", page.App)
	step.End("ok")
	openPages.Add(1, page.App)
	opened.Store(page.appID(), true)
	screens.Inc(cmp.Or(o.Client.Normal().FormFactor, "unknown"))
	if page.Upgraded != nil {
		go s.follow()
	}
	return s, nil
}

func open(args features.ServiceArgs, id string, page Page, params json.RawMessage, rec *Record, o Options) (*Session, *features.ServiceResponse) {
	ctx, cancel := context.WithCancel(args.Context())
	args.Ctx = ctx
	args.Meta.Workspace = workspaceOf(args.Principal, o.Client)
	s := &Session{id: id, principal: args.Principal, page: page, params: params, state: map[string]any{}, regions: map[*Node]*region{},
		queries: map[string]*heldQuery{}, instances: map[string]*instance{}, seen: map[string]bool{}, ctx: ctx, cancel: cancel, args: args, o: o, inspect: o.Inspect && o.MayInspect}
	if page.Dry && page.Branch.IsMain() {
		// A dry page (the Prefab Editor's Canvas) draws a branch's drafts
		// when its params name one, {"branch": "<app>:<name>"} (forge 19b)
		var p struct {
			Branch string `json:"branch"`
		}
		_ = json.Unmarshal(params, &p)
		if b, ok := live.ParseBranch(p.Branch); ok {
			s.page.Branch = b
		}
	}
	if rec != nil {
		s.state, s.rev = rec.State, rec.Rev
		if s.state == nil {
			s.state = map[string]any{}
		}
	}
	s.away = o.Client.Away
	if c := o.Client.Normal(); len(c.value()) > 0 {
		s.state[clientState] = c.value()
	}
	if page.Setup != nil {
		h := &Handle{ServiceArgs: s.onBranch(args), Params: params, s: s, request: newID()}
		if err := page.Setup(h); err != nil {
			cancel()
			return nil, args.Fail(http.StatusInternalServerError, Log.Wrapf(err, "%s could not be set up", page.ID))
		}
	}
	refs := map[string]QueryRef{}
	if page.Queries != nil {
		refs = page.Queries(params)
	}
	// Every page holds its overlay: the nodes commands added to it
	if o.Subs != nil && page.prefab == "" {
		refs[overlayQuery] = QueryRef{Query: "ui.overlay", Params: map[string]string{"page": page.ID}, Members: true}
	}
	// A new session's view state comes first, so queries bound to it
	// open with it
	if rec == nil && page.OnOpen != nil {
		h := &Handle{ServiceArgs: s.onBranch(args), Params: params, s: s, request: newID()}
		if err := page.OnOpen(h); err != nil {
			cancel()
			return nil, args.Fail(http.StatusInternalServerError, Log.Wrapf(err, "%s could not open", page.ID))
		}
		s.changed = nil
	}
	// Held under the lock: a query held first may already be delivering
	// its snapshot, which reads the held queries
	s.mu.Lock()
	for name, ref := range refs {
		if ref.Members && args.Principal.Guest {
			continue // never a guest's (forge 68g-2)
		}
		if fail := s.hold(name, ref); fail != nil {
			s.mu.Unlock()
			cancel()
			return nil, fail
		}
	}
	s.mu.Unlock()
	deadline := time.After(ready)
	wait := func(qs []*heldQuery) {
		for _, q := range qs {
			if q.lazy {
				continue
			}
			select {
			case <-q.ready:
			case <-deadline:
			case <-ctx.Done():
			}
		}
	}
	s.mu.Lock()
	waiting := slices.Collect(maps.Values(s.queries))
	s.mu.Unlock()
	wait(waiting)
	// Rendering may hold more queries, prefabs' definitions and their
	// instances' queries: render again once they have their data
	for round := 0; ; round++ {
		s.mu.Lock()
		began := time.Now()
		s.tree = s.renderRoot()
		renders.Since(began, page.App)
		metrics.Note(ctx, metrics.KindDraw, "page", began, "ok")
		fresh := s.fresh
		s.fresh = nil
		if len(fresh) == 0 || round == 8 {
			break
		}
		s.mu.Unlock()
		wait(fresh)
	}
	defer s.mu.Unlock()
	s.changed = nil
	s.opened = true
	s.save()
	s.sendTree(false)
	s.settle()
	return s, nil
}

// ID is the session's id.
func (s *Session) ID() string { return s.id }

// Page is the session's page.
func (s *Session) Page() Page { return s.page }

// Queries are the names of the queries the session holds, sorted: its
// page's, its prefabs' definitions (__prefab:<id>) and its instances'
// (<key path>#<name>, <key path>#sub:<state path>).
func (s *Session) Queries() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.queries))
}

// Principal is the session's viewer.
func (s *Session) Principal() features.Principal { return s.principal }

// Close ends the session and its subscriptions; forget also removes its
// stored record (the tab was closed, not just disconnected).
func (s *Session) Close(forget bool) {
	s.mu.Lock()
	if !s.closed {
		openPages.Add(-1, s.page.App)
	}
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	if forget && s.o.Store != nil {
		for _, id := range []string{s.id, s.o.Tab} {
			if id != "" {
				_ = s.o.Store.Delete(context.WithoutCancel(s.ctx), s.principal.TenantID, id)
			}
		}
	}
}

// Closed reports whether the session ended, or moved to another connection.
func (s *Session) Closed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// Touch stores the record again, and its tab's as it is, so they outlive
// the store's age while the session is open.
func (s *Session) Touch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.save()
	if s.o.Store == nil || s.o.Tab == "" {
		return
	}
	ctx := context.WithoutCancel(s.ctx)
	if r, err := s.o.Store.Load(ctx, s.principal.TenantID, s.o.Tab); err == nil && r != nil {
		_ = s.o.Store.Save(ctx, *r)
	}
}

func (s *Session) save() { s.saveAs(s.id) }

func (s *Session) saveAs(id string) {
	if s.o.Store == nil || id == "" {
		return
	}
	rec := Record{ID: id, UserID: s.principal.UserID, TenantID: s.principal.TenantID, Page: s.page.ID, Params: s.params, State: s.state, Rev: s.rev}
	if err := s.o.Store.Save(context.WithoutCancel(s.ctx), rec); err != nil {
		Log.Error(s.ctx, err, "cannot store UI session %s", id)
	}
}

func (s *Session) sendTree(stale bool) {
	s.title, s.subject = s.heading()
	s.o.Send(TreeFrame{Type: "ui.tree", Session: s.id, Rev: s.rev, Tree: s.tree, Title: s.title, Subject: s.subject, Framed: s.page.Framed, Stale: stale, MayInspect: s.o.MayInspect, Inspecting: s.inspect})
}

// heading is the tab's title and subject: the page's Heading over its
// data, else its Title and Subject.
func (s *Session) heading() (string, *Subject) {
	if s.page.Heading != nil {
		return s.page.Heading(&Render{s: s, deps: map[string]bool{}})
	}
	var sub *Subject
	if s.page.Subject != nil {
		v := s.page.Subject(s.params)
		sub = &v
	}
	return s.page.Title, sub
}

// stale tells the browser an app's session is of a version since
// upgraded, so it opens it again (forge 05d); the event is not run.
func (s *Session) stale(handler string) bool {
	if s.page.Stale == nil || !s.page.Stale() {
		return false
	}
	s.reopen(handler)
	return true
}

// reopen tells the browser to open the page again, where it is and with
// the state it has.
func (s *Session) reopen(handler string) {
	s.o.Send(ErrorFrame{Type: "ui.error", Session: s.id, Handler: handler, Code: http.StatusConflict, Message: "the app was upgraded; its page opens again", ErrorCode: "page_changed"})
}

// spread is how long the open pages of an upgraded app take between them
// to open again, so that not every one asks at once.
const spread = time.Second

// follow has the browser open the page again once its app is upgraded
// (forge 97a-1, defect 099-093): what somebody published is on every open
// screen, not only on those somebody clicks in.
func (s *Session) follow() {
	for {
		next, upgraded := s.page.Upgraded()
		if upgraded {
			break
		}
		select {
		case <-next:
		case <-s.ctx.Done():
			return
		}
	}
	select {
	case <-time.After(rand.N(spread)):
	case <-s.ctx.Done():
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.reopen("")
	}
}

// Event runs a handler for an event on the node at path, then sends the
// patches. An event for a node the server no longer has gets the whole
// tree back (ui_stale) and runs nothing.
func (s *Session) Event(args features.ServiceArgs, handler string, path []string, payload map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	trace := logging.TraceFrom(args.Context())
	if trace != "" {
		defer func() { s.o.Send(DoneFrame{Type: "ui.done", Session: s.id, Trace: trace}) }()
	}
	if s.stale(handler) {
		return
	}
	if path != nil && s.tree.At(path) == nil {
		s.sendTree(true)
		return
	}
	args.Meta.Workspace = s.args.Meta.Workspace
	if args.Ctx = s.ctx; trace != "" { // the event's, not the page's
		args.Ctx = logging.WithContext(s.ctx, logging.FromContext(s.ctx).Trace(trace))
	}
	if statePath, ok := strings.CutPrefix(handler, windowHandler); ok {
		s.windowEvent(statePath, payload)
		return
	}
	start := time.Now()
	ctx, step := metrics.Begin(args.Ctx, metrics.KindEvent, s.page.ID)
	args.Ctx = ctx
	s.failed = false
	defer func() {
		s.saveAs(s.o.Tab) // what the person did here is where their other windows begin
		outcome := "ok"
		if s.failed {
			outcome = "failed"
		}
		events.Done(start, args.Principal.TenantID, outcome, s.page.App)
		step.End(outcome)
	}()
	// One gesture is one request: the event's commands are sent under it,
	// and a person's activity groups them with the event (forge 15c)
	request := newID()
	s.record(args, request, handler, path)
	if kp, name, ok := instanceHandler(handler); ok {
		s.instanceEvent(args, request, kp, name, payload)
		return
	}
	fn := s.page.Handlers[handler]
	h := &Handle{ServiceArgs: s.onBranch(args), Payload: payload, Params: s.params, s: s, request: request}
	if fn == nil && s.o.Graphs != nil {
		fn = func(h *Handle) error {
			found, err := s.o.Graphs.RunHandler(h, handler)
			if !found && err == nil {
				err = errNoHandler
			}
			return err
		}
	}
	if fn == nil {
		s.o.Send(ErrorFrame{Type: "ui.error", Session: s.id, Handler: handler, Code: http.StatusNotFound, Message: "this page has no handler " + handler, ErrorCode: "unknown_handler"})
		return
	}
	if err := fn(h); errors.Is(err, errNoHandler) {
		s.handlerFailed(args, handler, err)
		return
	} else if err != nil {
		s.handlerFailed(args, handler, err)
	}
	s.flush(h.actions)
}

// record tells the recorder about a person's event: the handler, the
// node's key path and type, the component event that names the handler
// there, and what the node shows (forge 15c question 5); never the
// payload. A dry page (the Prefab Editor's canvas) records nothing.
func (s *Session) record(args features.ServiceArgs, request, handler string, path []string) {
	if s.o.Recorder == nil || s.page.Dry || args.Principal.Kind != features.PrincipalUser {
		return
	}
	g := Gesture{Request: request, Page: s.page.ID, App: s.page.appID(), Title: s.title, Subject: s.subject, Handler: handler, Path: slices.Clone(path), Time: time.Now().UTC()}
	if n := s.tree.At(path); n != nil {
		g.Node = n.Type
		for event, on := range n.On {
			if on.Handler == handler && (g.Event == "" || event < g.Event) {
				g.Event = event
			}
		}
		g.Label = VisibleLabel(n)
	}
	if _, name, ok := instanceHandler(handler); ok {
		g.Handler = name // a prefab instance's handler: the graph's name in its prefab
	}
	s.o.Recorder.Gesture(args, g)
}

// labelProps are the props that hold what a node shows as its name, in
// the order they are tried.
var labelProps = []string{"label", "text", "title", "primary", "tooltip", "header", "placeholder", "name"}

// VisibleLabel is what a node shows as its name, from its own props or,
// for a container (a list row, a button around an icon and text), the
// first of its descendants' within three levels, cut to 80 characters;
// "" when none shows text.
func VisibleLabel(n *Node) string {
	var find func(n *Node, depth int) string
	find = func(n *Node, depth int) string {
		if n == nil || depth > 3 {
			return ""
		}
		for _, p := range labelProps {
			if v, ok := n.Props[p].(string); ok && strings.TrimSpace(v) != "" {
				return v
			}
		}
		for _, c := range n.Children {
			if v := find(c, depth+1); v != "" {
				return v
			}
		}
		return ""
	}
	v := strings.Join(strings.Fields(find(n, 0)), " ")
	if r := []rune(v); len(r) > 80 {
		v = string(r[:79]) + "…"
	}
	return v
}

// handlerFailed tells the browser a handler is missing or failed.
func (s *Session) handlerFailed(args features.ServiceArgs, handler string, err error) {
	s.failed = true
	if errors.Is(err, errNoHandler) {
		s.o.Send(ErrorFrame{Type: "ui.error", Session: s.id, Handler: handler, Code: http.StatusNotFound, Message: "this page has no handler " + handler, ErrorCode: "unknown_handler"})
		return
	}
	f := args.Fail(http.StatusInternalServerError, Log.Wrapf(err, "%s: handler %s failed", s.page.ID, handler))
	s.o.Send(ErrorFrame{Type: "ui.error", Session: s.id, Handler: handler, Code: f.Code, Message: f.Message, ErrorCode: f.ErrorCode})
}

// flush sends what the pending changes patch, with actions, then runs the
// prefab.logic runs they caused.
func (s *Session) flush(actions []Action) {
	start := time.Now()
	s.send(actions)
	s.drawn = time.Now()
	s.cost = s.drawn.Sub(start)
	s.settle()
}

// send sends what the pending changes patch, with actions.
func (s *Session) send(actions []Action) {
	s.fresh = nil
	s.rebind()
	patches := s.update()
	f := PatchFrame{Type: "ui.patch", Session: s.id, Patches: patches, Actions: actions}
	if s.page.Heading != nil && s.tree != nil {
		title, sub := s.heading()
		if title != s.title || !equalJSON(normalize(sub), normalize(s.subject)) {
			s.title, s.subject = title, sub
			f.Title, f.Subject = title, sub
		}
	}
	if len(patches) == 0 && len(actions) == 0 && f.Title == "" && f.Subject == nil {
		return
	}
	s.rev++
	f.Rev = s.rev
	s.o.Send(f)
	s.save()
}

// boundParams are a query's params with its bound view state.
func (s *Session) boundParams(ref QueryRef) json.RawMessage {
	raw, _ := json.Marshal(ref.Params)
	if len(ref.Bind) == 0 {
		return raw
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if m == nil {
		m = map[string]any{}
	}
	for param, src := range ref.Bind {
		if len(src) > 6 && src[:6] == "state." {
			if v := getPath(s.state, src[6:]); v != nil {
				m[param] = v
			}
		}
	}
	raw, _ = json.Marshal(m)
	return raw
}

// hold subscribes to a query for the page, in place of one held under
// the same name.
func (s *Session) hold(name string, ref QueryRef) *features.ServiceResponse {
	if old := s.queries[name]; old != nil && old.cancel != nil {
		old.cancel()
	}
	ctx, cancel := context.WithCancel(s.ctx)
	q := &heldQuery{ref: ref, params: s.boundParams(ref), ready: make(chan struct{}), cancel: cancel}
	if old := s.queries[name]; old != nil {
		q.data = old.data // shown until the new snapshot replaces it
		// Bound to something else it is still its instance's: On query changed
		// runs, and it ends with the instance (forge 97b-1)
		q.owner, q.into, q.quiet = old.owner, old.into, old.quiet
	}
	s.queries[name] = q
	args := s.args
	args.Ctx = ctx
	if ref.Service {
		args.Principal = features.ServicePrincipal(s.args.Principal.TenantID)
	}
	if fail := s.o.Subs.Open(subscribe.OpenArgs{ServiceArgs: args, Query: ref.Query, Params: q.params, Sink: &querySink{s: s, name: name, q: q}}); fail != nil {
		cancel()
		return fail
	}
	return nil
}

// rebind subscribes again to the queries whose bound state changed.
func (s *Session) rebind() {
	for name, q := range s.queries {
		if len(q.ref.Bind) == 0 {
			continue
		}
		bound := false
		for _, src := range q.ref.Bind {
			bound = bound || slices.ContainsFunc(s.changed, func(c string) bool { return related(src, c) })
		}
		if !bound || string(s.boundParams(q.ref)) == string(q.params) {
			continue
		}
		if fail := s.hold(name, q.ref); fail != nil {
			s.o.Send(ErrorFrame{Type: "ui.error", Session: s.id, Code: fail.Code, Message: fail.Message, ErrorCode: fail.ErrorCode})
		}
	}
}

type querySink struct {
	s    *Session
	name string
	q    *heldQuery
}

// normalize is v as its JSON reads back, sharing nothing with it. What is
// made of JSON's own types is copied rather than written and read.
func normalize(v any) any {
	if out, ok := plain(v); ok {
		return out
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}

// plain copies a value of JSON's own types; false when it holds others.
func plain(v any) (any, bool) {
	switch t := v.(type) {
	case nil, bool, string:
		return v, true
	case float64:
		return t, !math.IsNaN(t) && !math.IsInf(t, 0)
	case int:
		return float64(t), true
	case []any:
		if t == nil {
			return nil, true
		}
		out := make([]any, len(t))
		for i, e := range t {
			c, ok := plain(e)
			if !ok {
				return nil, false
			}
			out[i] = c
		}
		return out, true
	case map[string]any:
		if t == nil {
			return nil, true
		}
		out := make(map[string]any, len(t))
		for k, e := range t {
			c, ok := plain(e)
			if !ok {
				return nil, false
			}
			out[k] = c
		}
		return out, true
	}
	return nil, false
}

// current reports whether the sink's query is still the one held under
// its name: one replaced by a rebinding is dropped.
func (k *querySink) current() bool { return k.s.queries[k.name] == k.q }

func (k *querySink) Snapshot(data any, pos live.Position) {
	k.s.mu.Lock()
	if !k.current() {
		k.s.mu.Unlock()
		return
	}
	k.q.data, k.q.pos, k.q.def = normalize(data), pos, nil
	k.s.queryChanged(k.name, k.q)
	k.s.mu.Unlock()
	k.q.once.Do(func() { close(k.q.ready) })
}

func (k *querySink) Change(delta live.Delta, pos live.Position) {
	k.s.mu.Lock()
	defer k.s.mu.Unlock()
	if !k.current() {
		return
	}
	k.q.pos = k.q.pos.Merge(pos)
	if delta.Op == live.Reached.Op {
		return
	}
	k.q.data, k.q.def = live.Apply(k.q.data, delta), nil
	k.s.queryChanged(k.name, k.q)
}

func (k *querySink) Failed(resp features.ServiceResponse) {
	// Ready only once the failure is known, so an opening that waits for it
	// renders the problem
	defer k.q.once.Do(func() { close(k.q.ready) })
	k.s.mu.Lock()
	defer k.s.mu.Unlock()
	if !k.current() {
		return
	}
	k.q.failed = &resp
	// A prefab that cannot be read is a problem in place
	if strings.HasPrefix(k.name, definitionQuery) {
		k.s.queryChanged(k.name, k.q)
		return
	}
	k.s.o.Send(ErrorFrame{Type: "ui.error", Session: k.s.id, Code: resp.Code, Message: resp.Message, ErrorCode: resp.ErrorCode})
}

// queryChanged patches what reads the query, once the page is open. A
// subscription's data goes into its state path; an instance's query
// change runs its On query changed logic.
func (s *Session) queryChanged(name string, q *heldQuery) {
	switch {
	case q.into != "":
		setPath(s.state, q.into, q.data)
		s.changed = append(s.changed, "state."+q.into)
	default:
		s.changed = append(s.changed, "query:"+name)
		if q.owner != nil && q.owner.started && !q.quiet {
			s.runs = append(s.runs, lifecycle{inst: q.owner, event: onQueryChanged})
		}
	}
	if s.opened && !s.closed {
		s.draw()
	}
}

// maxPause is the longest a page rests between two draws nobody at it
// asked for.
const maxPause = time.Second

// draw brings the page up to date with what changed under it: at once when
// it has rested four times as long as its last draw took, else when it has,
// with everything that changed until then. A page others keep changing thus
// takes at most a fifth of a processor: one new message, which each of its
// forty readers then marked as read, drew every one of their pages dozens
// of times (forge 72f-2). What the person does on it is never kept waiting:
// an event's flush sends all there is.
func (s *Session) draw() {
	if s.later {
		return
	}
	rest := min(4*s.cost, maxPause) - time.Since(s.drawn)
	if rest <= 0 {
		s.flush(nil)
		return
	}
	s.later = true
	time.AfterFunc(rest, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.later = false
		if !s.closed && len(s.changed)+len(s.runs) > 0 {
			s.flush(nil)
		}
	})
}

// errNoHandler is a handler that is neither Go nor a graph.
var errNoHandler = errors.New("no such handler")

// renderRoot renders the whole page, with the nodes its overlay adds.
func (s *Session) renderRoot() *Node {
	s.pending = map[*Node]*region{}
	s.seen = map[string]bool{}
	r := &Render{s: s, deps: map[string]bool{}}
	root := s.page.Render(r)
	s.sweep("")
	if root == nil {
		root = N("mui.box", "root")
	}
	if o := r.Query(overlayQuery); o != nil {
		applyOverlay(root, o)
	}
	s.rootDeps = r.deps
	s.regions = s.pending
	s.pending = nil
	return s.prepare(root)
}

// prepare resolves bound props and puts an error box in place of every
// node that fails validation.
func (s *Session) prepare(n *Node) *Node {
	s.resolve(n)
	if problems := s.check(n); len(problems) > 0 {
		return ErrorNode(n.Key, problems)
	}
	for i, c := range n.Children {
		n.Children[i] = s.prepare(c)
	}
	for _, list := range n.Slots {
		for i, c := range list {
			list[i] = s.prepare(c)
		}
	}
	return n
}

func (s *Session) check(n *Node) []Problem {
	if s.o.Catalog == nil {
		return nil
	}
	shallow := *n
	shallow.Children, shallow.Slots = nil, nil
	problems := validate(s.o.Catalog, &shallow, false)
	c := s.o.Catalog[n.Type]
	if len(n.Children) > 0 && !c.Children {
		problems = append(problems, Problem{Message: n.Type + " takes no children"})
	}
	return problems
}

func (s *Session) resolve(n *Node) {
	for prop, src := range n.Bind {
		if v, ok := s.value(src); ok {
			if n.Props == nil {
				n.Props = map[string]any{}
			}
			n.Props[prop] = v
		}
	}
}

// value reads a binding's source; local ones are the browser's.
func (s *Session) value(src string) (any, bool) {
	switch {
	case len(src) > 6 && src[:6] == "state.":
		return getPath(s.state, src[6:]), true
	case len(src) > 6 && src[:6] == "query:":
		name, path := src[6:], ""
		for i := range name {
			if name[i] == '.' {
				name, path = name[:i], name[i+1:]
				break
			}
		}
		q := s.queries[name]
		if q == nil {
			return nil, true
		}
		return getPath(q.data, path), true
	}
	return nil, false
}

func anyRelated(deps map[string]bool, changed []string) bool {
	for d := range deps {
		for _, c := range changed {
			if related(d, c) {
				return true
			}
		}
	}
	return false
}

// update re-renders the regions whose reads changed and patches the
// bound props outside them.
func (s *Session) update() []Patch {
	changed := s.changed
	s.changed = nil
	if len(changed) == 0 || s.tree == nil {
		return nil
	}
	defer renders.Since(time.Now(), s.page.App)
	if anyRelated(s.rootDeps, changed) {
		next := s.renderRoot()
		patches := Diff(nil, s.tree, next)
		s.tree = next
		return patches
	}
	// The regions to render again, outermost first
	paths := map[*Node][]string{}
	s.tree.Walk(func(path []string, n *Node) {
		if s.regions[n] != nil {
			paths[n] = path
		}
	})
	var targets []*Node
	for n, reg := range s.regions {
		if _, ok := paths[n]; ok && anyRelated(reg.deps, changed) {
			targets = append(targets, n)
		}
	}
	slices.SortFunc(targets, func(a, b *Node) int { return len(paths[a]) - len(paths[b]) })
	var done [][]string
	var patches []Patch
	for _, old := range targets {
		path := paths[old]
		if slices.ContainsFunc(done, func(p []string) bool { return isPrefix(p, path) }) {
			continue
		}
		reg := s.regions[old]
		s.pending = map[*Node]*region{}
		s.seen = map[string]bool{}
		r := &Render{s: s, deps: map[string]bool{}}
		next := reg.fn(r)
		s.sweep(kpOf(append([]string{s.tree.Key}, path...)))
		if next == nil {
			next = N("mui.box", old.Key)
		}
		next.Key = old.Key
		if within := s.pending[next]; within != nil { // as Render.Region does
			maps.Copy(r.deps, within.deps)
		}
		s.pending[next] = &region{fn: reg.fn, deps: r.deps}
		next = s.prepare(next)
		old.Walk(func(_ []string, n *Node) { delete(s.regions, n) })
		for n, rg := range s.pending {
			s.regions[n] = rg
		}
		s.pending = nil
		if len(path) == 0 {
			s.tree = next
		} else if parent := s.tree.At(path[:len(path)-1]); parent != nil {
			for i, c := range parent.Children {
				if c == old {
					parent.Children[i] = next
				}
			}
		}
		patches = append(patches, Diff(path, old, next)...)
		done = append(done, path)
	}
	// Bound props elsewhere get props patches alone
	s.tree.Walk(func(path []string, n *Node) {
		if len(n.Bind) == 0 || slices.ContainsFunc(done, func(p []string) bool { return isPrefix(p, path) }) {
			return
		}
		var set map[string]any
		for prop, src := range n.Bind {
			if !slices.ContainsFunc(changed, func(c string) bool { return related(src, c) }) {
				continue
			}
			v, ok := s.value(src)
			if !ok || equalJSON(n.Props[prop], v) {
				continue
			}
			if n.Props == nil {
				n.Props = map[string]any{}
			}
			n.Props[prop] = v
			if set == nil {
				set = map[string]any{}
			}
			set[prop] = v
		}
		if set != nil {
			patches = append(patches, Patch{Op: "props", Path: path, Props: set})
		}
	})
	return patches
}

func isPrefix(prefix, path []string) bool {
	return len(prefix) <= len(path) && slices.Equal(prefix, path[:len(prefix)])
}
