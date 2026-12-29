// Package livenodes is the live core's Cognition node family and graph
// kinds (forge 002-Blueprints, documentation/Blueprints.md): command graphs
// decide a command's events, data.query graphs are live queries,
// server.action graphs run server logic that changes data only by sending
// commands, and app.trigger graphs (their kind and events only, until
// forge 007-Email) react to events in the background. A published command
// or query graph is found by the bus and the subscriptions through
// CommandFor and QueryFor, so it is a command or a query like any other.
package livenodes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/presence"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
)

var log = live.Log.Tags("nodes")

// Kinds.
const (
	KindCommand = "command"
	KindAction  = "server.action"
	KindQuery   = "data.query"
	KindTrigger = "app.trigger"
	// KindProjector folds one record event into an app projector's value
	// (forge 26d-1).
	KindProjector = "projector"
	// KindConnectorOp is a scripted connector's operation graph (forge
	// 07d), registered by connectors/scripted; nodes allowed in actions
	// that a connector operation may use name it too.
	KindConnectorOp = "connector.op"
)

// Event node types.
const (
	OnCommand = "live.onCommand"
	OnQuery   = "live.onQuery"
	// OnFold starts a projector graph with the state and the event.
	OnFold = "live.onFold"
)

// Deps are what the nodes and resolvers need, made after the registry.
type Deps struct {
	Engine        *engine.Engine
	Bus           *bus.Bus
	Subscriptions *subscribe.Subscriptions
	Store         live.Store
	Presence      *presence.Presence
}

// Sender sends commands for a graph's Send command nodes: a UI session's
// handle as its user, or, for actions, the bus.
type Sender interface {
	Command(typ, target string, args any) ([]live.Problem, *features.ServiceResponse)
}

// CommandHost is a command graph's host: the events its Emit event nodes
// decide and the problems its Reject nodes give.
type CommandHost struct {
	Events   []live.NewEvent `json:"events"`
	Problems []live.Problem  `json:"problems"`
	// Decision is what the command decides on, for nodes that change other
	// targets (records' write nodes); nil in a test run.
	Decision *live.Decision `json:"-"`
}

// Read is a projected value a query graph read. With Pattern, Key is a
// key pattern ("task.*"): the graph runs again, debounced, when any key
// matching it changes.
type Read struct {
	Projector string `json:"projector"`
	Key       string `json:"key"`
	Pattern   bool   `json:"pattern,omitempty"`
	// Checked, with Seq the value's sequence when it was read (0 when
	// absent), lets the watch see a change folded between the read and the
	// watch's start: a key's first entry at another sequence runs the
	// query again (Read projection sets them; a projector started by the
	// read itself, such as an app's, folds right after it, forge 26d-4).
	Checked bool   `json:"-"`
	Seq     uint64 `json:"-"`
	// Concerns, of a pattern, tells of a changed value whether the run would
	// read something else now; nil for always.
	Concerns func(*live.Entry) bool `json:"-"`
}

// watched is what a read is followed by: the same for every run's.
type watched struct {
	projector, key string
	pattern        bool
}

func (r Read) watched() watched { return watched{r.Projector, r.Key, r.Pattern} }

// patternDebounce is how long a query graph that read a key pattern waits
// for more changes before it runs again.
var patternDebounce = 100 * time.Millisecond

// maxDebounce is the longest it waits, however slow it is to answer.
const maxDebounce = 2 * time.Second

// updater is a store that can watch changes without the current keys, and
// say how far a projector has folded.
type updater interface {
	Updates(ctx context.Context, tenant uint64, projector, pattern string) (<-chan *live.Entry, error)
	Folded(ctx context.Context, tenant uint64, projector string) (live.Position, error)
}

// QueryHost is a data.query graph's host: what it read, which the query
// watches to run it again.
type QueryHost struct {
	Reads []Read        `json:"reads"`
	Pos   live.Position `json:"-"`
	// RerunAt is when the answer changes with the clock alone (Rerun at,
	// forge 26l-2b): the query runs again then, though nothing it read
	// changed. Zero when it does not.
	RerunAt time.Time `json:"rerunAt,omitempty"`
}

// rerunMin keeps a query whose rerun time has already passed from
// running again in a tight loop.
var rerunMin = time.Second

// TestSender is a test run's sender: it records commands, never sends them.
type TestSender struct {
	Sent []map[string]any `json:"commands"`
}

// Command records the command.
func (t *TestSender) Command(typ, target string, args any) ([]live.Problem, *features.ServiceResponse) {
	t.Sent = append(t.Sent, map[string]any{"command": typ, "target": target, "args": args})
	return nil, nil
}

// busSender sends as the run's principal.
type busSender struct {
	args features.ServiceArgs
	bus  *bus.Bus
}

func (b busSender) Command(typ, target string, args any) ([]live.Problem, *features.ServiceResponse) {
	raw, _ := json.Marshal(args)
	r := bus.Request{ServiceArgs: b.args, ID: "bp-" + strconv.FormatUint(features.NewTSID(), 10), Type: typ, Target: target, Args: raw}
	if b.args.Principal.Kind == features.PrincipalUser && b.args.Meta.RoundID != 0 {
		// An app's tool, called in a chat round: the chat sent it, as it sends
		// a command that is a tool itself, so it is no gesture of the person's
		// (their recent activity leaves it out; forge 73c-1)
		r.Actor = "chat"
	}
	var res bus.Result
	if dry := bus.DryOf(b.args.Context()); dry != nil {
		res = dry.Execute(r) // a sandboxed run (forge 06f)
	} else {
		res = b.bus.Execute(r)
	}
	if res.Common.Code >= 300 {
		return res.Problems, &res.Common
	}
	return nil, nil
}

// CommandGraphID is the id of the graph defining command typ.
func CommandGraphID(typ string) string { return "cmd-" + strings.ReplaceAll(typ, ".", "-") }

// QueryGraphID is the id of the graph defining query typ.
func QueryGraphID(typ string) string { return "qry-" + strings.ReplaceAll(typ, ".", "-") }

// CommandSpec is a command graph's spec: the command it defines.
type CommandSpec struct {
	Command     string          `json:"command"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Args        json.RawMessage `json:"args,omitempty"`
	Area        string          `json:"area"` // "app_<appId>", "rec" or "def"
	TargetType  string          `json:"targetType"`
	Projection  string          `json:"projection"` // the projector whose value is the target's state
	Action      string          `json:"action"`     // the authz action it needs
	Events      []string        `json:"events,omitempty"`
}

// QuerySpec is a data.query graph's spec: the query it defines.
type QuerySpec struct {
	Query       string          `json:"query"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Params      json.RawMessage `json:"params,omitempty"`
	Action      string          `json:"action"`
}

const commandSpecSchema = `{"type":"object","properties":{
  "command":{"type":"string","description":"The command type it defines, e.g. counter.reset; the graph's id is cmd-<type with - for .>"},
  "title":{"type":"string"},"description":{"type":"string","description":"For a model: what it does and when to use it"},
  "args":{"type":"object","description":"The args' JSON Schema"},
  "area":{"type":"string","description":"The stream of its target: app_<appId>, rec or def"},
  "targetType":{"type":"string"},"projection":{"type":"string","description":"The projector whose value is the target's state"},
  "action":{"type":"string","description":"The authz action it needs, e.g. counter.write"},
  "events":{"type":"array","items":{"type":"string"}}},
  "required":["command","title","description","area","targetType","projection","action"]}`

const querySpecSchema = `{"type":"object","properties":{
  "query":{"type":"string","description":"The query it defines, e.g. counter.value; the graph's id is qry-<query with - for .>"},
  "title":{"type":"string"},"description":{"type":"string","description":"For a model: what it returns"},
  "params":{"type":"object","description":"The params' JSON Schema"},
  "action":{"type":"string","description":"The authz action it needs, e.g. counter.read"}},
  "required":["query","title","description","action"]}`

func specOf[T any](raw json.RawMessage) (T, error) {
	var s T
	if len(raw) == 0 {
		return s, fmt.Errorf("the graph has no spec")
	}
	err := json.Unmarshal(raw, &s)
	return s, err
}

// tracing is how a graph's runs are traced (Blueprints question 4): fully
// while it is open in an editor, else only when they fail.
func tracing(args features.ServiceArgs, d Deps, graphID string) string {
	if d.Presence != nil && d.Presence.Here(args.Context(), args.Principal.TenantID, "graph."+graphID) {
		return engine.TraceAll
	}
	return engine.TraceFailures
}

// Limits for a command graph, which runs inside the commit and decides
// again on a conflict, so it must be quick. Its steps keep it so; its time
// is for a busy server, where a command cut off is a press that did
// nothing (part 97h-1).
var commandLimits = &engine.Limits{MaxSteps: 200, MaxWallMs: 10_000, MaxLoop: 200}

// Limits for a query graph, which holds nothing up: on a busy server it
// may take its time (part 97h-1).
var queryLimits = &engine.Limits{MaxSteps: 200, MaxWallMs: 10_000, MaxLoop: 200}

// queryTries is how many times in a row a query may run out of time before
// its subscription ends.
const queryTries = 6

// again is how long a query that ran out of time n times in a row waits
// before it is asked again: 1, 2, 4… s, at most 15.
func again(n int) time.Duration { return min(time.Second<<(n-1), 15*time.Second) }

// inputs are an event's outputs: the fields of obj at the top level, and
// obj itself under name.
func inputs(name string, raw json.RawMessage, extra cognition.Values) cognition.Values {
	in := cognition.Values{}
	var obj any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &obj)
	}
	if m, ok := obj.(map[string]any); ok {
		for k, v := range m {
			in[k] = v
		}
	} else {
		obj = map[string]any{}
	}
	in[name] = obj
	for k, v := range extra {
		in[k] = v
	}
	return in
}

// CommandFor is the command a tenant's published command graph defines,
// for the bus's Resolve.
func CommandFor(deps func() Deps) func(args features.ServiceArgs, typ string) (live.Command, bool) {
	return func(args features.ServiceArgs, typ string) (live.Command, bool) {
		d := deps()
		id := CommandGraphID(typ)
		g, ok := d.Engine.Graph(args, id)
		if !ok || g.Kind != KindCommand {
			return live.Command{}, false
		}
		spec, err := specOf[CommandSpec](g.Spec)
		if err != nil || spec.Command != typ {
			return live.Command{}, false
		}
		return commandOf(d, id, spec, nil, nil), true
	}
}

// Decide decides a command by running its command graph: g, or the
// published graph id names when g is nil (an installed app runs the
// version it pinned).
func Decide(d Deps, dec live.Decision, typ, id string, g *cognition.Graph) ([]live.NewEvent, []live.Problem) {
	return DecideObserved(d, dec, typ, id, g, nil)
}

// Observer adjusts a command graph's run and hears how it ended, for a
// test of the graph that reports its trace (forge 06f).
type Observer struct {
	Tune   func(args *engine.RunArgs)
	Result engine.Result
	Err    error
}

// DecideObserved is Decide with an observer, which may be nil. The
// graph's reads see its own writes so far (forge 06f): a record it
// creates, then updates, is read as created.
func DecideObserved(d Deps, dec live.Decision, typ, id string, g *cognition.Graph, o *Observer) ([]live.NewEvent, []live.Problem) {
	var state any
	if dec.State != nil {
		_ = json.Unmarshal(dec.State, &state)
	}
	host := &CommandHost{Decision: &dec}
	if read := dec.Read; read != nil && d.Bus != nil {
		over, folded := d.Bus.NewOverlay(), 0
		dec.Read = func(projection string, t live.Target) (json.RawMessage, error) {
			for ; folded < len(host.Events); folded++ {
				ne := host.Events[folded]
				e := live.Event{Type: ne.Type, Target: dec.Target, UserID: dec.Principal.UserID, TenantID: dec.Principal.TenantID, Time: time.Now().UTC()}
				if ne.Target != nil {
					e.Target = *ne.Target
				}
				e.Data, _ = json.Marshal(ne.Data)
				if err := over.Apply(e, read); err != nil {
					return nil, err
				}
			}
			if v, ok := over.Get(projection, t.Key()); ok {
				return v, nil
			}
			return read(projection, t)
		}
	}
	args := engine.RunArgs{ServiceArgs: dec.ServiceArgs, GraphID: id, Graph: g, Event: OnCommand, Trigger: "command:" + typ,
		Inputs: inputs("args", dec.Args, cognition.Values{"state": state, "target": dec.Target.ID}),
		Host:   host, Trace: tracing(dec.ServiceArgs, d, id), Limits: commandLimits}
	if o != nil && o.Tune != nil {
		o.Tune(&args)
	}
	res, err := d.Engine.Run(args)
	if o != nil {
		o.Result, o.Err = res, err
	}
	if err != nil {
		return nil, []live.Problem{{Message: "the command graph failed: " + err.Error(), Fix: "see its run in the graph's Log Viewer"}}
	}
	if len(host.Problems) > 0 {
		return nil, host.Problems
	}
	return host.Events, nil
}

// CommandOf is the command a command graph defines, decided by g itself,
// such as a draft under test (forge 06f).
func CommandOf(d Deps, id string, g *cognition.Graph, o *Observer) (live.Command, error) {
	if g.Kind != KindCommand {
		return live.Command{}, fmt.Errorf("%s is a %s graph, not a command graph", id, g.Kind)
	}
	spec, err := specOf[CommandSpec](g.Spec)
	if err != nil {
		return live.Command{}, fmt.Errorf("%s's spec is not valid: %v", id, err)
	}
	return commandOf(d, id, spec, g, o), nil
}

func commandOf(d Deps, id string, spec CommandSpec, g *cognition.Graph, o *Observer) live.Command {
	typ := spec.Command
	return live.Command{
		Descriptor: extensions.Descriptor{ID: typ, Source: "graph:" + id}, Title: spec.Title, Description: spec.Description,
		Args: spec.Args, Events: spec.Events, Area: live.Area(spec.Area), TargetType: spec.TargetType, Projection: spec.Projection, Action: spec.Action,
		Decide: func(dec live.Decision) ([]live.NewEvent, []live.Problem) {
			return DecideObserved(d, dec, typ, id, g, o)
		},
	}
}

// QueryFor is the query a tenant's published query graph defines, for the
// subscriptions' Resolve: it runs the graph, then again whenever a value it
// read changes or the graph is published again.
func QueryFor(deps func() Deps) func(args features.ServiceArgs, typ string) (live.Query, bool) {
	return func(args features.ServiceArgs, typ string) (live.Query, bool) {
		d := deps()
		id := QueryGraphID(typ)
		g, ok := d.Engine.Graph(args, id)
		if !ok || g.Kind != KindQuery {
			return live.Query{}, false
		}
		spec, err := specOf[QuerySpec](g.Spec)
		if err != nil || spec.Query != typ {
			return live.Query{}, false
		}
		return live.Query{
			Descriptor: extensions.Descriptor{ID: typ, Source: "graph:" + id}, Title: spec.Title, Description: spec.Description,
			Params: spec.Params, Action: spec.Action,
			Model: live.ModelMay,
			Run: func(f live.Feed) error {
				return RunQuery(f, d, QueryRun{ID: id, Watch: Read{Projector: "cognition.published", Key: "graph." + id}})
			},
		}, true
	}
}

// QueryRun is how a query graph runs for one subscription.
type QueryRun struct {
	ID string // the graph's id
	// Graph, when set, is the graph to run, read again before each run (an
	// installed app's pinned version); an error ends the subscription.
	// When it is another version than the last run's, the subscription
	// takes a fresh snapshot.
	Graph func() (*cognition.Graph, error)
	// Watch runs it again when it changes, beside what the graph read:
	// the graph published again, or the app upgraded.
	Watch Read
}

// RunQuery runs a query graph for a subscription: once for its snapshot,
// then again whenever a value it read or q.Watch changes. A run that ran out
// of time on a busy server is tried again, its subscribers keeping what they
// have: an error would end the subscription, and leave the page as it was.
func RunQuery(f live.Feed, d Deps, q QueryRun) error {
	id := q.ID
	first := true
	version := 0
	late := 0 // how many runs in a row ran out of time
	var sent []byte
	w := newWatcher(f)
	defer w.close()
	for {
		var g *cognition.Graph
		if q.Graph != nil {
			var err error
			if g, err = q.Graph(); err != nil {
				return err
			}
			if !first && g.Version != version {
				first = true // another version: a fresh snapshot
			}
			version = g.Version
		}
		host := &QueryHost{Pos: live.Position{}}
		began := time.Now()
		res, err := d.Engine.Run(engine.RunArgs{ServiceArgs: f.Args(), GraphID: id, Graph: g, Event: OnQuery, Trigger: "query",
			Inputs: inputs("params", f.Params(), nil), Host: host, Trace: tracing(f.Args(), d, id), Limits: queryLimits})
		if err != nil && res.OutOfTime && late+1 < queryTries {
			late++
			select {
			case <-time.After(again(late)):
				continue
			case <-f.Context().Done():
				return nil
			}
		}
		if err != nil {
			return err
		}
		late = 0
		took := time.Since(began)
		value := res.Outputs["result"]
		raw, _ := json.Marshal(value)
		switch {
		case first:
			f.Snapshot(value, host.Pos)
		case bytes.Equal(raw, sent):
			f.Change(live.Reached, host.Pos)
		default:
			f.Change(live.Delta{Op: "replace", Value: raw}, host.Pos)
		}
		first, sent = false, raw
		// Run again when what it read changes, or what q watches
		if err := w.follow(append(host.Reads, q.Watch), host.Pos); err != nil {
			return err
		}
		// Or when the answer changes with the clock (Rerun at)
		var clock <-chan time.Time
		if !host.RerunAt.IsZero() {
			clock = time.After(max(time.Until(host.RerunAt), rerunMin))
		}
		if !w.wait(clock, host.Pos, took) {
			return nil
		}
	}
}

// watcher follows what a query graph read, from run to run: a watch stays
// open while the runs go on reading it, so a change during a run is seen,
// and a run costs no new watches (forge 72f-2). What it hears is judged only
// between runs, by what the last one read.
type watcher struct {
	f        live.Feed
	open     map[watched]context.CancelFunc
	tests    map[watched][]func(*live.Entry) bool // whether a change matters; none for always
	heard    chan heard
	stale    bool // what the last run read changed before it was followed
	debounce bool // a pattern is among what it follows
}

type heard struct {
	at    watched
	entry *live.Entry
}

func newWatcher(f live.Feed) *watcher {
	return &watcher{f: f, open: map[watched]context.CancelFunc{}, heard: make(chan heard)}
}

func (w *watcher) close() {
	for _, stop := range w.open {
		stop()
	}
}

// matters reports whether the last run would read something else now.
func (w *watcher) matters(h heard) bool {
	if w.open[h.at] == nil {
		return false // heard before it stopped being read
	}
	tests := w.tests[h.at]
	return len(tests) == 0 || slices.ContainsFunc(tests, func(concerns func(*live.Entry) bool) bool { return concerns(h.entry) })
}

// wait returns when the query is to run again: what it read changed, or
// clock rang; false when nobody follows it any more. A change that does not
// matter to it is told as reached, together with those that follow it.
func (w *watcher) wait(clock <-chan time.Time, pos live.Position, took time.Duration) bool {
	done := w.f.Context().Done()
	var passed <-chan time.Time
	for !w.stale {
		select {
		case <-done:
			return false
		case <-clock:
			w.drain()
			return true
		case <-passed:
			w.f.Change(live.Reached, pos)
			passed = nil
		case h := <-w.heard:
			if w.matters(h) {
				w.stale = true
				break
			}
			pos = pos.Merge(h.entry.Value.Position())
			if passed == nil {
				passed = time.After(patternDebounce)
			}
		}
	}
	w.stale = false
	if w.debounce {
		// A query slow to answer runs at most half the time, so many of them
		// on a busy server fall behind rather than fill it
		select {
		case <-time.After(min(max(patternDebounce, took), maxDebounce)):
		case <-done:
			return false
		}
	}
	w.drain()
	return true
}

// drain forgets the changes so far: a run about to start reads them.
func (w *watcher) drain() {
	for {
		select {
		case <-w.heard:
		default:
			return
		}
	}
}

// follow watches what a run that had seen pos read, and no longer what
// only earlier runs did.
func (w *watcher) follow(reads []Read, pos live.Position) error {
	tenant := w.f.Args().Principal.TenantID
	now := map[watched]bool{}
	always := map[watched]bool{}
	w.tests = map[watched][]func(*live.Entry) bool{}
	var patterns []string // the projectors of the patterns not yet followed
	w.debounce = false
	for _, r := range reads {
		at := r.watched()
		w.debounce = w.debounce || r.Pattern
		// Read several times: a change matters when it does to any of them
		switch {
		case r.Concerns == nil:
			always[at] = true
			delete(w.tests, at)
		case !always[at]:
			w.tests[at] = append(w.tests[at], r.Concerns)
		}
		if now[at] {
			continue
		}
		now[at] = true
		if w.open[at] != nil {
			continue
		}
		ctx, stop := context.WithCancel(w.f.Context())
		var entries <-chan *live.Entry
		var err error
		updates := false // an updates-only watch sends no marker after the current keys
		if u, ok := w.f.Store().(updater); ok && r.Pattern {
			entries, err = u.Updates(ctx, tenant, r.Projector, r.Key)
			updates = true
			patterns = append(patterns, r.Projector)
		} else {
			entries, err = w.f.Store().Watch(ctx, tenant, r.Projector, r.Key)
		}
		if err != nil {
			stop()
			return err
		}
		w.open[at] = stop
		go func() {
			started := updates
			for e := range entries {
				if e == nil {
					started = true
					continue
				}
				seq := e.Value.Seq
				if e.Deleted {
					seq = 0
				}
				if started || (r.Checked && seq != r.Seq) {
					select {
					case w.heard <- heard{at, e}:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}
	for at, stop := range w.open {
		if !now[at] {
			stop()
			delete(w.open, at)
		}
	}
	// A pattern's watch started after the run read: a change folded in
	// between shows as the projector being past what the run saw
	slices.Sort(patterns)
	for _, projector := range slices.Compact(patterns) {
		folded, err := w.f.Store().(updater).Folded(w.f.Context(), tenant, projector)
		if err != nil {
			continue
		}
		for stream, seq := range folded {
			if !pos.Reached(stream, seq) {
				w.stale = true
			}
		}
	}
	return nil
}

// Send sends a command as a node of x's run does (forge 35c-1): through
// the host when it sends for the run (a UI session's handle, a test's
// sender), else through b as the run's principal, or the run's sandbox.
func Send(x *cognition.Exec, b *bus.Bus, typ, target string, args any) ([]live.Problem, *features.ServiceResponse) {
	if sender, ok := x.Host.(Sender); ok {
		return sender.Command(typ, target, args)
	}
	if b == nil && bus.DryOf(x.Context()) == nil {
		return nil, x.Fail(503, log.Code("no_bus").New("there is no command bus"))
	}
	return busSender{args: x.ServiceArgs, bus: b}.Command(typ, target, args)
}

// SendTogether sends several commands as one atomic commit, as the run's
// principal (forge 74b-2): all of them or none. In a sandboxed run they are
// decided in turn, those before a refused one staying decided there. A page
// and a preview send one command at a time, each its own gesture, so a host
// that sends for the run is refused, except a test's, which records them.
func SendTogether(x *cognition.Exec, b *bus.Bus, ops []live.Op) ([]live.Problem, *features.ServiceResponse) {
	if t, ok := x.Host.(*TestSender); ok {
		for _, op := range ops {
			t.Command(op.Command, op.Target, op.Args)
		}
		return nil, nil
	}
	if _, ok := x.Host.(Sender); ok {
		return nil, x.Fail(http.StatusBadRequest, log.Code("not_together").New("a page sends one command at a time: send them together from a job"))
	}
	if dry := bus.DryOf(x.Context()); dry != nil {
		for i, op := range ops {
			problems, fail := (busSender{args: x.ServiceArgs}).Command(op.Command, op.Target, op.Args)
			if fail != nil {
				for j := range problems {
					problems[j].Path = strings.TrimSuffix(fmt.Sprintf("ops.%d.%s", i, problems[j].Path), ".")
				}
				return problems, fail
			}
		}
		return nil, nil
	}
	if b == nil {
		return nil, x.Fail(http.StatusServiceUnavailable, log.Code("no_bus").New("there is no command bus"))
	}
	res := b.Transact(bus.Request{ServiceArgs: x.ServiceArgs, ID: "bp-" + strconv.FormatUint(features.NewTSID(), 10)}, ops, false)
	if res.Common.Code >= 300 {
		return res.Problems, &res.Common
	}
	return nil, nil
}
