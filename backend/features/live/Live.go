// Package live is the live core (documentation/Live.md): commands that
// commit events to JetStream, projectors that fold them into KV buckets,
// queries that are subscriptions, presence, and the one WebSocket per
// browser window that carries them. This package holds the types and the
// points features contribute to; natsd, bus, project, subscribe, presence
// and calls hold the machinery.
package live

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

// Log is the live core's logging and error builder.
var Log = logging.In("live")

// Commands is the live.command point: every command type the bus decides.
var Commands = extensions.NewPoint[Command]("live.command", "Commands: the only way objects change, each deciding events from the target's state")

// Projectors is the live.projector point: folds of event subjects into KV.
var Projectors = extensions.NewPoint[Projector]("live.projector", "Projectors: durable consumers that fold events into a KV projection")

// Queries is the live.query point: named reads that are subscriptions.
var Queries = extensions.NewPoint[Query]("live.query", "Queries: typed reads over projections, answered with a snapshot and then changes")

// Calls is the live.call point: requests answered with a stream of events.
var Calls = extensions.NewPoint[Call]("live.call", "Calls: requests over the live connection answered with a stream of events, such as a chat reply")

// Extensions is the live.extension point: frame handlers attached to every
// live connection, such as UI sessions and collaboration rooms.
var Extensions = extensions.NewPoint[Extension]("live.extension", "Live connection extensions: handle their own frames on every connection, such as ui.* and collab.*")

// Area names a stream: "def" (definitions), "rec" (records) or "app_<appId>".
type Area string

const (
	AreaDefinitions Area = "def"
	AreaRecords     Area = "rec"
	// AreaMemory is the changes commands make to people's Chronicles (forge
	// 77g-6). The entries themselves are in the database.
	AreaMemory Area = "mem"
)

// Kept is how long an area's stream keeps its events; 0 is forever. A
// memory somebody deletes must not stay in its history, so that one keeps
// no more than what taking a change back needs.
func (a Area) Kept() time.Duration {
	if a == AreaMemory {
		return 31 * 24 * time.Hour
	}
	return 0
}

// AppArea is the area of one application's own aggregates.
func AppArea(appID string) Area { return Area("app_" + appID) }

var token = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ValidToken reports whether s can be one subject token or key part.
func ValidToken(s string) bool { return token.MatchString(s) }

// StreamName is the JetStream stream of a tenant's area.
func StreamName(tenant uint64, area Area) string {
	return fmt.Sprintf("EVT_%d_%s", tenant, area)
}

// StreamSubjects is what a tenant's area stream holds.
func StreamSubjects(tenant uint64, area Area) string {
	return fmt.Sprintf("evt.%d.%s.>", tenant, area)
}

// Target is the object a command changes: its area, type and id.
type Target struct {
	Area Area   `json:"area"`
	Type string `json:"type"`
	ID   string `json:"id"`
}

// Key is the target's key in its projection, "<type>.<id>".
func (t Target) Key() string { return t.Type + "." + t.ID }

// Subject is the subject of one event on the target.
func (t Target) Subject(tenant uint64, event string) string {
	return fmt.Sprintf("evt.%d.%s.%s.%s.%s", tenant, t.Area, t.Type, t.ID, event)
}

// Subjects is every event subject of the target.
func (t Target) Subjects(tenant uint64) string { return t.Subject(tenant, "*") }

// TargetOf reads the target back from an event subject.
func TargetOf(subject string) (tenant uint64, t Target, event string, ok bool) {
	parts := strings.Split(subject, ".")
	if len(parts) != 6 || parts[0] != "evt" {
		return 0, Target{}, "", false
	}
	if _, err := fmt.Sscan(parts[1], &tenant); err != nil {
		return 0, Target{}, "", false
	}
	return tenant, Target{Area: Area(parts[2]), Type: parts[3], ID: parts[4]}, parts[5], true
}

// ActorMove is the actor of the events by which the server brings records
// from another tenant, or takes them away once they are there (forge
// 7t-1). They are old news in both tenants, so no app's trigger starts on
// them. It counts only on an event no user sent (Moved).
const ActorMove = "move"

// Moved tells whether the event only brought or took away what is moved
// between tenants.
func (e Event) Moved() bool {
	return e.Carried || e.Actor == ActorMove && e.UserID == 0 && e.AgentID == 0
}

// Event is a committed fact, as stored in the stream.
type Event struct {
	Type      string          `json:"type"` // the event name, the subject's last token
	Target    Target          `json:"target"`
	Data      json.RawMessage `json:"data,omitempty"`
	CommandID string          `json:"commandId"`
	// Command is the command type that committed it, as the bus knew it
	// (an installed app's <appId>.<name>), and App the app the request
	// was made for (forge 15c: a person's activity names both).
	Command   string `json:"command,omitempty"`
	App       string `json:"app,omitempty"`
	RequestID string `json:"requestId,omitempty"`
	UserID    uint64 `json:"userId,string,omitempty"`
	// Actor is who sent the command for the user, beside them: the chat.
	Actor string `json:"actor,omitempty"`
	// AgentID is the agent whose command it was (forge 07j), OnBehalfOf the
	// user its run acted for; UserID is then 0.
	AgentID    uint64    `json:"agentId,string,omitempty"`
	OnBehalfOf uint64    `json:"onBehalfOf,string,omitempty"`
	TenantID   uint64    `json:"tenantId,string"`
	Time       time.Time `json:"time"`
	// Carried is set on an event that was copied as it was from another
	// tenant, with its user and its time, when what it is about moved here
	// (forge 393m). No command sets it.
	Carried bool `json:"carried,omitempty"`
	// Batch is set on each event of a commit of several: they were
	// committed together, as one atomic batch.
	Batch *Batch `json:"batch,omitempty"`
	// Op is set on the first event of a definition command: the command as
	// an op of the operation log, with its inverse.
	Op *LoggedOp `json:"op,omitempty"`
	// Jobs is set on the first event of a commit whose command enqueued
	// background jobs (forge 07a): the commit's outbox, which the jobs
	// feature's outbox follower turns into jobs, so a job is enqueued if
	// and only if the command's events commit.
	Jobs []Job `json:"jobs,omitempty"`
	// Trace and Step are the request the commit was part of, and the step
	// of it (metrics.From), for a follower to carry on; from the message's
	// headers (HeaderTrace), and empty for an event read otherwise.
	Trace string `json:"-"`
	Step  string `json:"-"`
	// Set when read back from the stream.
	Stream string `json:"-"`
	Seq    uint64 `json:"-"`
}

// ForgetCommand is the command that deletes what was a person's own when
// their account is removed (forge 88k-9b). No app's trigger starts on it.
const ForgetCommand = "record.forget"

// Batch is an event's place in the atomic batch it was committed in: the
// batch's events are stored one after another, so the first is at the
// event's sequence less Index-1.
type Batch struct {
	Index int `json:"index"` // from 1
	Count int `json:"count"`
}

// Range is the stream sequences of the batch an event at seq is in.
func (b Batch) Range(seq uint64) (first, last uint64) {
	first = seq - uint64(b.Index-1)
	return first, first + uint64(b.Count) - 1
}

// Op is one command as the operation log keeps it and undo sends it: its
// type, its target's id and its arguments.
type Op struct {
	Command string          `json:"command"`
	Target  string          `json:"target"`
	Args    json.RawMessage `json:"args,omitempty"`
}

// OpInfo is what a definition command's Decide says about the op it
// decides (forge 06a): the ops that undo it, read from the state it decided
// against, or why it cannot be undone by ops; and the app its target
// belongs to.
type OpInfo struct {
	Inverse      []Op
	Irreversible string // set when no ops undo it: publish, install, import
	App          string // the target's app as decided, "" for a library part
}

// LoggedOp is an op as its first event carries it.
type LoggedOp struct {
	Command string `json:"command"`
	Target  string `json:"target"`
	// Type is the target's type when the event carrying the op is of
	// another (forge 393h-2: a game's op whose first event is a part's).
	Type string          `json:"type,omitempty"`
	Args json.RawMessage `json:"args,omitempty"`
	// App is the target's app when decided, else the app the client named
	// the request for (forge 06a question 4); "" for neither.
	App          string `json:"app,omitempty"`
	Inverse      []Op   `json:"inverse"`
	Irreversible string `json:"irreversible,omitempty"`
	// Decided is the target's sequence its state was read at.
	Decided uint64 `json:"decided"`
	// Undoes is the request this op's request undoes (forge 06b): its
	// ops are that request's inverses. A redo undoes an undo.
	Undoes string `json:"undoes,omitempty"`
	// Branch is the branch of its app it changed (forge 19a), "" for
	// main; Target is then the part's own id, and its events are on the
	// part's draft on that branch.
	Branch string `json:"branch,omitempty"`
	// Events is how many events the op committed, when it shares an
	// atomic batch with other ops (an undo's); 0 when the batch is its own.
	Events int `json:"events,omitempty"`
}

// TargetType is the type of the op's target, given the type of the event
// that carries it.
func (o LoggedOp) TargetType(event string) string {
	if o.Type != "" {
		return o.Type
	}
	return event
}

// Carried is the op with its target's type kept when the event that will
// carry it is of another.
func (o LoggedOp) Carried(target Target, events []NewEvent) *LoggedOp {
	if len(events) > 0 && events[0].Target != nil && events[0].Target.Type != target.Type {
		o.Type = target.Type
	}
	return &o
}

// Job is a background job a command enqueues (forge 07a): carried on the
// commit's first event and enqueued by the jobs feature once the events
// are stored, to run as the command's principal.
type Job struct {
	// ID is the job's id and idempotency key: a job with an id already
	// enqueued is not enqueued again.
	ID     string          `json:"id"`
	Graph  string          `json:"graph"`
	Inputs json.RawMessage `json:"inputs,omitempty"`
	Queue  string          `json:"queue,omitempty"`
	// Key, when set, runs the jobs with the same key one at a time, in
	// order (one mail account's syncs).
	Key   string    `json:"key,omitempty"`
	RunAt time.Time `json:"runAt,omitzero"`
	// App is the app whose installed version's copy of Graph runs, when
	// the enqueuing graph is an app's.
	App string `json:"app,omitempty"`
	// As is who the job runs as: the command's principal.
	As features.PrincipalRef `json:"as"`
	// WallSeconds, when set, is how long its run may last, in place of the
	// cognition section's maxWallSeconds (forge 49a-3: an agent's turn).
	WallSeconds int `json:"wallSeconds,omitempty"`
	// Workspace is the workspace the command was sent in, when a person
	// sent it in one (forge 16e-3): set by Enqueue.
	Workspace features.WorkspaceRef `json:"workspace,omitzero"`
}

// Outbox holds the jobs a decision enqueues, shared by the decision's
// copies.
type Outbox struct{ Jobs []Job }

// Logged reports whether a command is an op of the operation log: every
// definition command is (forge 06a question 3).
func (c Command) Logged() bool { return c.Area == AreaDefinitions }

// NewEvent is what a command's Decide returns.
type NewEvent struct {
	Type string
	Data any
	// Target, when set, is the event's target in place of the command's: a
	// command may change several targets in its own area, and their events
	// commit together or not at all.
	Target *Target
}

// Problem is why a command was rejected, in a form a model can act on.
type Problem struct {
	// Code, when set, is the rejection's error code in place of
	// command_rejected, such as record_changed.
	Code    string `json:"code,omitempty"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
}

// Decision is what a command decides on: the target's current projected
// state (nil when it has none) and the arguments.
type Decision struct {
	features.ServiceArgs
	Target Target
	State  json.RawMessage
	Args   json.RawMessage
	// Branch is the branch of the request's app the command is decided
	// on (forge 19a), "" for main: Target is the part's own id, State
	// and Read the parts as the branch has them.
	Branch string
	// Command is the command being decided (its type as the bus resolved
	// it, an installed app's <appId>.<name>), so what a command graph's
	// record writes decide can tell which command wrote them (forge 55a,
	// records.Access.Commands).
	Command string
	// Read is another target's state in a projection (nil when it has
	// none), for a command whose events change it: the commit then expects
	// it unchanged since, as it does the command's own target.
	Read func(projection string, t Target) (json.RawMessage, error)
	// Op is set for a definition command: Decide fills it with the
	// command's inverse and its target's app.
	Op *OpInfo
	// Outbox is set by the bus: the jobs Enqueue adds commit with the
	// events (forge 07a).
	Outbox *Outbox
}

// Enqueue adds a job to the commit's outbox: it is enqueued once the
// command's events are stored, and never if they are not. It reports
// false when the decision has no outbox (a decision made outside the bus).
func (d Decision) Enqueue(j Job) bool {
	if d.Outbox == nil {
		return false
	}
	if j.Workspace.ID == "" {
		j.Workspace = d.Meta.Workspace
	}
	d.Outbox.Jobs = append(d.Outbox.Jobs, j)
	return true
}

// Jobs are the jobs a decision enqueued.
func (d Decision) Jobs() []Job {
	if d.Outbox == nil {
		return nil
	}
	return d.Outbox.Jobs
}

// Undo sets the op's inverse, when the decision is logged.
func (d Decision) Undo(app string, ops ...Op) {
	if d.Op != nil {
		d.Op.App, d.Op.Inverse = app, ops
	}
}

// NoUndo marks the op as one no op undoes, when the decision is logged.
func (d Decision) NoUndo(app, why string) {
	if d.Op != nil {
		d.Op.App, d.Op.Irreversible = app, why
	}
}

// OpOf is an op of command on target with args given as a Go value.
func OpOf(command, target string, args any) Op {
	raw, _ := json.Marshal(args)
	return Op{Command: command, Target: target, Args: raw}
}

// Command is one command type. Its Descriptor's ID is the type, e.g.
// "counter.increment". Every command is also a tool (effect write).
type Command struct {
	extensions.Descriptor
	Title       string
	Description string            // for a model: what it does and when to use it
	Args        json.RawMessage   // the arguments' JSON Schema, an object
	Examples    []json.RawMessage // example arguments
	Events      []string          // the events it can commit
	Area        Area              // the target's area
	TargetType  string            // the target's type
	// TypeOf, when set, reads the target's type from the arguments, for a
	// command that serves many types: record.* take it from their entity.
	TypeOf func(args json.RawMessage) (string, *Problem)
	// TypeFor, when set, makes the target's type from the principal, for
	// state kept per person: a workspace's type is ws_<userId>, so one
	// person's keys are a pattern of their own and no one names another's
	// (forge 16a).
	TypeFor func(p features.Principal) string
	// NewTarget, when set, makes the target's id for a command sent
	// without one (a record made from Go or a tool). A browser that may
	// resend the command makes the id itself, so a resend is a duplicate.
	NewTarget func() string
	// NewTargetFor, when set, makes the target's id from the arguments for
	// a command sent without one, such as a prefab's id from its name.
	NewTargetFor func(args features.ServiceArgs, cmdArgs json.RawMessage) string
	// Holds, when set, names other targets the command's events always
	// change, such as a counter every create takes a number from: the bus
	// locks them with the command's own before deciding it, so commands of
	// this process on them do not conflict.
	Holds func(d Decision) []Target
	// Projection is the projector whose value is the target's state; ""
	// for a command that decides on state kept elsewhere (forge 77g-6: a
	// Chronicle's), given none.
	Projection string
	// Internal commands are sent only by the server, such as converting a
	// record when its field's type changes: they get no tool.
	Internal bool
	// NoTool commands get no tool though clients send them: their
	// arguments may hold what a tool call must not record, such as a
	// connection's secrets (forge 07c).
	NoTool bool
	// Guests may send it (forge 68d-1): a guest's command is refused
	// before authz unless its command is marked, so a command that forgets
	// a row rule still never reaches a guest. An installed app marks the
	// commands whose action a manifest role with guests: true holds.
	Guests bool
	// Action is the authz action it needs, checked on Resource (the
	// principal's tenant when nil).
	Action   string
	Resource func(p features.Principal, target Target) string
	// ResourceOf, when set, names the resource from the arguments too, in
	// place of Resource: a command whose right depends on what they name,
	// such as the project a field is added to (forge 57a). It is asked
	// before the arguments are checked, so it takes them as they come.
	ResourceOf func(args features.ServiceArgs, target Target, cmdArgs json.RawMessage) string
	// Decide returns the events to commit, or problems. It may run again
	// when another command committed on the target (or a target it read)
	// in between. Several events commit as one atomic batch.
	Decide func(d Decision) ([]NewEvent, []Problem)
	// Seal, when set, replaces what must never be stored in the arguments
	// before the command is decided and logged: a connection's secrets go
	// to the SecretStore and the arguments keep only references to them
	// (forge 07c). It runs after the authz and argument checks, once per
	// command (not again on a conflict); in a dry run Dry is set and it
	// must store nothing.
	Seal func(s Sealing) (json.RawMessage, *Problem)
	// NoBranch commands are refused on a branch (forge 19a): publishing,
	// which only main does.
	NoBranch bool
	// Report, when set, is what the command's tool returns after a commit
	// at seq, beside the sequence: a graph draft's problems, for example,
	// so a model sees what its change left to fix.
	Report func(args features.ServiceArgs, target Target, seq uint64) any
}

// ResourceFor is the resource Action is checked on for a command sent to t
// with cmdArgs, empty for the principal's tenant.
func (c Command) ResourceFor(args features.ServiceArgs, t Target, cmdArgs json.RawMessage) string {
	switch {
	case c.ResourceOf != nil:
		return c.ResourceOf(args, t, cmdArgs)
	case c.Resource != nil:
		return c.Resource(args.Principal, t)
	}
	return ""
}

// TargetFor is the target of the command p sent to id with args.
func (c Command) TargetFor(p features.Principal, id string, args json.RawMessage) (Target, *Problem) {
	t := Target{Area: c.Area, Type: c.TargetType, ID: id}
	if c.TypeFor != nil {
		t.Type = c.TypeFor(p)
	}
	if c.TypeOf != nil {
		typ, p := c.TypeOf(args)
		if p != nil {
			return t, p
		}
		if !ValidToken(typ) {
			return t, &Problem{Path: "args", Message: fmt.Sprintf("%q is not a valid target type", typ)}
		}
		t.Type = typ
	}
	return t, nil
}

// Position is how far a subscription has seen, as a sequence per stream.
type Position map[string]uint64

// Merge is p raised to every position in q.
func (p Position) Merge(q Position) Position {
	out := Position{}
	for k, v := range p {
		out[k] = v
	}
	for k, v := range q {
		if v > out[k] {
			out[k] = v
		}
	}
	return out
}

// Reached reports whether p has seen seq on stream.
func (p Position) Reached(stream string, seq uint64) bool { return p[stream] >= seq }

// CallRun is one running call.
type CallRun struct {
	features.ServiceArgs // Ctx is cancelled by the client's cancel frame
	Args                 json.RawMessage
	Connection           string // the live connection it came over
	// Emit sends one event of the call's stream.
	Emit func(event string, data any)
}

// Call is a request answered with a stream of events; Run returns when the
// stream ends, with a failure's response or nil.
type Call struct {
	extensions.Descriptor
	Title       string
	Description string
	Run         func(c CallRun) *features.ServiceResponse
	// Guests may make it (forge 68d-1), as Command.Guests.
	Guests bool
	// Model is whether a connected program may make it (forge 77g-1); one
	// that says nothing is refused.
	Model ModelUse
}

// Conn is what a live connection offers its extensions.
type Conn interface {
	ID() string
	Args() features.ServiceArgs // the connection's principal and context
	Send(frame any)
	// SendBinary sends a binary frame on a channel the extension opened.
	SendBinary(channel uint32, payload []byte)
	// OnBinary routes the connection's binary frames on channel to fn.
	OnBinary(channel uint32, fn func(payload []byte))
	CloseChannel(channel uint32)
	// ArgsFor is the args a frame naming tenant runs with (forge 68d-1): a
	// member's connection's own, whatever it names; on a guest's
	// connection the guest's in that tenant, refused (not_a_guest) where
	// they are no guest.
	ArgsFor(tenant string) (features.ServiceArgs, *features.ServiceResponse)
}

// Extension handles its own frame types on every connection. Attach is
// called once per connection; the handler gets the raw frame of each type
// it lists, and Close when the connection ends.
type Extension struct {
	extensions.Descriptor
	Frames []string
	Attach func(c Conn) ConnHandler
	// Guests attaches it to guests' connections too (forge 68d-1); their
	// frames then name a tenant, read with Conn.ArgsFor.
	Guests bool
}

// ConnHandler is an extension's state on one connection.
type ConnHandler interface {
	Handle(frameType string, raw json.RawMessage)
	Close()
}

// Sealing is what a command's Seal is given.
type Sealing struct {
	features.ServiceArgs
	Target Target
	Args   json.RawMessage
	// Dry is set in a sandboxed run: nothing may be stored.
	Dry bool
}

// Headers of an event's message naming the request that committed it
// (forge 72e-1).
const (
	HeaderTrace = "Axiom-Trace"
	HeaderStep  = "Axiom-Step"
	// HeaderWorkspace is the workspace the person was in who asked for the
	// change (forge 16e-4), a features.WorkspaceRef's text; none when it was
	// asked for in no workspace.
	HeaderWorkspace = "Axiom-Workspace"
)
