// Package ops is the operation log (forge 06a, documentation/Apps.md ›
// Built in slice 38): every definition command is an op, whose first
// event carries its arguments, its request, its actor and its inverse. The
// ops.log projection folds them into one entry per op, keyed by the app it
// belongs to and its sequence; ops.list reads them by app, request and
// principal, grouped by request; Replay sends an app's ops into another
// tenant.
package ops

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/themes"
)

var log = apps.Log.Tags("ops")

// Projector is the operation log's projection.
const Projector = "ops.log"

// NoApp is the key part of ops on parts that belong to no app.
const NoApp = "_"

// Entry is one op in the log.
type Entry struct {
	Seq        uint64          `json:"seq"`     // the sequence it committed at: its last event's
	Decided    uint64          `json:"decided"` // its target's sequence when it was decided
	Command    string          `json:"command"`
	TargetType string          `json:"targetType"`
	Target     string          `json:"target"`
	Args       json.RawMessage `json:"args,omitempty"`
	App        string          `json:"app,omitempty"`
	Request    string          `json:"request"`
	CommandID  string          `json:"commandId"`
	Principal  uint64          `json:"principal,string"`
	Actor      string          `json:"actor,omitempty"`
	// Inverse is the ops that undo it, in order; Irreversible says why
	// there are none.
	Inverse      []live.Op `json:"inverse"`
	Irreversible string    `json:"irreversible,omitempty"`
	// Undoes is the request this op's request undoes (forge 06b).
	Undoes string `json:"undoes,omitempty"`
	// Branch is the app's branch it changed (forge 19a), "" for main.
	Branch string    `json:"branch,omitempty"`
	Time   time.Time `json:"time"`
	// Summary is the op in a few words, given by ops.list (forge 06c)
	Summary string `json:"summary,omitempty"`
}

// Request is one request's ops, oldest first.
type Request struct {
	ID        string    `json:"id"`
	App       string    `json:"app,omitempty"`
	Principal uint64    `json:"principal,string"`
	Actor     string    `json:"actor,omitempty"`
	Seq       uint64    `json:"seq"`  // its last op's
	Time      time.Time `json:"time"` // its last op's
	Ops       []Entry   `json:"ops"`
	// Summary is the request in a few words, given by ops.list (forge 06c)
	Summary string `json:"summary,omitempty"`
}

// Log is the ops.list query's result: requests, newest first.
type Log struct {
	Requests []Request `json:"requests"`
}

// keyOf is an op's key: its app and the sequence of its first event.
func keyOf(e live.Event) string {
	if e.Op == nil {
		return ""
	}
	app := e.Op.App
	if app == "" {
		app = NoApp
	}
	return fmt.Sprintf("%s.%012d", app, e.Seq)
}

func fold(f live.Fold) (json.RawMessage, error) {
	e := f.Event
	seq := e.Seq
	switch {
	case e.Op.Events > 0:
		// One of several ops in a batch (an undo's): its own events end it
		seq = e.Seq + uint64(e.Op.Events) - 1
	case e.Batch != nil:
		_, seq = e.Batch.Range(e.Seq)
	}
	return json.Marshal(Entry{
		Seq: seq, Decided: e.Op.Decided, Command: e.Op.Command, TargetType: e.Op.TargetType(e.Target.Type), Target: e.Op.Target, Args: e.Op.Args,
		App: e.Op.App, Request: e.RequestID, CommandID: e.CommandID, Principal: principalOf(e), Actor: e.Actor,
		Inverse: e.Op.Inverse, Irreversible: e.Op.Irreversible, Undoes: e.Op.Undoes, Branch: e.Op.Branch, Time: e.Time,
	})
}

// Params are ops.list's parameters.
type Params struct {
	App       string `json:"app,omitempty"`
	Request   string `json:"request,omitempty"`
	Principal uint64 `json:"principal,string,omitempty"`
	After     uint64 `json:"after,omitempty"` // only ops committed after this sequence
	// Scope keeps the ops in an undo scope (forge 06c): an editor's
	// Activity tab on one prefab, graph or entity type
	Scope string `json:"scope,omitempty"`
	scope *Scope
	// Branch keeps one branch's ops (forge 19a): main for main's.
	Branch string `json:"branch,omitempty"`
}

func (p Params) keeps(e Entry) bool {
	if p.Branch != "" && e.Branch != strings.TrimPrefix(p.Branch, live.Main) {
		return false
	}
	return (p.Request == "" || e.Request == p.Request) && (p.Principal == 0 || e.Principal == p.Principal) && e.Seq > p.After && (p.scope == nil || p.scope.Has(e))
}

func (p Params) pattern() string {
	switch {
	case p.App != "":
		return p.App + ".*"
	case p.scope != nil && p.scope.Kind == "app":
		return p.scope.ID + ".*"
	}
	return ">"
}

// Contribute registers the ops.log projector and the ops.list query.
func Contribute(reg *extensions.Registry) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: Projector, Source: "apps"}, Title: "The operation log",
		Description: "Every definition command as an op, keyed <app>.<sequence> (_ for none): {seq, decided, command, targetType, target, args, app, request, commandId, principal, actor, inverse, irreversible, undoes, branch, time}",
		Area:        live.AreaDefinitions, Fold: fold, KeyOf: keyOf,
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "ops.list", Source: "apps"}, Title: "The operation log",
		Description: "The ops that changed definitions (graphs, prefabs, entity types, apps), grouped by request, newest request first: {requests: [{id, app, principal, actor, seq, time, summary, ops: [{seq, command, targetType, target, args, app, request, principal, actor, inverse, irreversible, undoes, time, summary}]}]}. app keeps one app's ops (its own parts' and those made while building it), scope those in an undo scope (app:<id>, app:<id>/manifest, prefab:<id>, graph:<id>, entity:<id>), request one request's, principal one user's, after those committed after a sequence. Each new op arrives as a change.",
		Params:      json.RawMessage(`{"type":"object","properties":{"app":{"type":"string"},"scope":{"type":"string","description":"app:<id>, app:<id>/manifest, prefab:<id>, graph:<id> or entity:<id>"},"request":{"type":"string"},"principal":{"type":"string","description":"A user's id"},"after":{"type":"integer","description":"A stream sequence"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"app":"tasks"}`)},
		Action:      "app.read",
		Resource: func(p features.Principal, params json.RawMessage) string {
			var q Params
			_ = json.Unmarshal(params, &q)
			if s, err := ParseScope(q.Scope); q.App == "" && err == nil && (s.Kind == "app" || s.Kind == "manifest") {
				q.App = s.ID
			}
			return apps.Resource(p, q.App)
		},
		Model: live.ModelMay,
		Run:   run,
	})
}

// settleWithin is the longest that the log's first read waits for it.
const settleWithin = 5 * time.Second

// settlesOnce is a projection store that can wait for a projector's first
// fold (project.Projections).
type settlesOnce interface {
	SettleOnce(ctx context.Context, tenant uint64, projector string, wait time.Duration)
}

// settleOnce has the log's first read in this process wait for it to fold
// what was committed while nobody read it, such as an upgrade's seeding
// (forge 099-060).
func settleOnce(f live.Feed) {
	if st, ok := f.Store().(settlesOnce); ok {
		st.SettleOnce(f.Context(), f.Args().Principal.TenantID, Projector, settleWithin)
	}
}

// resumes is a projection store that can start a projector which ran
// before (project.Projections).
type resumes interface {
	Resume(ctx context.Context, tenant uint64, projector string) (bool, error)
}

// Resume has a tenant's log, once it has been read, go on folding from the
// server's start. Nothing reads it as ops come, so it would otherwise fall
// behind by every change made until someone opens an Activity tab (forge
// 099-060).
func Resume(ctx context.Context, store live.Store, tenant uint64) error {
	st, ok := store.(resumes)
	if !ok {
		return nil
	}
	_, err := st.Resume(ctx, tenant, Projector)
	return err
}

func run(f live.Feed) error {
	var q Params
	if err := json.Unmarshal(f.Params(), &q); err != nil {
		return log.Code("invalid_params").Wrap(err)
	}
	if q.App != "" && !live.ValidToken(q.App) {
		return log.Code("invalid_params").Errorf("%q is not an app id", q.App)
	}
	if q.Scope != "" {
		scope, err := ParseScope(q.Scope)
		if err != nil {
			return log.Code("invalid_params").Wrap(err)
		}
		q.scope = &scope
	}
	settleOnce(f)
	title := storeTitles(f.Store())
	entries, err := f.Store().Watch(f.Context(), f.Args().Principal.TenantID, Projector, q.pattern())
	if err != nil {
		return err
	}
	may := readable(f.Args(), f.Store())
	var all []Entry
	l := Log{Requests: []Request{}}
	pos := live.Position{}
	started := false
	for e := range entries {
		if e == nil {
			started = true
			l = group(all, title)
			f.Snapshot(l, pos)
			continue
		}
		pos = pos.Merge(e.Value.Position())
		var x Entry
		if e.Deleted || json.Unmarshal(e.Value.Value, &x) != nil || !q.keeps(x) || !may(x) {
			if started {
				f.Change(live.Reached, pos)
			}
			continue
		}
		if !started {
			all = append(all, x)
			continue
		}
		var delta live.Delta
		l, delta = add(l, x, title)
		f.Change(delta, pos)
	}
	return nil
}

// group is entries grouped by request, newest request first, summarized
// when title is given.
func group(entries []Entry, title Titles) Log {
	slices.SortFunc(entries, func(a, b Entry) int { return cmp.Compare(a.Seq, b.Seq) })
	// Built in one pass, as add would one entry at a time: add copies the
	// list and encodes the request for each entry, quadratic over a log with
	// a large request (a seeding of thousands of ops) (forge 170k-6).
	byID := map[string]int{}
	var reqs []Request
	for _, e := range entries {
		if title != nil {
			e.Summary = describe(e, title)
		}
		i, ok := byID[e.Request]
		if !ok {
			i = len(reqs)
			byID[e.Request] = i
			reqs = append(reqs, Request{ID: e.Request, App: e.App, Principal: e.Principal, Actor: e.Actor})
		}
		r := &reqs[i]
		if j := slices.IndexFunc(r.Ops, func(o Entry) bool { return o.Seq == e.Seq }); j >= 0 {
			r.Ops[j] = e
		} else {
			r.Ops = append(r.Ops, e)
		}
		if e.Seq >= r.Seq {
			r.Seq, r.Time = e.Seq, e.Time
		}
	}
	// newest first: the request whose last op is latest, as add leaves them
	slices.SortStableFunc(reqs, func(a, b Request) int { return cmp.Compare(b.Seq, a.Seq) })
	if title != nil {
		for i := range reqs {
			reqs[i].Summary = summarize(reqs[i], title)
		}
	}
	if reqs == nil {
		reqs = []Request{}
	}
	return Log{Requests: reqs}
}

// add puts an entry into its request, which becomes the newest, and gives
// the change that does it.
func add(l Log, e Entry, title Titles) (Log, live.Delta) {
	if title != nil {
		e.Summary = describe(e, title)
	}
	zero := 0
	i := slices.IndexFunc(l.Requests, func(r Request) bool { return r.ID == e.Request })
	var r Request
	if i >= 0 {
		r = l.Requests[i]
		r.Ops = slices.Clone(r.Ops)
		l.Requests = slices.Delete(slices.Clone(l.Requests), i, i+1)
	} else {
		r = Request{ID: e.Request, App: e.App, Principal: e.Principal, Actor: e.Actor}
	}
	if j := slices.IndexFunc(r.Ops, func(o Entry) bool { return o.Seq == e.Seq }); j >= 0 {
		r.Ops[j] = e
	} else {
		r.Ops = append(r.Ops, e)
	}
	if e.Seq >= r.Seq {
		r.Seq, r.Time = e.Seq, e.Time
	}
	if title != nil {
		r.Summary = summarize(r, title)
	}
	l.Requests = slices.Insert(l.Requests, 0, r)
	raw, _ := json.Marshal(r)
	if i >= 0 {
		return l, live.Delta{Op: "move", List: "requests", Key: r.ID, From: &i, Index: &zero, Value: raw}
	}
	return l, live.Delta{Op: "insert", List: "requests", Key: r.ID, Index: &zero, Value: raw}
}

// readable is whether the principal may see an op: an app's when they may
// read the app (app.read), a library part's when they may read the part,
// a made theme's when it is theirs or shared (forge 82g-1).
func readable(args features.ServiceArgs, store live.Store) func(Entry) bool {
	p := args.Principal
	seen := map[string]bool{}
	return func(e Entry) bool {
		action, resource := "app.read", apps.Resource(p, e.App)
		if e.App == "" {
			if e.TargetType == themes.TargetType {
				t, ok := themes.Read(args.Context(), store, p.TenantID, e.Target)
				return ok && t.VisibleTo(p)
			}
			switch e.TargetType {
			case drafts.TargetType:
				action, resource = "cognition.read", drafts.Resource(p, e.Target)
			case "prefab":
				action, resource = "prefabs.read", ui.PrefabResource(p, e.Target)
			case "entity":
				action, resource = "records.read", records.Resource(p, e.Target)
			case "gameWorld", "gameArea", "game", "gamePart":
				action, resource = "game.read", authz.Tenant(p)
			case "guide": // forge 170k-6
				action, resource = "guide.read", authz.Tenant(p)
			default:
				resource = apps.Resource(p, "")
			}
		}
		key := action + " " + resource
		ok, known := seen[key]
		if !known {
			ok = authz.Check(args.Context(), p, action, resource).Allowed
			seen[key] = ok
		}
		return ok
	}
}

// Store is what Replay reads the log from (live/project.Projections).
type Store interface {
	live.Store
	Settle(ctx context.Context, tenant uint64, projector string) error
	Last(ctx context.Context, tenant uint64, area live.Area) (uint64, error)
	Registry() *extensions.Registry
}

// Entries are an app's ops in from's tenant, in order, once the log has
// folded every definition event.
func Entries(from features.ServiceArgs, store Store, app string) ([]Entry, error) {
	ctx, cancel := context.WithCancel(from.Context())
	defer cancel()
	tenant := from.Principal.TenantID
	if err := store.Settle(ctx, tenant, Projector); err != nil {
		return nil, err
	}
	ch, err := store.Watch(ctx, tenant, Projector, Params{App: app}.pattern())
	if err != nil {
		return nil, err
	}
	var out []Entry
	for e := range ch {
		if e == nil {
			break
		}
		var x Entry
		if !e.Deleted && json.Unmarshal(e.Value.Value, &x) == nil {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b Entry) int { return cmp.Compare(a.Seq, b.Seq) })
	return out, nil
}

// Replay sends an app's ops, in order, as into's principal in its tenant:
// the check that an app's ops are complete (forge 06a). It is for tests,
// not a tool. It stops at the first op refused, naming it.
func Replay(from features.ServiceArgs, store Store, app string, into features.ServiceArgs, b *bus.Bus) (int, error) {
	entries, err := Entries(from, store, app)
	if err != nil {
		return 0, err
	}
	for i, e := range entries {
		if reads(e.Command) {
			// It reads other parts' published versions, which their own
			// ops changed just before: wait until every definition is folded
			if err := settle(into, store); err != nil {
				return i, err
			}
		}
		res := b.Execute(bus.Request{ServiceArgs: into, ID: fmt.Sprintf("replay-%d", features.NewTSID()), Type: e.Command, Target: e.Target,
			RequestID: "replay-" + e.Request, App: e.App, Actor: e.Actor, Args: e.Args})
		if res.Common.Code >= 300 {
			return i, log.Code("replay_refused").Errorf("op %d of %d, %s on %s, was refused: %s %v", i+1, len(entries), e.Command, e.Target, res.Common.Message, res.Problems)
		}
	}
	return len(entries), nil
}

// reads reports whether a command reads other parts' published versions:
// publishing an app pins its parts', installing takes a version.
func reads(command string) bool {
	return command == "app.publish" || command == "app.install" || command == "app.upgrade"
}

// settle waits until every definition projection has folded the stream.
func settle(args features.ServiceArgs, store Store) error {
	for _, pr := range live.Projectors.All(store.Registry()) {
		if pr.Area == live.AreaDefinitions {
			if err := store.Settle(args.Context(), args.Principal.TenantID, pr.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// principalOf is the user an op was made by or for: an agent's ops are
// its user's (forge 07j), the agent named by the actor.
func principalOf(e live.Event) uint64 {
	if e.AgentID != 0 {
		return e.OnBehalfOf
	}
	return e.UserID
}

// SummaryOf is the op a definition event's first event carries in a few
// words, as ops.list names it (Add a page (tasks /mine)): a person's
// activity names their definition changes so (forge 15c). "" for an event
// that carries no op.
func SummaryOf(reg *extensions.Registry, e live.Event) string {
	if e.Op == nil {
		return ""
	}
	return describe(Entry{Command: e.Op.Command, TargetType: e.Op.TargetType(e.Target.Type), Target: e.Op.Target, Args: e.Op.Args, App: e.Op.App}, TitlesOf(reg))
}
