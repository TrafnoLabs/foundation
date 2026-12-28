// Package changes lands one change to an app and takes one back (forge
// 97c-2 and 97c-3, documentation/Apps.md › Built in forge 97c-2). A change
// is made on a branch of its own. To use it, it is merged into main,
// committed, published and installed; when others landed meanwhile it is
// done again over theirs first (apps/replay), and what no longer fits is
// named. To take it back, its commit is taken back and what came after it
// stays. No model runs here. Every step is made only while it is still
// needed, so one that stopped half way goes on where it stopped, in any
// process.
package changes

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/apps/replay"
	"github.com/SgtFlame/foundation/backend/features/apps/updates"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

var log = apps.Log.Tags("changes")

// Deps are what a change is landed with.
type Deps struct {
	Bus         *bus.Bus
	Projections branches.Projections
}

func (d Deps) replay() replay.Deps { return replay.Deps{Projections: d.Projections, Bus: d.Bus} }

// How it ended.
const (
	Used    = "used"    // it is in the version everyone has
	Misfits = "misfits" // others landed something it does not fit; nothing was changed
	Taken   = "taken"   // taken back
	Stands  = "stands"  // something later stands on it; nothing was changed
)

// Change is a change to land.
type Change struct {
	App    string
	Branch string        // where it was made
	Did    replay.Change // what was captured there
	What   string        // in words, the commit's message
}

// Result is what became of it.
type Result struct {
	Status  string          `json:"status"`
	Branch  string          `json:"branch,omitempty"` // where it is now, another when it was done again
	Commit  string          `json:"commit,omitempty"` // main's commit of it
	Misfits []replay.Misfit `json:"misfits,omitempty"`
	// Standing are the later changes that stand on one taken back, by the
	// ids given, and Places where, in words.
	Standing []string `json:"standing,omitempty"`
	Places   []string `json:"places,omitempty"`
}

// refused is a command the bus did not take.
type refused struct{ res bus.Result }

func (r *refused) Error() string {
	var why []string
	for _, p := range r.res.Problems {
		why = append(why, strings.TrimSpace(p.Message))
	}
	if len(why) == 0 {
		why = append(why, r.res.Common.Message)
	}
	return strings.Join(why, "; ")
}

// Retryable is whether another change was landing meanwhile, or the server
// could not answer: trying again later may do it.
func (r *refused) Retryable() bool {
	return r.res.Common.Code >= 500 || slices.Contains(again, r.res.Common.ErrorCode)
}

func is(err error, codes ...string) bool {
	r, ok := err.(*refused)
	return ok && slices.Contains(codes, r.res.Common.ErrorCode)
}

// again are the refusals that say another change was landing meanwhile, or
// that another process was landing this one: its branch is closed then, and
// the next try finds what became of it.
var again = []string{"merge_stale", "app_uncommitted", "conflict", "app_commit_not_head", "app_head_moved", "merge_landed", "branch_not_found", "branch_closed"}

// tries is how often landing is begun again: others landing at the same
// time each take a moment.
const tries = 12

type landing struct {
	args features.ServiceArgs
	d    Deps
	app  string
	run  uint64
	n    int
}

func start(args features.ServiceArgs, d Deps, app string) *landing {
	return &landing{args: args, d: d, app: app, run: features.NewTSID()}
}

func (l *landing) send(typ string, a map[string]any) (bus.Result, error) {
	l.n++
	raw, err := json.Marshal(a)
	if err != nil {
		return bus.Result{}, log.Wrap(err)
	}
	res := l.d.Bus.Execute(bus.Request{ServiceArgs: l.args, ID: fmt.Sprintf("change-%d-%d", l.run, l.n), RequestID: fmt.Sprintf("change-%d", l.run), Type: typ, App: l.app, Args: raw})
	if res.Common.Code >= 300 {
		return res, &refused{res}
	}
	return res, nil
}

func (l *landing) settle(projectors ...string) error {
	for _, p := range projectors {
		if err := l.d.Projections.Settle(l.args.Context(), l.args.Principal.TenantID, p); err != nil {
			return log.Wrap(err)
		}
	}
	return nil
}

// repeat runs fn until nobody else's landing is in its way.
func repeat(l *landing, fn func() (Result, error)) (Result, error) {
	var res Result
	var err error
	for try := range tries {
		if try > 0 {
			wait := time.Duration(try) * 40 * time.Millisecond
			select {
			case <-l.args.Context().Done():
				return Result{}, l.args.Context().Err()
			case <-time.After(wait + rand.N(wait)):
			}
		}
		if res, err = fn(); err == nil || !is(err, again...) {
			return res, err
		}
	}
	return res, err
}

// Land puts a change into the version everyone has: on main, committed,
// published and installed, as args' principal, who must be allowed each.
func Land(args features.ServiceArgs, d Deps, c Change) (Result, error) {
	l := start(args, d, c.App)
	source := c.Branch
	res, err := repeat(l, func() (Result, error) {
		if err := l.settle(branches.Projector, branches.CommitProjector, branches.MergeProjector); err != nil {
			return Result{}, err
		}
		rec, main, err := l.records(source)
		if err != nil {
			return Result{}, err
		}
		if rec.Status == branches.StatusMerged {
			return Result{Status: Used, Branch: source, Commit: l.mergedAs(main.Head, rec.Head)}, nil
		}
		if rec.Status != branches.StatusOpen {
			return Result{}, log.Code("branch_closed").Errorf("the change's branch is %s", rec.Status)
		}
		if done, branch := l.redone(main.Head, rec); done != "" {
			source = branch
			return Result{Status: Used, Branch: branch, Commit: done}, nil
		}
		if merge := l.landed(source); merge != "" {
			return l.commit(source, merge, c.What)
		}
		if err := l.commitBranch(source, c.What); err != nil {
			return Result{}, err
		}
		if rec.Base.Commit != main.Head {
			onto, misfits, err := l.over(c, main.Head)
			if err != nil || misfits != nil {
				return Result{Status: Misfits, Branch: c.Branch, Misfits: misfits}, err
			}
			source = onto
			if merge := l.landed(source); merge != "" {
				return l.commit(source, merge, c.What)
			}
		}
		return l.merge(source, c.What)
	})
	if err != nil || res.Status != Used {
		return res, err
	}
	if source != c.Branch {
		if _, err := l.send("app.branch.abandon", map[string]any{"app": c.App, "branch": c.Branch}); err != nil && !is(err, "branch_closed") {
			return res, err
		}
	}
	return res, l.publish()
}

// publish makes main's head everyone's version.
func (l *landing) publish() error {
	_, err := repeat(l, func() (Result, error) {
		err := updates.Publish(l.args, updates.Deps{Bus: l.d.Bus, Projections: l.d.Projections}, l.app)
		if err != nil && updates.Moved(err) {
			return Result{}, &refused{bus.Result{Common: features.ServiceResponse{ErrorCode: "conflict", Message: err.Error()}}}
		}
		return Result{}, err
	})
	return err
}

// records are the change's branch and main.
func (l *landing) records(source string) (rec, main branches.Record, err error) {
	ctx, tenant := l.args.Context(), l.args.Principal.TenantID
	rec, ok := branches.GetRecord(ctx, l.d.Projections, tenant, l.app, source)
	if !ok {
		return rec, main, log.Code("branch_not_found").Errorf("the change's branch %s is gone", source)
	}
	main, _ = branches.GetRecord(ctx, l.d.Projections, tenant, l.app, live.Main)
	return rec, main, nil
}

// landed is the branch's merge that is on main's drafts and not committed.
func (l *landing) landed(source string) string {
	id, _ := branches.LandedMerge(l.args.Context(), l.d.Projections, l.args.Principal.TenantID, l.app, source)
	return id
}

// mergedAs is main's commit that merged a branch whose head is head.
func (l *landing) mergedAs(from, head string) string {
	for id := from; id != ""; {
		c, ok := branches.GetCommit(l.args.Context(), l.d.Projections, l.args.Principal.TenantID, id)
		if !ok || c.MergeParent == head {
			return c.ID
		}
		id = c.Parent
	}
	return ""
}

// redone is main's commit of a change that was done again on another branch,
// by a try that stopped after it landed.
func (l *landing) redone(from string, rec branches.Record) (commit, branch string) {
	ctx, tenant := l.args.Context(), l.args.Principal.TenantID
	for id := from; id != "" && id != rec.Base.Commit; {
		c, ok := branches.GetCommit(ctx, l.d.Projections, tenant, id)
		if !ok {
			return "", ""
		}
		if by, ok := branches.GetCommit(ctx, l.d.Projections, tenant, c.MergeParent); ok && strings.HasPrefix(by.Branch, stem(rec.Name)+"-o") {
			return c.ID, by.Branch
		}
		id = c.Parent
	}
	return "", ""
}

func (l *landing) commitBranch(name, what string) error {
	if _, err := l.send("app.commit", map[string]any{"app": l.app, "branch": name, "message": what}); err != nil && !is(err, "nothing_to_commit") {
		return err
	}
	return nil
}

// over does the change again on a new branch of main as it is now, which it
// names by main's head so that a second try finds it.
func (l *landing) over(c Change, head string) (string, []replay.Misfit, error) {
	name, r, err := Redo(l.args, l.d, c, Again(c.Branch, head))
	if err != nil || r.Status == replay.Misfits {
		return "", r.Misfits, err
	}
	return name, nil, l.commitBranch(name, c.What)
}

// stem is the branch a change was first made on.
func stem(branch string) string {
	if i := strings.LastIndex(branch, "-o"); i > 0 {
		return branch[:i]
	}
	return branch
}

// Again is the name of the branch a change is done again on over a commit.
func Again(branch, head string) string {
	branch = stem(branch)
	end := head[strings.LastIndex(head, "-")+1:]
	end = strings.TrimPrefix(end, "c")
	if len(end) > 10 {
		end = end[len(end)-10:]
	}
	if most := 48 - len("-o") - len(end); len(branch) > most {
		branch = branch[:most]
	}
	return branch + "-o" + end
}

// Redo does a change again on a new branch of main as it is now, called
// name, or that and a number when an earlier try was given up. One that no
// longer fits leaves the branch abandoned.
func Redo(args features.ServiceArgs, d Deps, c Change, name string) (string, replay.Result, error) {
	l := start(args, d, c.App)
	if err := l.settle(branches.Projector); err != nil {
		return name, replay.Result{}, err
	}
	for n, as := 2, name; ; n++ {
		if rec, ok := branches.GetRecord(args.Context(), d.Projections, args.Principal.TenantID, c.App, name); !ok || rec.Status != branches.StatusAbandoned {
			break
		}
		name = fmt.Sprintf("%s-%d", as, n)
	}
	if _, err := l.send("app.branch.create", map[string]any{"app": c.App, "name": name, "title": c.What, "origin": branches.OriginRequirements}); err != nil && !is(err, "branch_exists") {
		return name, replay.Result{}, err
	}
	r, fail := replay.Replay(args, d.replay(), replay.Args{Change: c.Did, Onto: live.Branch{App: c.App, Name: name}, Request: "redo-" + c.App + "-" + name})
	if fail != nil && slices.Contains(again, fail.ErrorCode) {
		return name, r, &refused{bus.Result{Common: *fail}}
	}
	if fail != nil {
		return name, r, log.Code(fail.ErrorCode).New(fail.Message)
	}
	if r.Status == replay.Misfits {
		_, err := l.send("app.branch.abandon", map[string]any{"app": c.App, "branch": name})
		if is(err, "branch_closed") {
			err = nil
		}
		return name, r, err
	}
	return name, r, nil
}

// merge lands a committed branch on main.
func (l *landing) merge(source, what string) (Result, error) {
	m, err := l.request(source)
	if is(err, "nothing_to_merge") {
		// Somebody else's change did all of it
		if _, err := l.send("app.branch.abandon", map[string]any{"app": l.app, "branch": source}); err != nil && !is(err, "branch_closed") {
			return Result{}, err
		}
		return Result{Status: Used, Branch: source}, nil
	}
	if err != nil {
		return Result{}, err
	}
	if m.Open > 0 {
		return Result{}, &refused{bus.Result{Common: features.ServiceResponse{ErrorCode: "merge_stale", Message: "another change landed meanwhile"}}}
	}
	return l.complete(source, m, what)
}

func (l *landing) request(source string) (branches.Merge, error) {
	res, err := l.send("app.merge.request", map[string]any{"app": l.app, "source": source})
	if err != nil {
		return branches.Merge{}, err
	}
	if err := l.settle(branches.MergeProjector); err != nil {
		return branches.Merge{}, err
	}
	m, ok := branches.GetMerge(l.args.Context(), l.d.Projections, l.args.Principal.TenantID, res.Target)
	if !ok {
		return m, log.Errorf("the change's merge cannot be read")
	}
	return m, nil
}

func (l *landing) complete(source string, m branches.Merge, what string) (Result, error) {
	if !m.Approved {
		if _, err := l.send("app.merge.approve", map[string]any{"merge": m.ID, "comment": what}); err != nil {
			return Result{}, err
		}
	}
	if _, err := l.send("app.merge.complete", map[string]any{"merge": m.ID}); err != nil {
		return Result{}, err
	}
	return l.commit(source, m.ID, what)
}

func (l *landing) commit(source, merge, what string) (Result, error) {
	if _, err := l.send("app.commit", map[string]any{"app": l.app, "message": what, "merge": merge}); err != nil && !is(err, "merge_merged") {
		return Result{}, err
	}
	if err := l.settle(branches.MergeProjector); err != nil {
		return Result{}, err
	}
	m, _ := branches.GetMerge(l.args.Context(), l.d.Projections, l.args.Principal.TenantID, merge)
	return Result{Status: Used, Branch: source, Commit: m.Commit}, nil
}

// Later is a change that landed after another.
type Later struct {
	ID  string        `json:"id"`
	Did replay.Change `json:"change"`
}

// TakeBack takes one commit of main back, a change's or an update's, and
// publishes the app without it. What landed after it stays; where something
// later stands on it nothing is changed, and later says whose.
func TakeBack(args features.ServiceArgs, d Deps, app, commit, what string, later []Later) (Result, error) {
	l := start(args, d, app)
	res, err := repeat(l, func() (Result, error) {
		if err := l.settle(branches.Projector, branches.CommitProjector, branches.MergeProjector); err != nil {
			return Result{}, err
		}
		main, ok := branches.GetRecord(args.Context(), d.Projections, args.Principal.TenantID, app, live.Main)
		if !ok {
			return Result{}, log.Code("branch_not_found").Errorf("nothing of %s was ever committed", app)
		}
		name := Again("back-"+strings.TrimPrefix(commit[strings.LastIndex(commit, "-")+1:], "c"), main.Head)
		// A try before this one may have landed it under main's head then
		if done := l.landedBack(main.Head, commit, what); done != "" {
			return Result{Status: Taken, Commit: done}, nil
		}
		if _, err := l.send("app.branch.create", map[string]any{"app": app, "name": name, "at": commit, "title": what, "origin": branches.OriginRequirements}); err != nil && !is(err, "branch_exists") {
			return Result{}, err
		}
		if merge := l.landed(name); merge != "" {
			return l.commit(name, merge, what)
		}
		if _, err := l.send("app.branch.revert", map[string]any{"app": app, "branch": name, "commit": commit}); err != nil && !is(err, "not_at_commit") {
			return Result{}, err
		}
		if err := l.commitBranch(name, what); err != nil {
			return Result{}, err
		}
		m, err := l.request(name)
		if is(err, "nothing_to_merge") {
			return Result{Status: Taken}, nil // main holds nothing of it any more
		}
		if err != nil {
			return Result{}, err
		}
		if m.Open > 0 {
			if _, err := l.send("app.branch.abandon", map[string]any{"app": app, "branch": name}); err != nil && !is(err, "branch_closed") {
				return Result{}, err
			}
			return standing(m, later), nil
		}
		return l.complete(name, m, what)
	})
	if err != nil || res.Status == Stands {
		return res, err
	}
	res.Status = Taken
	return res, l.publish()
}

// landedBack is main's commit that already took commit back since it landed.
func (l *landing) landedBack(from, commit, what string) string {
	for id := from; id != "" && id != commit; {
		c, ok := branches.GetCommit(l.args.Context(), l.d.Projections, l.args.Principal.TenantID, id)
		if !ok {
			return ""
		}
		if by, ok := branches.GetCommit(l.args.Context(), l.d.Projections, l.args.Principal.TenantID, c.MergeParent); ok && by.Parent == commit && by.Message == what && strings.HasPrefix(by.Branch, "back-") {
			return c.ID
		}
		id = c.Parent
	}
	return ""
}

// standing names what stands on a commit, from the conflicts of taking it
// back.
func standing(m branches.Merge, later []Later) Result {
	out := Result{Status: Stands}
	for _, p := range m.Parts {
		for _, c := range p.Conflicts {
			place := diff.PartName(p.Type, p.ID, p.Candidate)
			if w := diff.Where(p.Type, p.ID, c.Path); w != "" {
				place += ", " + w
			}
			if !slices.Contains(out.Places, place) {
				out.Places = append(out.Places, place)
			}
			for _, l := range later {
				if !slices.Contains(out.Standing, l.ID) && l.Did.Touches(p.Type, p.ID, c.Path) {
					out.Standing = append(out.Standing, l.ID)
				}
			}
		}
	}
	return out
}

// Weight says how much a change does, to tell a small one.
type Weight struct {
	Parts   int  `json:"parts"`
	Ops     int  `json:"ops"`
	Data    bool `json:"data"`    // it changes what is kept: an entity type, sample records
	Removes bool `json:"removes"` // it takes a page, a part or something of the manifest away
	Unknown bool `json:"unknown"` // some of it cannot be done again
}

// Weigh weighs a change.
func Weigh(c replay.Change) Weight {
	w := Weight{Parts: len(c.Parts), Ops: len(c.Ops)}
	for _, p := range c.Parts {
		w.Unknown = w.Unknown || p.Unexplained != ""
		w.Removes = w.Removes || p.Base != nil && p.End == nil
	}
	for _, o := range c.Ops {
		w.Data = w.Data || o.Type == "entity" || o.Command == "app.setSeed"
		family, name, _ := strings.Cut(o.Command, ".")
		w.Removes = w.Removes || name == "delete" || (family == "app" || family == "entity") && strings.HasPrefix(name, "remove")
	}
	return w
}
