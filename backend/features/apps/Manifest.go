// Package apps is what an application is (forge 05, documentation/Apps.md):
// a manifest of pages, navigation, editor kinds, entity types, commands,
// queries, roles, settings and triggers, checked whole by CheckManifest.
// Its draft, changed only by app.* commands, is apps/manifests; the tools
// that read it are apps/tools.
package apps

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/logging"
)

// Log is the apps' logging and error builder.
var Log = logging.In("apps")

// Manifest is an application: what it shows, what it stores and who may
// do what in it. Its parts (prefabs, graphs, entity types) live where they
// always do, with the owner app:<id>; the manifest names them by id.
type Manifest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Icon        string `json:"icon,omitempty"`
	Description string `json:"description,omitempty"`
	// Home is the route the app opens on; empty is its first page's.
	Home string `json:"home,omitempty"`
	// Frame is the prefab that wraps every page (prefab.<id>); empty is
	// the default frame, a navigation rail and a header.
	Frame       string       `json:"frame,omitempty"`
	Pages       []Page       `json:"pages"`
	Nav         []NavItem    `json:"nav"`
	EditorKinds []EditorKind `json:"editorKinds"`
	// Entities are the entity types the app uses: its own (owner
	// app:<id>), the tenant's shared ones, and those of the apps it
	// requires.
	Entities []string  `json:"entities"`
	Commands []Command `json:"commands"`
	Queries  []Query   `json:"queries"`
	Roles    []Role    `json:"roles"`
	Settings Settings  `json:"settings"`
	Triggers []Trigger `json:"triggers"`
	// Connectors are scripted connector types (forge 07d): contracts
	// implemented in blueprints, installed as <appId>.<name>.
	Connectors []Connector `json:"connectors"`
	// Tools are tools the app gives the model (forge 07j), installed as
	// <appId>.<name>.
	Tools []Tool `json:"tools"`
	// Projectors are projections the app keeps from its records' events
	// (forge 26d-1), read as app.<appId>.<name>.
	Projectors []Projector `json:"projectors"`
	// Ephemeral are topics of signals never stored, such as typing (forge
	// 26d-1).
	Ephemeral []Ephemeral `json:"ephemeral"`
	// Panels are views the app places in other apps' pages (forge 40f).
	Panels []Panel `json:"panels"`
	// Phone is how the app is laid out on a phone (forge 87a-1); nil
	// draws its pages compactly in its own frame.
	Phone    *Phone   `json:"phone,omitempty"`
	Requires Requires `json:"requires"`
	// Reach are entity actions (entity:supTeam.read), any one of which a
	// person needs to be offered the app (forge 60d-3); when left out,
	// reading any of its own types' records, or of those of the app it is
	// built on. It decides who sees the app and opens its
	// pages; its records are guarded by roles as ever.
	Reach   []string `json:"reach,omitempty"`
	Version int      `json:"version"` // the published version; 0 in a draft never published
}

// DefaultFrame is the prefab an app that names no frame is framed by:
// Forge's starter App frame (forge 05d question 2). Without it, a plain
// frame drawn by the runtime.
const DefaultFrame = "appFrame"

// FrameSlot is the frame's slot the current page goes in.
const FrameSlot = "page"

// Page is a route to a prefab. The route's params (/task/:id) become the
// prefab's props.
type Page struct {
	Route  string `json:"route"`
	Prefab string `json:"prefab"`
	Title  string `json:"title,omitempty"`
	// Description is what the page shows and who it is for, for a model
	// (forge 06d).
	Description string `json:"description,omitempty"`
	// Guests may open it (forge 68d-1); a guest's UI session of any other
	// page is refused before it opens.
	Guests bool `json:"guests,omitempty"`
}

// NavItem is one entry of the frame's navigation.
type NavItem struct {
	Title string `json:"title"`
	Route string `json:"route"`
	Icon  string `json:"icon,omitempty"`
}

// EditorKind is a page that opens as its own top-level workbench tab. Its
// title and subject are templates over the page's data ({record.title}).
type EditorKind struct {
	Kind    string   `json:"kind"`
	Page    string   `json:"page"` // a page's route
	Title   string   `json:"title"`
	Icon    string   `json:"icon,omitempty"`
	Subject *Subject `json:"subject,omitempty"`
	// Params are more params a link may give the tab beyond its page's
	// route's, passed to the page's prefab as props when given (forge 18f:
	// a Blackboards citation opening a space at a board and branch).
	Params []string `json:"params,omitempty"`
}

// Subject is what the chat's workbench context says an editor-kind tab
// shows.
type Subject struct {
	Type  string `json:"type,omitempty"`
	Label string `json:"label,omitempty"`
	// ID is what the chat is told in place of the record's id, a template
	// over the page's data like Label, for a record whose id is a secret
	// (forge 74d-1: a shop order's id opens its buyer's page, so the chat
	// is given "{record.number}"). Presence keeps the record's own.
	ID string `json:"id,omitempty"`
	// Details are more of what the tab shows, by name, each a template over
	// the page's data like Label, also reading the page prefab's state
	// (forge 7p-6: Mail's thread tab gives {account: "{record.account}",
	// message: "{state.message}"}); one that fills empty is left out.
	Details map[string]string `json:"details,omitempty"`
}

// Command is one of the app's own commands, beyond the record.* ones every
// entity type has: the command graph that decides it, and the action a
// role needs to send it.
type Command struct {
	Type        string `json:"type"`
	Graph       string `json:"graph"`
	Action      string `json:"action,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

// Query is one of the app's named data.query graphs.
type Query struct {
	Name        string `json:"name"`
	Graph       string `json:"graph"`
	Description string `json:"description,omitempty"`
	// Guests may subscribe to it (forge 68d-1); its graph must then read
	// only what a guest's row rules allow.
	Guests bool `json:"guests,omitempty"`
	// Day makes the query a section of My day (099-120).
	Day *DaySection `json:"day,omitempty"`
}

// Role becomes a custom role in a tenant the app is installed in (forge
// 05c). Its row rules are per entity type, expressions over record and
// principal.
type Role struct {
	ID          string `json:"id"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	// Actions are entity:<id>.<read|create|update|delete|*> on the app's
	// own entity types.
	Actions  []string          `json:"actions"`
	RowRules map[string]string `json:"rowRules,omitempty"`
	// Installer marks the role whoever installs the app is given; without
	// one, it is the first role.
	Installer bool `json:"installer,omitempty"`
	// AgentWarning is shown when someone grants the role to an agent, in the
	// Share dialog (forge 7p-4: Mail sender lets an agent act on mail from
	// anyone who can write to the account).
	AgentWarning string `json:"agentWarning,omitempty"`
	// Guests lets a guest of the tenant hold the role (forge 26j-4a): a
	// guest may hold an app's role only when its app says it suits
	// outsiders.
	Guests bool `json:"guests,omitempty"`
	// Members gives the role to every member of the tenant without a grant
	// (forge 26l-2a: the People app's Member, so everyone reads profiles);
	// guests hold it only when Guests is set too.
	Members bool `json:"members,omitempty"`
	// Apps gives the role to every app installed in the tenant without a
	// grant (forge 26l-5: the People app's reader, so that planning and
	// booking pages, which run as their app, go by people's hours). Give it
	// only what every member may read.
	Apps bool `json:"apps,omitempty"`
	// AppRuns lets the app's own triggers and jobs run an agent that holds
	// the role (forge 49e-3: the Assignments app wakes a parent's agent
	// when a child on another agent ends). Only agents holding it are
	// reached, never others, and each run stays held to the agent's grants.
	AppRuns bool `json:"appRuns,omitempty"`
	// ByApp marks a role the app grants itself, on one record (a mailbox's
	// member), or holds itself, so it is not offered for a group, whose
	// roles hold on the whole tenant (forge 88c).
	ByApp bool `json:"byApp,omitempty"`
}

// Settings become the configuration section app.<id> when the app is
// installed (forge 05c).
type Settings struct {
	Schema   map[string]any `json:"schema,omitempty"` // a JSON Schema object
	Defaults map[string]any `json:"defaults,omitempty"`
}

// Trigger is background work the app runs while installed (forge 07a):
// its app.trigger graph, started by the graph's event node (On event, On
// record changed, On schedule) as the app's own principal. A trigger
// without a graph is only declared.
type Trigger struct {
	ID          string `json:"id"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	// Graph is the app's own app.trigger graph it runs.
	Graph string `json:"graph,omitempty"`
	// Queue is the job queue its runs go to; default when empty.
	Queue  string         `json:"queue,omitempty"`
	Config map[string]any `json:"config,omitempty"`
	// Needs are optional apps the trigger runs only while they are
	// installed, beside those its graphs' entity types show (forge 40g).
	Needs []string `json:"needs,omitempty"`
}

// Connector is a scripted connector type (forge 07d): it implements
// contracts defined in Go with one connector.op graph per operation, and
// is installed into the tenant's registry as <appId>.<name>, source
// scripted, beside the builtin types.
type Connector struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	// Contracts are id@version, one version of each.
	Contracts []string `json:"contracts"`
	// Settings is the connections' settings schema, in Configuration's
	// schema language; fields marked secret go to the SecretStore.
	Settings json.RawMessage `json:"settings,omitempty"`
	// Operations map an operation's id to the app's own connector.op
	// graph that answers it, for every contract named that has it. An
	// operation left out answers notSupported.
	Operations map[string]string `json:"operations"`
	// Watch is the app's own connector.op graph run by the event source
	// on the connection's poll interval, for a type that polls something;
	// empty when the app's triggers raise its events.
	Watch string `json:"watch,omitempty"`
}

// TypeID is a connector's installed type id: <appId>.<name>.
func (c Connector) TypeID(app string) string { return app + "." + c.Name }

// ConnectorGraphs are the graphs a manifest's connectors name, in order.
func (m Manifest) ConnectorGraphs() []string {
	var out []string
	for _, c := range m.Connectors {
		for _, op := range slices.Sorted(maps.Keys(c.Operations)) {
			if g := c.Operations[op]; g != "" && !slices.Contains(out, g) {
				out = append(out, g)
			}
		}
		if c.Watch != "" && !slices.Contains(out, c.Watch) {
			out = append(out, c.Watch)
		}
	}
	return out
}

// Requires is what must be in a tenant before the app installs there.
type Requires struct {
	// Primitives are component ids (mui.table) or families (mui).
	Primitives []string `json:"primitives,omitempty"`
	Apps       []string `json:"apps,omitempty"`
	// OptionalApps are apps it uses when they are installed (forge 40g):
	// its parts may name theirs as they name a required app's, it installs
	// without them, and a trigger that needs one runs only while it is
	// installed (Version.TriggerNeeds).
	OptionalApps []string `json:"optionalApps,omitempty"`
}

// Uses tells whether the app may name the parts of the app: one it
// requires or uses when installed.
func (r Requires) Uses(app string) bool {
	return slices.Contains(r.Apps, app) || slices.Contains(r.OptionalApps, app)
}

// Optional tells whether the app is one this app uses only when installed.
func (r Requires) Optional(app string) bool {
	return slices.Contains(r.OptionalApps, app) && !slices.Contains(r.Apps, app)
}

// Normalize gives a manifest's lists empty slices rather than null.
func Normalize(m *Manifest) {
	if m.Pages == nil {
		m.Pages = []Page{}
	}
	if m.Nav == nil {
		m.Nav = []NavItem{}
	}
	if m.EditorKinds == nil {
		m.EditorKinds = []EditorKind{}
	}
	if m.Entities == nil {
		m.Entities = []string{}
	}
	if m.Commands == nil {
		m.Commands = []Command{}
	}
	if m.Queries == nil {
		m.Queries = []Query{}
	}
	if m.Roles == nil {
		m.Roles = []Role{}
	}
	for i := range m.Roles {
		if m.Roles[i].Actions == nil {
			m.Roles[i].Actions = []string{}
		}
	}
	if m.Triggers == nil {
		m.Triggers = []Trigger{}
	}
	if m.Tools == nil {
		m.Tools = []Tool{}
	}
	if m.Projectors == nil {
		m.Projectors = []Projector{}
	}
	for i := range m.Projectors {
		if m.Projectors[i].Entities == nil {
			m.Projectors[i].Entities = []string{}
		}
	}
	if m.Ephemeral == nil {
		m.Ephemeral = []Ephemeral{}
	}
	if m.Panels == nil {
		m.Panels = []Panel{}
	}
	if m.Connectors == nil {
		m.Connectors = []Connector{}
	}
	for i := range m.Connectors {
		if m.Connectors[i].Contracts == nil {
			m.Connectors[i].Contracts = []string{}
		}
		if m.Connectors[i].Operations == nil {
			m.Connectors[i].Operations = map[string]string{}
		}
	}
}

// Owner is the owner an app's parts carry.
func Owner(appID string) string { return "app:" + appID }

// ForGuests tells whether a role marked guests: true holds the action
// (forge 68d-1: such a command is usable by guests).
func (m Manifest) ForGuests(action string) bool {
	entity, acts, ok := EntityAction(action)
	if !ok {
		return false
	}
	for _, r := range m.Roles {
		if !r.Guests {
			continue
		}
		for _, a := range r.Actions {
			if e, held, ok := EntityAction(a); ok && e == entity && len(acts) == 1 && slices.Contains(held, acts[0]) {
				return true
			}
		}
	}
	return false
}

// Bundle tells whether the app is only a bundle of others: it
// requires apps and has no parts of its own (forge 88a). Installed, it has
// no page, so no icon; its apps have theirs.
func (m Manifest) Bundle() bool {
	return len(m.Requires.Apps) > 0 &&
		len(m.Pages)+len(m.EditorKinds)+len(m.Entities)+len(m.Commands)+len(m.Queries)+len(m.Roles)+
			len(m.Triggers)+len(m.Connectors)+len(m.Tools)+len(m.Projectors)+len(m.Ephemeral)+len(m.Panels) == 0
}
