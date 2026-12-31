// Package replay applies a change to an app again on another branch (forge
// 97c-3, documentation/Apps.md › Built in forge 97c-3): Capture reads what
// was done on a branch as operations, each with what it was done against,
// and Replay sends them again on a branch made from a newer version, each
// decided as its command always is. A change either fits, and all of it
// lands in one request, or nothing is written and each operation that no
// longer fits is named with why. No model runs here.
//
// It is a Go API alone: what offers it to people and models is the
// feature that keeps the changes.
package replay

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

var log = apps.Log.Tags("replay")

// Projections is what replay reads (live/project.Projections).
type Projections interface {
	live.Store
	History(ctx context.Context, tenant uint64, t live.Target, fn func(live.Event) bool) error
	Settle(ctx context.Context, tenant uint64, projector string) error
	WaitFor(ctx context.Context, tenant uint64, projector, key string, seq uint64, timeout time.Duration) (live.Projected, error)
	WatchDrafts(ctx context.Context, tenant uint64, projector, pattern string) (<-chan *live.Entry, error)
	Registry() *extensions.Registry
}

// Deps are what Capture and Replay work with.
type Deps struct {
	Projections Projections
	Bus         *bus.Bus
}

// Change is what was done to an app on a branch: its operations in order,
// and each part they changed before the first and after the last. It is
// plain JSON, with no sequences or branch of the place it was made, so it
// may be kept, or shipped with a release and replayed elsewhere.
type Change struct {
	App   string `json:"app"`
	Ops   []Op   `json:"ops"`
	Parts []Part `json:"parts"`
}

// Op is one operation. Its arguments hold the ids its command chose, so
// doing it again makes the same things.
type Op struct {
	Command string          `json:"command"`
	Type    string          `json:"type"` // its target's type: app, prefab, graph, entity
	Target  string          `json:"target"`
	Args    json.RawMessage `json:"args"`
	// Paths are what it changed, as diff writes them
	// (prefab:taskRow.template.children[due].props.label).
	Paths []string `json:"paths,omitempty"`
	// Was is what each argument that replaces a whole value replaced, by
	// the argument: a newer version's additions to that value are kept.
	Was map[string]json.RawMessage `json:"was,omitempty"`
	// Beside is where it put something in a list, when it named an index.
	Beside *Beside `json:"beside,omitempty"`

	adopts bool // it made the app's own copy of a shared prefab (Adopt.go)
}

// Beside is a place in a list by the items around it, "" for none.
type Beside struct {
	After  string `json:"after,omitempty"`
	Before string `json:"before,omitempty"`
}

// Part is one part a change touched: its definition before the change (nil
// for one the change made) and after (nil for one it removed).
type Part struct {
	Type string          `json:"type"`
	ID   string          `json:"id"`
	Base json.RawMessage `json:"base,omitempty"`
	End  json.RawMessage `json:"end,omitempty"`
	// Copied is the definition as app.adopt made it, for a part that is the
	// app's own copy of a shared prefab: the change is what was done to the
	// copy since (forge 97c-2).
	Copied json.RawMessage `json:"copied,omitempty"`
	// Unexplained is the event that changed it with no operation, such as a
	// merge that landed: such a part cannot be replayed.
	Unexplained string `json:"unexplained,omitempty"`
}

// Key is type.id.
func (p Part) Key() string { return p.Type + "." + p.ID }

func (o Op) part() string { return o.Type + "." + o.Target }

// did is an operation as read from the part's history.
type did struct {
	Op
	seq             uint64
	request, undoes string
	inverse         int // how many operations take it back, -1 for none can
}

// Capture reads what was done on a branch since it was made, as a change.
// Work taken back whole, by undo or by discarding a part's changes, is left
// out.
func Capture(args features.ServiceArgs, deps Deps, b live.Branch) (Change, *features.ServiceResponse) {
	fail := func(status uint16, err error) (Change, *features.ServiceResponse) {
		return Change{}, args.Fail(status, err)
	}
	resource := apps.Resource(args.Principal, b.App)
	if err := authz.Check(args.Context(), args.Principal, "app.read", resource).Err("app.read", resource); err != nil {
		return fail(authz.Status, err)
	}
	if b.IsMain() || !live.ValidToken(b.App) || !live.ValidBranchName(b.Name) {
		return fail(http.StatusBadRequest, log.Code("not_a_branch").Errorf("a change is read from a branch of an app, not from %q", b.String()))
	}
	ctx, cancel := context.WithCancel(args.Context())
	defer cancel()
	tenant := args.Principal.TenantID
	if err := deps.Projections.Settle(ctx, tenant, branches.Projector); err != nil {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if _, ok := branches.GetRecord(ctx, deps.Projections, tenant, b.App, b.Name); !ok {
		return fail(http.StatusNotFound, log.Code("branch_not_found").Errorf("the app %s has no branch %q", b.App, b.Name))
	}
	c := Change{App: b.App, Ops: []Op{}, Parts: []Part{}}
	var all []did
	types := live.BranchableTypes(deps.Projections.Registry())
	settled := map[string]bool{}
	for _, pr := range live.Projectors.All(deps.Projections.Registry()) {
		if !pr.Branchable {
			continue
		}
		for _, typ := range pr.Types {
			if types[typ] != pr.ID {
				continue
			}
			if !settled[pr.ID] {
				if err := deps.Projections.Settle(ctx, tenant, pr.ID); err != nil {
					return fail(http.StatusInternalServerError, log.Wrap(err))
				}
				settled[pr.ID] = true
			}
			ids, err := draftsOn(ctx, deps.Projections, tenant, pr.ID, typ, b)
			if err != nil {
				return fail(http.StatusInternalServerError, log.Wrap(err))
			}
			for _, id := range ids {
				p, ops, err := history(ctx, deps.Projections, tenant, pr, live.Target{Area: live.AreaDefinitions, Type: typ, ID: id}, b)
				if err != nil {
					return fail(http.StatusInternalServerError, log.Wrapf(err, "cannot read what was done to %s %s", typ, id))
				}
				c.Parts = append(c.Parts, p)
				all = append(all, ops...)
			}
		}
	}
	slices.SortStableFunc(all, func(a, b did) int { return cmp.Compare(a.seq, b.seq) })
	touched := map[string]bool{}
	for _, d := range kept(all) {
		c.Ops = append(c.Ops, d.Op)
		touched[d.part()] = true
	}
	// A part everything was taken back in is not part of the change
	c.Parts = slices.DeleteFunc(c.Parts, func(p Part) bool { return !touched[p.Key()] && p.Unexplained == "" })
	slices.SortFunc(c.Parts, func(a, b Part) int { return strings.Compare(a.Key(), b.Key()) })
	return c, nil
}

// draftsOn are the ids of the parts of a type drafted on a branch.
func draftsOn(ctx context.Context, p Projections, tenant uint64, projector, typ string, b live.Branch) ([]string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	entries, err := p.WatchDrafts(ctx, tenant, projector, typ+".*")
	if err != nil {
		return nil, err
	}
	var out []string
	for e := range entries {
		if e == nil {
			return out, nil
		}
		if id, on := live.SplitBranchID(strings.TrimPrefix(e.Key, typ+".")); !e.Deleted && on == b {
			out = append(out, id)
		}
	}
	return out, ctx.Err()
}

// history reads what was done to one part on a branch.
func history(ctx context.Context, p Projections, tenant uint64, pr live.Projector, part live.Target, b live.Branch) (Part, []did, error) {
	out := Part{Type: part.Type, ID: part.ID}
	draft := part.OnBranch(b)
	var (
		state   json.RawMessage // the draft as folded so far
		before  map[string]any  // the definition before the open operation
		ops     []did
		open    bool
		command string // the open operation's command id
		failed  error
	)
	define := func(raw json.RawMessage) map[string]any { return definition(part.Type, raw) }
	done := func() {
		if open {
			d := &ops[len(ops)-1]
			d.Paths, _ = touched(part.Type, part.ID, before, define(state))
			if d.Command == "prefab.import" && before == nil && branches.CopyOf(part.Type, state) != nil {
				out.Copied = marshal(define(state))
			}
			open = false
		}
	}
	err := p.History(ctx, tenant, draft, func(e live.Event) bool {
		next, skip, err := pr.Apply(live.Fold{Key: draft.Key(), State: state, Event: e})
		if err != nil {
			failed = err
			return false
		}
		if skip {
			return true
		}
		switch {
		case e.Type == live.EventBranched:
			done()
			var from live.Branched
			_ = json.Unmarshal(e.Data, &from)
			switch {
			case e.Command == "app.discard" && next == nil:
				ops, out.Unexplained = nil, ""
			case e.Command == "app.discard":
				// Back to a commit of this branch, at its sequence
				ops = slices.DeleteFunc(ops, func(d did) bool { return d.seq > from.From })
			case state == nil && e.Command != "app.branch.create" && e.Command != "app.merge.complete":
				out.Base = marshal(define(next)) // the first change's copy
			default:
				out.Unexplained = cmp.Or(e.Command, e.Type)
			}
		case e.Op != nil:
			done()
			before = define(state)
			d := did{seq: e.Seq, request: e.RequestID, undoes: e.Op.Undoes, inverse: len(e.Op.Inverse),
				Op: Op{Command: e.Op.Command, Type: part.Type, Target: part.ID, Args: pinned(e)}}
			if e.Op.Irreversible != "" {
				d.inverse = -1
			}
			if e.Op.Target != part.ID || e.Op.TargetType(part.Type) != part.Type {
				out.Unexplained = e.Op.Command // another part's operation changed it
			}
			note(&d.Op, before)
			ops, open, command = append(ops, d), true, e.CommandID
		case !open || e.CommandID != command:
			out.Unexplained = cmp.Or(e.Command, e.Type)
		}
		state = next
		return true
	})
	if err == nil {
		err = failed
	}
	done()
	out.End = marshal(define(state))
	return out, ops, err
}

// kept leaves out requests taken back whole, and the undoing with them. An
// undo that skipped something stays, after what it undid.
func kept(all []did) []did {
	size, inverses, undoes := map[string]int{}, map[string]int{}, map[string]string{}
	var requests []string
	for _, d := range all {
		if size[d.request] == 0 {
			requests = append(requests, d.request)
		}
		size[d.request]++
		if d.inverse < 0 || inverses[d.request] < 0 {
			inverses[d.request] = -1
		} else {
			inverses[d.request] += d.inverse
		}
		if d.undoes != "" {
			undoes[d.request] = d.undoes
		}
	}
	gone := map[string]bool{}
	for _, r := range slices.Backward(requests) {
		if u := undoes[r]; u != "" && !gone[r] && size[u] > 0 && size[r] == inverses[u] {
			gone[r], gone[u] = true, true
		}
	}
	return slices.DeleteFunc(all, func(d did) bool { return gone[d.request] })
}

// definition is a part's definition in a draft's state without the version
// it was last published as, which is not part of what it is; an app's
// sample records are part of it.
func definition(typ string, raw json.RawMessage) map[string]any {
	def := diff.Definition(typ, raw)
	if def == nil {
		return nil
	}
	delete(def, "version")
	if typ == "app" {
		var d struct {
			Seed map[string]any `json:"seed"`
		}
		if json.Unmarshal(raw, &d) == nil && len(d.Seed) > 0 {
			def["seed"] = d.Seed
		}
	}
	return def
}

func touched(typ, id string, a, b map[string]any) (paths, reordered []string) {
	paths, reordered = diff.Touched(typ, id, a, b, nil)
	return append(paths, reordered...), reordered
}

func marshal(v any) json.RawMessage {
	if m, ok := v.(map[string]any); ok && m == nil {
		return nil
	}
	raw, _ := json.Marshal(v)
	return raw
}

func object(raw json.RawMessage) map[string]any {
	var v map[string]any
	_ = json.Unmarshal(raw, &v)
	return v
}

// Touches reports whether the change did something at a path of a part, in
// it or around it.
func (c Change) Touches(typ, id, path string) bool {
	return slices.ContainsFunc(c.Ops, func(o Op) bool {
		return o.Type == typ && o.Target == id && slices.ContainsFunc(o.Paths, func(p string) bool { return within(p, path) || within(path, p) })
	})
}

// within reports whether path a is b or something in it.
func within(a, b string) bool {
	rest, ok := strings.CutPrefix(a, b)
	return ok && (rest == "" || rest[0] == '.' || rest[0] == '[' || rest[0] == '/')
}

// Did is one operation somebody did to a part on an app's main, with who
// did it and when.
type Did struct {
	Op
	By      uint64    // the person, 0 for none
	Agent   uint64    // the agent whose it was, if any
	Actor   string    // who sent it for the person, such as the chat
	Request string
	At      time.Time
}

// OnMain reads the operations done to one part on an app's main, in order,
// without those taken back whole. What a merge or an update brought is no
// operation and is left out: it is asked what people did there themselves.
func OnMain(ctx context.Context, p Projections, tenant uint64, typ, id string) ([]Did, error) {
	types := live.BranchableTypes(p.Registry())
	for _, pr := range live.Projectors.All(p.Registry()) {
		if !pr.Branchable || types[typ] != pr.ID {
			continue
		}
		target := live.Target{Area: live.AreaDefinitions, Type: typ, ID: id}
		_, ops, err := history(ctx, p, tenant, pr, target, live.Branch{})
		if err != nil {
			return nil, err
		}
		who := map[uint64]live.Event{}
		err = p.History(ctx, tenant, target, func(e live.Event) bool {
			if e.Op != nil {
				who[e.Seq] = e
			}
			return true
		})
		out := make([]Did, 0, len(ops))
		for _, d := range kept(ops) {
			e := who[d.seq]
			out = append(out, Did{Op: d.Op, By: e.UserID, Agent: e.AgentID, Actor: e.Actor, Request: d.request, At: e.Time})
		}
		return out, err
	}
	return nil, nil
}
