package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Apps is the ui.app point: the applications contributed in Go. The
// tenant's installed ones come from ui.appSource.
var Apps = extensions.NewPoint[App]("ui.app", "Applications rendered by the server inside the workbench")

// Pages is the ui.page point: pages an application can open.
var Pages = extensions.NewPoint[Page]("ui.page", "Server-rendered pages: a render function, its queries and its handlers")

// EditorKinds is the ui.editorKind point: pages that open as their own
// top-level workbench tab, keyed by an id.
var EditorKinds = extensions.NewPoint[EditorKind]("ui.editorKind", "Application pages that open as their own top-level workbench tab")

// AppSources is the ui.appSource point: where apps installed by manifest
// come from (forge 05d), beside those contributed in Go.
var AppSources = extensions.NewPoint[AppSource]("ui.appSource", "Applications installed per tenant, whose pages and editor kinds ui resolves when asked")

// AppSource gives a tenant's installed apps, their editor kinds and their
// pages (apps/installs for manifest apps).
type AppSource struct {
	extensions.Descriptor
	// Apps are the apps installed in the principal's tenant and their
	// editor kinds.
	Apps func(args features.ServiceArgs) ([]App, []EditorKind)
	// Page resolves a page id ("<appId>/<page>"): mine is false when the
	// id is not one of its apps'; err says why an app of its has no such
	// page now (uninstalled, or the page removed by an upgrade).
	Page func(args features.ServiceArgs, id string) (page Page, mine bool, err error)
	// Changed tells when the tenant's apps change, until ctx ends.
	Changed func(ctx context.Context, tenant uint64) <-chan struct{}
}

// App is one application. Its Descriptor's ID is the app id, e.g. "tasks".
type App struct {
	extensions.Descriptor
	Title       string
	Description string
	Icon        string // a Material icon name, e.g. "waving_hand"
	// Reach is what a user needs to use it, any one of them; none is
	// everyone who may read the UI. The Apps section shows it by them.
	Reach []Reach
	// Version, InstalledAt and UpdatedAt are an installed app's here (forge
	// 89k); a Go app has none.
	Version                int
	InstalledAt, UpdatedAt time.Time
}

// Reach is an action on a resource below the tenant ("app:tasks/entity:task"),
// or on the tenant when Resource is empty.
type Reach struct {
	Action   string `json:"action"`
	Resource string `json:"resource,omitempty"`
}

// EditorKind is one kind of top-level tab. Its Descriptor's ID is
// "app:<appId>:<kind>"; "main" is the app's own tab.
type EditorKind struct {
	extensions.Descriptor
	App   string
	Kind  string
	Title string
	Icon  string
	Page  string // the page it shows, "<appId>/<page>"
}

// KindID is an editor kind's id.
func KindID(app, kind string) string { return "app:" + app + ":" + kind }

// QueryRef is a query a page holds while open, named for its bindings.
// Bind binds params to view state: param name → "state.<path>". When the
// state changes, the session subscribes again with the new params (a
// state value of nil leaves the param as Params has it).
type QueryRef struct {
	Query  string
	Params any
	Bind   map[string]string
	// Members holds it only in a member's session (forge 68g-2): a guest's
	// never opens it, and it reads as nothing there
	Members bool
	// Service holds it as the tenant's service principal (forge 68g-2): a
	// guest's session reads the prefab definitions of the page it may open
	// this way, never anything a person owns
	Service bool
}

// Subject is what a page's tab reports to the workbench context. Object,
// when set, is the presence object ("<type>.<id>") its viewers are in.
type Subject struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	Label  string `json:"label"`
	Object string `json:"object,omitempty"`
	// Details are more of what it shows, by name (forge 7p-6: an app's
	// thread tab gives its account and selected message), as plain text.
	Details map[string]string `json:"details,omitempty"`
	// Route is the page of its app it is on, such as /project/42, so that
	// another version of the app can be opened there (forge 97c-2).
	Route string `json:"route,omitempty"`
}

// Page is one page. Its Descriptor's ID is "<appId>/<page>".
type Page struct {
	extensions.Descriptor
	App         string
	Title       string
	Description string
	// Action is the authz action opening it needs on the tenant.
	Action string
	// Queries are the queries the page binds to, by name ("query:<name>").
	Queries func(params json.RawMessage) map[string]QueryRef
	// Subject is what its tab is showing, from the params.
	Subject func(params json.RawMessage) Subject
	// Setup runs each time a session opens, before the page's queries
	// open: for what the page needs to exist, such as an app's entity
	// types. A failure fails the opening.
	Setup func(h *Handle) error
	// OnOpen sets up the view state of a new session.
	OnOpen func(h *Handle) error
	// Render returns the page's tree. It reads view state and query data
	// through r, and wraps independent parts in r.Region, so a change
	// re-renders only the regions that read it.
	Render   func(r *Render) *Node
	Handlers map[string]func(h *Handle) error
	// Guests may open it (forge 68d-1); a guest's session of any other
	// page is refused before it opens.
	Guests bool
	// Dry runs its handlers and logic as dry runs (forge 04c): graphs in
	// their drafts, and commands shown as dryRun actions, never sent.
	Dry bool
	// Drafts renders every prefab in its draft and runs graphs in their
	// drafts, but sends its commands: an app's draft run by its authors
	// (forge 05f question 3).
	Drafts bool
	// Branch is the app's branch a draft run runs (forge 19b): its
	// prefabs, graphs and manifest as the branch has them. Main when zero.
	Branch live.Branch

	// An installed app's page (forge 05d):
	// Reach replaces Action: opening needs any one of them.
	Reach []Reach
	// Pins are the prefab versions it renders, nested instances too: an
	// instance naming no version renders the pinned one.
	Pins map[string]int
	// Graph is a graph its prefabs name, as its app version copied it
	// (a cognition.Graph); found is false for one it did not copy.
	Graph func(id string) (graph any, found bool)
	// AppCommands and AppQueries are the app's own commands and queries,
	// by the name the app uses → their name on the live core
	// (task.reassign → tasks.task.reassign).
	AppCommands map[string]string
	AppQueries  map[string]string
	// Heading is the tab's title and subject as the page's data has them,
	// sent again when they change; nil keeps Title and Subject.
	Heading func(r *Render) (string, *Subject)
	// Navigate goes to a route of the app (the Navigate node, a frame's
	// navigate event); nil sends the browser a navigate action instead.
	Navigate func(h *Handle, route string) error
	// Stale reports that the app was upgraded since the session opened:
	// its next event reopens it (ui_page_changed).
	Stale func() bool
	// Upgraded reports that another version of the app is installed than
	// the session opened with, and gives a channel closed when that may
	// have changed: an open page follows an upgrade without waiting for
	// its next event (forge 97a-1).
	Upgraded func() (next <-chan struct{}, upgraded bool)
	// Framed is drawn in its app's frame, which shows its title and
	// presence: the tab shows no header of its own.
	Framed bool

	prefab string // a PrefabPage's prefab: it has no tree overlay
}

// AppPage is a page whose root is the prefab instance build returns (an
// app's frame around its current page, forge 05d): its props, events
// (handled by the page's Handlers), slots and pinned version are the
// node's. Set the Descriptor, App and Title.
func AppPage(build func(r *Render) *Node) Page {
	return Page{prefab: "-", Render: func(r *Render) *Node {
		n := build(r)
		if n == nil {
			return nil
		}
		e := &evaluator{s: r.s}
		return e.instance(r, &scope{}, n, nil, "")
	}}
}

// HostedPage is AppPage for a page another app's page hosts (an app's
// panel, forge 40f): the host gives the same params to every panel, so the
// root prefab takes those of them it declares and the rest are dropped.
func HostedPage(build func(r *Render) *Node) Page {
	return Page{prefab: "-", Render: func(r *Render) *Node {
		n := build(r)
		if n == nil {
			return nil
		}
		e := &evaluator{s: r.s, hosted: true}
		return e.instance(r, &scope{}, n, nil, "")
	}}
}

// appID is the app the page belongs to: its App, else the first part of
// its id ("<appId>/<page>"); "" for a draft run (the app id draft is
// reserved).
func (p Page) appID() string {
	app := p.App
	if app == "" {
		app, _, _ = strings.Cut(p.ID, "/")
	}
	if !live.ValidToken(app) || app == "draft" {
		return ""
	}
	return app
}

// Command is a command type as the live core knows it: an app's own
// commands are scoped by the app.
func (p Page) Command(typ string) string {
	if live, ok := p.AppCommands[typ]; ok {
		return live
	}
	return typ
}

// Query is a query name as the live core knows it.
func (p Page) Query(name string) string {
	if live, ok := p.AppQueries[name]; ok {
		return live
	}
	return name
}

// Commander decides commands for handlers (the live bus).
type Commander interface {
	Execute(args features.ServiceArgs, c CommandRequest) ([]live.Problem, *features.ServiceResponse)
}

// CommandRequest is a command a handler sends: its id, type, target,
// arguments, the request of the event that sent it (so a click and the
// commands it caused share one), and the page's app (forge 15c).
type CommandRequest struct {
	ID      string
	Type    string
	Target  string
	Request string
	App     string
	Args    json.RawMessage
}

// Action is a client action: an effect only the browser can perform.
type Action struct {
	Type string `json:"type"` // toast, navigate, openEditor, openLink, focus, download, copy, confirm, rename, dryRun, share, close
	// openLink: a workbench:<type>/<id>?<where> link in URL, opened by the
	// browser's subject openers (forge 15b)
	Message  string `json:"message,omitempty"`
	Severity string `json:"severity,omitempty"` // toast: success, info, warning, error
	// openEditor
	Kind     string          `json:"kind,omitempty"`
	ID       string          `json:"id,omitempty"`
	Name     string          `json:"name,omitempty"`
	HelpText string          `json:"helpText,omitempty"`
	Params   json.RawMessage `json:"params,omitempty"`
	// focus: the field Name of the record ID of the entity type Kind, where
	// a doc.markdown editor of it is shown (forge 099-051)
	// navigate, download, copy
	Page     string   `json:"page,omitempty"`
	Path     []string `json:"path,omitempty"`
	URL      string   `json:"url,omitempty"`
	Text     string   `json:"text,omitempty"`
	FileName string   `json:"fileName,omitempty"`
	// confirm: the answer is posted to Handler with {confirmed}
	Handler string `json:"handler,omitempty"`
	// share: the Share dialog on Resource (a record's path, forge 07j),
	// titled Name
	Resource string `json:"resource,omitempty"`
	// dryRun: a command a dry run did not send, as Name (its type), ID
	// (its target) and Params (its args)
	// toast: a button labelled Label that posts Payload to Handler while
	// the toast is shown, for Duration milliseconds (forge 07o: Undo send)
	Label    string         `json:"label,omitempty"`
	Payload  map[string]any `json:"payload,omitempty"`
	Duration int            `json:"duration,omitempty"`
	// navigate: the app whose main tab the route opens in, when the page
	// cannot go there itself (an app's panel in another app's page, forge
	// 40f)
	App string `json:"app,omitempty"`
}

// Handle is what a handler gets: the event's payload, the session's view
// state, commands and client actions. A prefab instance's handlers and
// logic see its own state, props and queries (forge 04b).
type Handle struct {
	features.ServiceArgs
	Payload map[string]any
	Params  json.RawMessage
	s       *Session
	request string
	actions []Action
	inst    *instance      // the prefab instance it runs for, if one
	gone    map[string]any // an unmounted instance's last state, read only
	depth   int            // events raised on the way here
	rounds  int            // times it went on by itself (GoOn)
}

// State reads view state at a dotted path: an instance's own.
func (h *Handle) State(path string) any {
	switch {
	case h.gone != nil:
		return getPath(h.gone, path)
	case h.inst != nil:
		return getPath(h.s.state, h.inst.scoped(path))
	}
	return getPath(h.s.state, path)
}

// Set changes view state at a dotted path; regions and props that read it
// are patched after the handler. An unmounted instance's is gone.
func (h *Handle) Set(path string, v any) {
	switch {
	case h.gone != nil:
		return
	case h.inst != nil:
		path = h.inst.scoped(path)
	}
	setPath(h.s.state, path, v)
	h.s.changed = append(h.s.changed, "state."+path)
}

// HandlerName is what an action names to run the handler called name: the
// running prefab instance's own handler (its graphs' name), else name, a
// graph id.
func (h *Handle) HandlerName(name string) string {
	if h.inst == nil || h.inst.prefab.Graphs[name] == "" {
		return name
	}
	return InstanceHandler(h.inst.kp, name)
}

// Prop reads the instance's props at a dotted path; nil outside a prefab.
func (h *Handle) Prop(path string) any {
	if h.inst == nil {
		return nil
	}
	return getPath(h.inst.props, path)
}

// Held is the data of a query the instance declares, as it holds it.
func (h *Handle) Held(name string) any {
	if h.inst == nil {
		return nil
	}
	if q := h.s.queries[h.inst.queries[name]]; q != nil {
		return q.data
	}
	return nil
}

// maxRaise bounds events raised from handler to handler.
const maxRaise = 16

// Raise raises one of the instance's declared events: the handler its
// user's on maps it to runs at once, with the payload, in the user's scope
// (forge 04b question 3). An event nobody handles does nothing.
func (h *Handle) Raise(event string, payload map[string]any) error {
	inst := h.inst
	if inst == nil {
		return fmt.Errorf("Raise event runs only in a prefab")
	}
	if _, ok := inst.prefab.Events[event]; !ok {
		return fmt.Errorf("%s declares no event %q", inst.prefab.Name, event)
	}
	o, ok := inst.on[event]
	if !ok || h.gone != nil {
		return nil
	}
	if h.depth >= maxRaise {
		return fmt.Errorf("events were raised %d times in a row", maxRaise)
	}
	all := maps.Clone(o.Payload)
	if all == nil {
		all = map[string]any{}
	}
	maps.Copy(all, payload)
	if inst.parent == nil {
		// The page's own instances (an app's frame and its page, forge
		// 05d) raise to the page's handlers; others' go nowhere
		fn := h.s.page.Handlers[o.Handler]
		if fn == nil {
			return nil
		}
		up := &Handle{ServiceArgs: h.ServiceArgs, Payload: all, Params: h.Params, s: h.s, request: h.request, depth: h.depth + 1, rounds: h.rounds}
		err := fn(up)
		h.actions = append(h.actions, up.actions...)
		return err
	}
	up := &Handle{ServiceArgs: h.ServiceArgs, Payload: all, Params: h.Params, s: h.s, request: h.request, inst: inst.parent, depth: h.depth + 1, rounds: h.rounds}
	err := h.s.runInstanceHandler(up, o.Handler)
	h.actions = append(h.actions, up.actions...)
	if errors.Is(err, errNoHandler) {
		return fmt.Errorf("%s has no handler %s for %s's %s", inst.parent.prefab.Name, o.Handler, inst.prefab.Name, event)
	}
	return err
}

// Subscribe keeps a query's data at a path of the instance's state while
// it is mounted: Subscribe to records in prefab.logic graphs. Subscribing
// the same path again with other params replaces it.
func (h *Handle) Subscribe(path, query string, params any) error {
	inst := h.inst
	if inst == nil || h.gone != nil || h.s.instances[inst.kp] != inst {
		return fmt.Errorf("Subscribe runs only in a mounted prefab")
	}
	if path == "" || query == "" {
		return fmt.Errorf("Subscribe needs a state path and a query")
	}
	held := inst.kp + "#sub:" + path
	ref := QueryRef{Query: h.s.page.Query(query), Params: params}
	if q := h.s.queries[held]; q != nil && q.ref.Query == query && string(h.s.boundParams(ref)) == string(q.params) {
		return nil
	}
	if p, _ := h.s.holdAs(inst, held, ref, inst.scoped(path)); p != nil {
		return fmt.Errorf("%s", p.Message)
	}
	inst.subs[path] = held
	return nil
}

// Value reads the event's payload at a dotted path.
func (h *Handle) Value(path string) any { return getPath(h.Payload, path) }

// Page is the page the handler runs on.
func (h *Handle) Page() Page { return h.s.page }

// String reads a payload value as a string.
func (h *Handle) String(name string) string {
	s, _ := h.Payload[name].(string)
	return s
}

// Command sends a command as the session's user; its effect comes back
// through the page's queries like anyone else's. A dry page's is not sent
// but shown, as a dryRun action.
func (h *Handle) Command(typ, target string, args any) ([]live.Problem, *features.ServiceResponse) {
	typ = h.s.page.Command(typ)
	raw, _ := json.Marshal(args)
	if h.s.page.Dry {
		h.Do(Action{Type: "dryRun", Name: typ, ID: target, Params: raw})
		return nil, nil
	}
	problems, fail := h.s.o.Commander.Execute(h.ServiceArgs, CommandRequest{ID: "ui-" + newID(), Type: typ, Target: target, Request: h.request, App: h.s.page.appID(), Args: raw})
	if len(problems) == 0 && fail == nil && h.s.o.Send != nil {
		sent := SentFrame{Type: "ui.sent", Session: h.s.id, Command: typ, Target: target}
		if len(raw) <= maxSentArgs {
			sent.Args = raw
		}
		h.s.o.Send(sent)
	}
	return problems, fail
}

// Query reads a query's result once, now, as the handle's principal: for
// a decision, never for what the page shows, which it binds.
func (h *Handle) Query(query string, params any) (any, *features.ServiceResponse) {
	if h.s.o.Subs == nil {
		return nil, h.Fail(http.StatusServiceUnavailable, Log.Code("no_queries").New("there are no queries"))
	}
	raw, _ := json.Marshal(params)
	data, _, fail := h.s.o.Subs.Once(h.ServiceArgs, h.s.page.Query(query), raw)
	return data, fail
}

// Dry is whether the handle runs in a dry page, whose graphs run in their
// drafts.
func (h *Handle) Dry() bool { return h.s.page.Dry }

// Drafts is whether the handle's graphs run in their drafts: a dry page,
// or an app's draft run.
func (h *Handle) Drafts() bool { return h.s.page.Dry || h.s.page.Drafts }

// Branch is the app's branch the handle's page runs (forge 19b).
func (h *Handle) Branch() live.Branch { return h.s.page.Branch }

// onBranch is args reading definitions on the page's branch, so graphs
// run in their drafts run the branch's.
func (s *Session) onBranch(args features.ServiceArgs) features.ServiceArgs {
	if !s.page.Branch.IsMain() {
		args.Ctx = live.WithBranch(args.Context(), s.page.Branch)
	}
	return args
}

// Do adds a client action. A navigate action on an app's page goes to
// the route in the page itself (forge 05d).
func (h *Handle) Do(a Action) {
	if a.Type == "navigate" && h.s.page.Navigate != nil {
		if err := h.s.page.Navigate(&Handle{ServiceArgs: h.ServiceArgs, Params: h.Params, s: h.s, request: h.request}, a.Page); err != nil {
			h.Toast("error", err.Error())
		}
		return
	}
	if a.Type == "navigate" && a.App == "" {
		a.App = h.s.page.appID()
	}
	h.actions = append(h.actions, a)
}

// Toast shows a message.
func (h *Handle) Toast(severity, message string) {
	h.Do(Action{Type: "toast", Severity: severity, Message: message})
}

// OpenEditor opens a page of the app as its own top-level tab, of the
// editor kind app:<appId>:<kind>.
func (h *Handle) OpenEditor(kind, id, name, helpText string, params any) {
	raw, _ := json.Marshal(params)
	full := KindID(h.s.page.App, kind)
	if strings.HasPrefix(kind, "app:") {
		full = kind // another app's kind, app:mail:thread (forge 40f)
	}
	h.Do(Action{Type: "openEditor", Kind: full, ID: id, Name: name, HelpText: helpText, Params: raw})
}

// Share opens the Share dialog on a resource, such as one record's path
// (forge 07j), for a page's Share button.
func (h *Handle) Share(resource, title string) {
	h.Do(Action{Type: "share", Resource: resource, Name: title})
}

// Render is what a render function reads through, so the session knows
// which region reads what.
type Render struct {
	s    *Session
	deps map[string]bool
}

// Params are the page's parameters.
func (r *Render) Params() json.RawMessage { return r.s.params }

// Principal is the viewer.
func (r *Render) Principal() features.Principal { return r.s.principal }

// State reads view state at a dotted path.
func (r *Render) State(path string) any {
	r.deps["state."+path] = true
	return getPath(r.s.state, path)
}

// Query reads a held query's data, at an optional dotted path.
func (r *Render) Query(name string, path ...string) any {
	r.deps["query:"+name] = true
	q := r.s.queries[name]
	if q == nil {
		return nil
	}
	if len(path) == 0 {
		return q.data
	}
	return getPath(q.data, path[0])
}

// Region renders an independent part of the page: when what fn read
// changes, only it is rendered again. Its root's key must be key.
func (r *Render) Region(key string, fn func(r *Render) *Node) *Node {
	inner := &Render{s: r.s, deps: map[string]bool{}}
	n := fn(inner)
	if n == nil {
		n = N("mui.box", key)
	}
	n.Key = key
	// A region whose node is an inner region's (a prefab whose template's
	// root is another prefab) renders it again, so it reads what that reads
	if within := r.s.pending[n]; within != nil {
		maps.Copy(inner.deps, within.deps)
	}
	r.s.pending[n] = &region{fn: fn, deps: inner.deps}
	return n
}

// Instance is a mounted prefab instance's data, for a heading: its props
// under "props" and each query it declares by name. Nil when none is
// mounted at that key path.
func (r *Render) Instance(kp string) map[string]any {
	inst := r.s.instances[kp]
	if inst == nil {
		return nil
	}
	out := map[string]any{"props": inst.props}
	for name, held := range inst.queries {
		r.deps["query:"+held] = true
		if q := r.s.queries[held]; q != nil {
			out[name] = q.data
		}
	}
	return out
}
