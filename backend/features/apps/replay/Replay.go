package replay

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// How a replay ended.
const (
	Done    = "done"    // it fits, and is on the branch
	Fits    = "fits"    // it fits; a dry run wrote nothing
	Already = "already" // the branch holds all of it already; nothing was written
	Misfits = "misfits" // part of it does not fit; nothing was written
)

// Why an operation does not fit.
const (
	ChangedSince = "changed_since" // what it changed is not as it was when the change was made
	Gone         = "gone"          // what it changed is no longer there
	Refused      = "refused"       // its command refuses it on the newer version
	TakesBack    = "takes_back"    // it would take away something the newer version has
	NotRecorded  = "not_recorded"  // the part changed in a way no operation holds
)

// Misfit is one operation that no longer fits, or a part.
type Misfit struct {
	Op      int    `json:"op"` // its index in the change, -1 for a part's
	Command string `json:"command,omitempty"`
	Type    string `json:"type"`
	ID      string `json:"id"`
	Code    string `json:"code"`
	Path    string `json:"path,omitempty"` // where, as diff writes it
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
	// Conflict holds the value there before the change, now, and as the
	// change made it, when it is about one.
	Conflict *diff.Conflict `json:"conflict,omitempty"`
}

// Args are Replay's.
type Args struct {
	Change Change
	// Onto is the open branch it is done on, made from the newer version.
	Onto live.Branch
	// Request is the id its operations are logged under, and what makes a
	// second try of the same replay harmless.
	Request string
	Actor   string
	DryRun  bool
}

// Result is what a replay did, or why it did nothing.
type Result struct {
	Status  string    `json:"status"`
	Ops     int       `json:"ops"` // operations sent, or that would be
	Seq     uint64    `json:"seq,omitempty"`
	Renamed []Renamed `json:"renamed,omitempty"`
	Misfits []Misfit  `json:"misfits,omitempty"`
}

// tries is how often a replay is worked out again because the branch
// changed under it.
const tries = 5

// target is one part as the branch has it now.
type target struct {
	Part
	now  map[string]any // the branch's definition
	seq  uint64         // its draft's sequence, 0 for none
	want map[string]any // both changes together
	same bool           // the newer version left it as the change found it
	skip bool           // nothing of it is left to do, or it does not fit
	copy bool           // the app's own copy of a shared prefab, which the branch has not
}

// Replay does a change again on a branch: in one request, or not at all.
// What it touches must be as the change found it, but for what others added
// beside it; every operation must be accepted by its command, and together
// they must give what both changes say, taking nothing away.
func Replay(args features.ServiceArgs, deps Deps, a Args) (Result, *features.ServiceResponse) {
	fail := func(status uint16, err error) (Result, *features.ServiceResponse) {
		return Result{}, args.Fail(status, err)
	}
	switch {
	case a.Request == "":
		return fail(http.StatusBadRequest, log.Code("no_request").Errorf("a replay needs a request id"))
	case a.Onto.IsMain():
		return fail(http.StatusBadRequest, log.Code("not_a_branch").Errorf("a change is replayed on a branch, never on main"))
	case a.Onto.App != a.Change.App:
		return fail(http.StatusBadRequest, log.Code("other_app").Errorf("the change is to the app %s, not %s", a.Change.App, a.Onto.App))
	}
	tenant := args.Principal.TenantID
	if err := deps.Projections.Settle(args.Context(), tenant, branches.Projector); err != nil {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	switch rec, ok := branches.GetRecord(args.Context(), deps.Projections, tenant, a.Onto.App, a.Onto.Name); {
	case !ok:
		return fail(http.StatusNotFound, log.Code("branch_not_found").Errorf("the app %s has no branch %q", a.Onto.App, a.Onto.Name))
	case rec.Status != branches.StatusOpen:
		return fail(http.StatusConflict, log.Code("branch_closed").Errorf("the branch %s is %s", a.Onto.Name, rec.Status))
	}
	for range tries {
		r := &run{args: args, deps: deps, a: a}
		res, moved, failed := r.once()
		if !moved || failed != nil {
			return res, failed
		}
	}
	return fail(http.StatusConflict, log.Code("conflict").Errorf("the branch %s kept changing; try again", a.Onto.Name))
}

// run is one try.
type run struct {
	args  features.ServiceArgs
	deps  Deps
	a     Args
	ops   []Op // the change's, their nodes renamed where needed
	parts map[string]*target
	types map[string]string // part type → its projector
	res   Result
}

// step is an operation to send, and its index in the change.
type step struct {
	at int
	op live.Op
}

// once works the change out against the branch as it is and commits it;
// moved says the branch changed meanwhile.
func (r *run) once() (_ Result, moved bool, _ *features.ServiceResponse) {
	if err := r.read(); err != nil {
		return Result{}, false, r.internal(err)
	}
	r.compare()
	left := false
	for _, t := range r.parts {
		left = left || !t.skip
	}
	if !left {
		r.res.Status = Already
		if len(r.res.Misfits) > 0 {
			r.res.Status = Misfits
		}
		return r.res, false, nil
	}
	steps, failed := r.fit()
	if failed != nil {
		return Result{}, false, failed
	}
	if len(r.res.Misfits) > 0 {
		return r.misfits()
	}
	ops := make([]live.Op, len(steps))
	for i, s := range steps {
		ops[i] = s.op
	}
	check := func(p bus.Plan) *live.Problem {
		if moved = r.moved(p); moved {
			return &live.Problem{Code: "moved", Message: "the branch changed"}
		}
		r.res.Misfits = r.verify(p)
		if len(r.res.Misfits) > 0 {
			return &live.Problem{Code: Misfits, Message: "the change does not fit"}
		}
		return nil
	}
	req := r.request()
	if r.a.DryRun {
		p, res := r.deps.Bus.Plan(req, ops)
		if len(res.Problems) > 0 {
			return Result{}, true, nil // refused by what someone changed since it was planned
		}
		if res.Common.Code >= 300 {
			return Result{}, false, &res.Common
		}
		if check(p); moved {
			return Result{}, true, nil
		}
		if len(r.res.Misfits) > 0 {
			return r.misfits()
		}
		return r.finish(Fits, len(ops)), false, nil
	}
	res := r.deps.Bus.TransactIf(req, ops, check)
	switch {
	case moved:
		return Result{}, true, nil
	case len(r.res.Misfits) > 0:
		return r.misfits()
	case len(res.Problems) > 0 && res.Common.ErrorCode != "batch_too_large":
		return Result{}, true, nil // refused by what someone changed since it was planned
	case res.Common.ErrorCode == "already_committed":
		return Result{}, true, nil // the same replay in another process did it: read again, it is there
	case res.Common.Code >= 300:
		return Result{}, false, &res.Common
	}
	r.res.Seq = res.Seq
	return r.finish(Done, len(ops)), false, nil
}

// misfits ends a try that found some, unless they are of what someone
// changed since the parts were read.
func (r *run) misfits() (_ Result, moved bool, _ *features.ServiceResponse) {
	if moved, err := r.stale(); moved || err != nil {
		return Result{}, moved, r.internal(err)
	}
	return r.finish(Misfits, 0), false, nil
}

// internal is an error of the server's own, or nil.
func (r *run) internal(err error) *features.ServiceResponse {
	if err == nil {
		return nil
	}
	return r.args.Fail(http.StatusInternalServerError, log.Wrap(err))
}

func (r *run) finish(status string, ops int) Result {
	r.res.Status, r.res.Ops = status, ops
	slices.SortStableFunc(r.res.Misfits, func(a, b Misfit) int { return a.Op - b.Op })
	return r.res
}

func (r *run) request() bus.Request {
	return bus.Request{ServiceArgs: r.args, ID: r.a.Request, RequestID: r.a.Request, App: r.a.Change.App, Branch: r.a.Onto.Name, Actor: r.a.Actor}
}

// read reads every part of the change as the branch has it.
func (r *run) read() error {
	ctx, tenant, reg := r.args.Context(), r.args.Principal.TenantID, r.deps.Projections.Registry()
	r.ops, r.parts, r.types = slices.Clone(r.a.Change.Ops), map[string]*target{}, live.BranchableTypes(reg)
	store := live.OnBranch(r.deps.Projections, reg, r.a.Onto)
	if err := r.settle(); err != nil {
		return err
	}
	for _, p := range r.a.Change.Parts {
		projector, ok := r.types[p.Type]
		if !ok {
			return fmt.Errorf("%s is not a part of an app", p.Type)
		}
		t := &target{Part: p}
		// Read between two looks at its sequence, so that it is the part as
		// it was at that one
		for {
			seq, err := r.seq(t)
			if err != nil {
				return err
			}
			v, ok, err := store.Get(ctx, tenant, projector, p.Key())
			if err != nil {
				return err
			}
			if t.seq, err = r.seq(t); err != nil {
				return err
			}
			if t.seq != seq {
				continue
			}
			if ok {
				t.now = definition(p.Type, v.Value)
			}
			break
		}
		if p.Copied != nil {
			if err := r.adopted(t); err != nil {
				return err
			}
		}
		r.parts[p.Key()] = t
	}
	return nil
}

// settle waits until every kind of part the change has is projected.
func (r *run) settle() error {
	settled := map[string]bool{}
	for _, p := range r.a.Change.Parts {
		projector := r.types[p.Type]
		if projector == "" || settled[projector] {
			continue
		}
		if err := r.deps.Projections.Settle(r.args.Context(), r.args.Principal.TenantID, projector); err != nil {
			return err
		}
		settled[projector] = true
	}
	return nil
}

// seq is the sequence of a part's draft on the branch, 0 for none.
func (r *run) seq(t *target) (uint64, error) {
	d, err := r.deps.Projections.WaitFor(r.args.Context(), r.args.Principal.TenantID, r.types[t.Type], r.draft(t), 0, time.Second)
	return d.Seq, err
}

// stale reports whether a part was changed on the branch since it was read.
func (r *run) stale() (bool, error) {
	if err := r.settle(); err != nil {
		return false, err
	}
	for _, t := range r.parts {
		if seq, err := r.seq(t); err != nil || seq != t.seq {
			return err == nil, err
		}
	}
	return false, nil
}

func (r *run) keys() []string { return sorted(r.parts) }

// compare merges the change into each part as the branch has it now, and
// notes what cannot be.
func (r *run) compare() {
	for _, key := range r.keys() {
		t := r.parts[key]
		if t.Unexplained != "" {
			t.skip = true
			r.res.Misfits = append(r.res.Misfits, Misfit{Op: -1, Type: t.Type, ID: t.ID, Code: NotRecorded, Path: t.Type + ":" + t.ID,
				Message: fmt.Sprintf("%s %s was changed by %s, which keeps no operations to do again", t.Type, t.ID, t.Unexplained)})
			continue
		}
		r.res.Renamed = append(r.res.Renamed, rename(r.ops, &t.Part, t.now)...)
		base, end := object(t.Base), object(t.End)
		differs, _ := touched(t.Type, t.ID, base, t.now)
		t.same = len(differs) == 0
		var conflicts []diff.Conflict
		t.want, conflicts = diff.MergeOrdered(t.Type, t.ID, base, t.now, end)
		if len(conflicts) > 0 {
			t.skip = true
			for _, c := range conflicts {
				r.res.Misfits = append(r.res.Misfits, r.conflict(t, c)...)
			}
			continue
		}
		left, _ := touched(t.Type, t.ID, t.now, t.want)
		t.skip = len(left) == 0 && !t.copy
	}
}

// conflict is a place both sides changed, as misfits of the operations that
// changed it, or of the part when none says it did.
func (r *run) conflict(t *target, c diff.Conflict) []Misfit {
	m := Misfit{Type: t.Type, ID: t.ID, Code: ChangedSince, Path: c.Path, Conflict: &c,
		Message: fmt.Sprintf("%s is not as it was when the change was made", c.Path)}
	if slices.Contains(c.Absent, "ours") {
		m.Code, m.Message = Gone, fmt.Sprintf("%s is no longer there", c.Path)
	}
	var out []Misfit
	for _, i := range r.touching(t, c.Path) {
		m.Op, m.Command = i, r.ops[i].Command
		out = append(out, m)
	}
	if out == nil {
		m.Op = -1
		out = append(out, m)
	}
	return out
}

// touching are the operations on a part that changed what is at path, or
// something in it, or what it is in.
func (r *run) touching(t *target, path string) []int {
	in := func(a, b string) bool {
		rest, ok := strings.CutPrefix(a, b)
		return ok && (rest == "" || rest[0] == '.' || rest[0] == '[')
	}
	var out []int
	for i, op := range r.ops {
		if op.part() == t.Key() && slices.ContainsFunc(op.Paths, func(p string) bool { return in(p, path) || in(path, p) }) {
			out = append(out, i)
		}
	}
	return out
}

// fit is the operations to send, brought to the parts as they are now, with
// every refusal among the misfits. After a refusal the part's later
// operations are left out: they rest on it.
func (r *run) fit() ([]step, *features.ServiceResponse) {
	var steps []step
	for i, op := range r.ops {
		t := r.parts[op.part()]
		if t == nil || t.skip || op.adopts && !t.copy {
			continue
		}
		o := live.Op{Command: op.Command, Target: op.Target, Args: slices.Clone(op.Args)}
		if !t.same && !op.adopts && (op.Beside != nil || len(op.Was) > 0) {
			def, failed := r.at(t, steps)
			if failed != nil {
				return nil, failed
			}
			args, conflicts := brought(op, def)
			if len(conflicts) > 0 {
				t.skip = true
				for _, c := range conflicts {
					r.res.Misfits = append(r.res.Misfits, Misfit{Op: i, Command: op.Command, Type: t.Type, ID: t.ID, Code: ChangedSince, Path: c.Path, Conflict: &c,
						Message: fmt.Sprintf("%s is not as it was when the change was made", c.Path)})
				}
				steps = slices.DeleteFunc(steps, func(s step) bool { return r.ops[s.at].part() == t.Key() })
				continue
			}
			o.Args = args
		}
		steps = append(steps, step{i, o})
	}
	for len(steps) > 0 {
		_, at, problem, failed := r.plan(steps)
		if failed != nil {
			return nil, failed
		}
		if at < 0 {
			return steps, nil
		}
		op := r.ops[steps[at].at]
		m := Misfit{Op: steps[at].at, Command: op.Command, Type: op.Type, ID: op.Target, Code: Refused, Message: problem.Message, Fix: problem.Fix}
		if len(op.Paths) > 0 {
			m.Path = op.Paths[0]
		}
		r.res.Misfits = append(r.res.Misfits, m)
		steps = slices.DeleteFunc(steps, func(s step) bool { return s.at >= m.Op && r.ops[s.at].part() == op.part() })
	}
	return steps, nil
}

// plan decides the steps as the branch is now. at is the step that was
// refused, with why, or -1.
func (r *run) plan(steps []step) (p bus.Plan, at int, problem live.Problem, failed *features.ServiceResponse) {
	ops := make([]live.Op, len(steps))
	for i, s := range steps {
		ops[i] = s.op
	}
	p, res := r.deps.Bus.Plan(r.request(), ops)
	if res.Common.Code < 300 {
		return p, -1, problem, nil
	}
	if len(res.Problems) == 0 {
		return p, -1, problem, &res.Common
	}
	problem = res.Problems[0]
	rest, ok := strings.CutPrefix(problem.Path, "ops.")
	n, _, _ := strings.Cut(rest, ".")
	i, err := strconv.Atoi(n)
	if !ok || err != nil || i >= len(steps) || problem.Code == "branch_closed" || problem.Code == "branch_not_found" {
		return p, -1, problem, &res.Common
	}
	return p, i, problem, nil
}

// at is a part's definition once the steps so far are done; nil when one of
// them is refused, which the plan of them all then says.
func (r *run) at(t *target, steps []step) (map[string]any, *features.ServiceResponse) {
	if !slices.ContainsFunc(steps, func(s step) bool { return r.ops[s.at].part() == t.Key() }) {
		return t.now, nil
	}
	p, at, _, failed := r.plan(steps)
	if failed != nil || at >= 0 {
		return nil, failed
	}
	return r.after(p, t), nil
}

// after is a part's definition as a plan leaves it.
func (r *run) after(p bus.Plan, t *target) map[string]any {
	draft := r.draft(t)
	for _, c := range p.Changed {
		if c.Projector == r.types[t.Type] && c.Target.Key() == draft {
			return definition(t.Type, c.After)
		}
	}
	return t.now
}

func (r *run) draft(t *target) string {
	return live.Target{Area: live.AreaDefinitions, Type: t.Type, ID: t.ID}.OnBranch(r.a.Onto).Key()
}

// moved reports whether a part was changed on the branch since it was
// compared, by any process.
func (r *run) moved(p bus.Plan) bool {
	for _, t := range r.parts {
		if seq, ok := p.Read[r.draft(t)]; ok && seq != t.seq {
			return true
		}
	}
	return false
}

// verify holds what the operations would leave to what both changes say
// together: an operation that replaces or removes more than it did may be
// accepted by its command and still take away what the newer version has.
func (r *run) verify(p bus.Plan) []Misfit {
	var out []Misfit
	for _, key := range r.keys() {
		t := r.parts[key]
		if t.skip {
			continue
		}
		base := object(t.Base)
		if base == nil {
			base = map[string]any{} // nothing had an order before
		}
		after := r.after(p, t)
		paths, reordered := diff.Touched(t.Type, t.ID, t.want, after, base)
		for _, path := range append(paths, reordered...) {
			m := Misfit{Op: -1, Type: t.Type, ID: t.ID, Code: TakesBack, Path: path,
				Message: fmt.Sprintf("done again, it would not leave %s as the newer version and the change have it together", path)}
			for i, op := range r.ops {
				if op.part() == key {
					m.Op, m.Command = i, op.Command // the last, when none says it changed it
				}
			}
			if at := r.touching(t, path); len(at) > 0 {
				m.Op, m.Command = at[len(at)-1], r.ops[at[len(at)-1]].Command
			}
			out = append(out, m)
		}
	}
	return out
}

// brought is an operation's arguments brought to its part as it is now: a
// value it replaces whole is merged with what the newer version has there,
// and an index is worked out again from what was beside it.
func brought(op Op, def map[string]any) (json.RawMessage, []diff.Conflict) {
	args := object(op.Args)
	if def == nil {
		return op.Args, nil
	}
	var conflicts []diff.Conflict
	for _, p := range places(op, args, def) {
		was := diff.Missing
		if raw, ok := op.Was[strings.Join(p.arg, ".")]; ok {
			_ = json.Unmarshal(raw, &was)
		}
		in := args
		for _, k := range p.arg[:len(p.arg)-1] {
			in, _ = in[k].(map[string]any)
		}
		last := p.arg[len(p.arg)-1]
		merged, cs := diff.MergeAt(op.Type, p.path, was, p.now, in[last])
		conflicts = append(conflicts, cs...)
		if merged != diff.Missing {
			in[last] = merged
		}
	}
	if op.Beside != nil {
		if keys, was, ok := siblings(op, args, def); ok {
			args["index"] = op.Beside.index(keys, was)
		}
	}
	return marshal(args), conflicts
}
