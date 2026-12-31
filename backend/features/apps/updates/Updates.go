// Package updates takes a packaged application a tenant has changed to the
// version the deployment ships, keeping what the tenant changed (forge
// 97a-1, documentation/Apps.md › Built in forge 97a-1). The shipped
// versions are commits on a branch of the app that only the server writes
// (branches.VendorName); an update commits the new one there and merges
// it into main as any branch is merged, against the version the tenant
// had taken before. Where both changed one thing a person chooses first,
// and until then nothing of theirs is touched. Every step is made only
// while it is still needed, so an update that stopped half way goes on
// where it stopped, in any process.
package updates

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/replay"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

var log = apps.Log.Tags("updates")

// Deps are what an update reads and sends.
type Deps struct {
	Bus         *bus.Bus
	Projections branches.Projections
}

// Package is an application as the deployment ships it, as this tenant
// would have its drafts.
type Package struct {
	App    string
	Title  string
	Digest string
	Parts  []branches.ShippedPart

	left   []branches.LeftPlace      // what the tenant left of it (Without)
	isBack bool                      // it takes an update back (Back)
	undoes map[string]branches.Draft // taking back: the parts as the update left them
	before []branches.ShippedPart    // and as they were before it
}

// Pick is what a person chose where they and the package changed one thing.
type Pick struct {
	App   string `json:"app"`
	Type  string `json:"type"`
	ID    string `json:"id"`
	Path  string `json:"path"`
	Yours bool   `json:"yours"` // theirs stays; else the package's
}

// Group is what changed in one part, in words.
type Group struct {
	Type    string   `json:"type"`
	ID      string   `json:"id"`
	Part    string   `json:"part"` // what it is called
	Lines   []string `json:"lines"`
	More    int      `json:"more"`    // lines left out
	Waiting bool     `json:"waiting"` // the tenant's own change, not published: the update brings it into use
}

// Clash is one place both changed.
type Clash struct {
	App    string `json:"app"`
	Type   string `json:"type"`
	ID     string `json:"id"`
	Path   string `json:"path"`
	Part   string `json:"part"` // in words, as What
	What   string `json:"what"`
	Before string `json:"before"` // as the tenant last took it
	Yours  string `json:"yours"`
	Theirs string `json:"theirs"`
	Change string `json:"change"` // the change of the tenant's it is in, of those named (Mine): the last of Changes
	// Changes are all of those that go together here, in the order named: each
	// that touched this place, and each that shares another clash with one of
	// them. Taking the update's side of one place takes a part from all of
	// them, so whoever decides must ask after every one (forge 97g).
	Changes []string `json:"changes"`
}

// Mine is a change of the tenant's that is in use, for a review to name
// where the update meets it (forge 97d-1).
type Mine struct {
	ID  string        `json:"id"`
	Did replay.Change `json:"change"`
}

// Review is what an update of one app would do.
type Review struct {
	App     string  `json:"app"`
	Name    string  `json:"name"`
	Digest  string  `json:"digest"`  // the package's
	Yours   []Group `json:"yours"`   // what the tenant changed, all of it kept but for the clashes, without what is in a change named as Mine
	New     []Group `json:"new"`     // what the update brings
	Clashes []Clash `json:"clashes"` // still to be chosen
	// Places are where the package changes the app as the tenant last took
	// it, whatever is left of them (forge 97d-1).
	Places []Place `json:"places"`
	// Along are the changes that must be left with those left, by id, and
	// Why what is wrong when that is not enough.
	Along []string `json:"along"`
	Why   []string `json:"why"`
	// Always is what the package changes outside every change it was shown
	// as, which nobody is asked about.
	Always []Group `json:"always"`
}

// maxLines is how many changes of a part are told.
const maxLines = 8

func group(typ, id string, changes []diff.Change, states ...json.RawMessage) Group {
	g := Group{Type: typ, ID: id, Part: diff.PartName(typ, id, states...), Lines: []string{}}
	for _, c := range changes {
		if c.Kind == diff.Moved && typ == "graph" {
			continue // where a step is drawn
		}
		if typ == "prefab" && strings.HasPrefix(c.Path, "prefab:"+id+".from") {
			continue // which version of a shared prefab a copy has taken
		}
		if len(g.Lines) == maxLines {
			g.More++
			continue
		}
		g.Lines = append(g.Lines, diff.Say(typ, id, c))
	}
	return g
}

// keep are an app's picks as a merge's resolutions, by part and path.
func keep(app string, picks []Pick) map[string]map[string]diff.Resolution {
	out := map[string]map[string]diff.Resolution{}
	for _, p := range picks {
		if p.App != app {
			continue
		}
		k := p.Type + "." + p.ID
		if out[k] == nil {
			out[k] = map[string]diff.Resolution{}
		}
		take := "theirs"
		if p.Yours {
			take = "ours"
		}
		out[k][p.Path] = diff.Resolution{Take: take}
	}
	return out
}

// update merges the package over the app. One that takes an update back
// undoes what that did, rather than bringing the version before it.
func (p Package) update(a branches.App, whole bool, keep map[string]map[string]diff.Resolution) ([]branches.MergePart, error) {
	if whole || p.undoes == nil {
		return a.Update(p.Parts, whole, keep)
	}
	a.Taken.Parts = p.undoes
	return a.Update(p.before, false, keep)
}

// Changed reads an app and tells whether its tenant changed it, so that an
// update has something to keep: that they left some of the last one is such
// a thing too.
func Changed(args features.ServiceArgs, d Deps, app string) (branches.App, bool, error) {
	a, err := branches.AppOf(args.Context(), d.Projections, args.Principal.TenantID, app)
	return a, err == nil && (a.Changed() || len(a.Vendor.Left) > 0), err
}

// ReviewChoice is ReviewOf with a person's choice of the package's changes.
// dry is args in the dry run the package was worked out in.
func ReviewChoice(args, dry features.ServiceArgs, d Deps, a branches.App, p Package, picks []Pick, c Choice, mine []Mine) (Review, error) {
	if c.Back {
		return ReviewOf(args, d, a, p, picks, mine)
	}
	along, why, err := p.along(dry, d, a, c.Changes, c.Declined, picks)
	if err != nil {
		return Review{}, err
	}
	some, err := p.Without(a, c.decision(along...))
	if err != nil {
		return Review{}, err
	}
	out, err := ReviewOf(args, d, a, some, picks, mine)
	if err != nil {
		return out, err
	}
	out.Digest, out.Along, out.Why, out.Places = p.Digest, along, why, p.places(a)
	if len(c.Changes) > 0 {
		var rest []Place
		for _, x := range out.Places {
			if !slices.ContainsFunc(c.Changes, func(o Change) bool { return slices.Contains(o.Places, x) }) {
				rest = append(rest, x)
			}
		}
		out.Always, err = p.lines(a, rest)
	}
	return out, err
}

// ReviewOf works out what an update would do, writing nothing.
func ReviewOf(args features.ServiceArgs, d Deps, a branches.App, p Package, picks []Pick, mine []Mine) (Review, error) {
	out := Review{App: p.App, Name: p.Title, Digest: p.Digest, Yours: []Group{}, New: []Group{}, Clashes: []Clash{}, Places: p.places(a), Along: []string{}, Always: []Group{}}
	whose := func(typ, id, path string) string {
		for i := len(mine) - 1; i >= 0; i-- { // the last of them said it
			if mine[i].Did.Touches(typ, id, path) {
				return mine[i].ID
			}
		}
		return ""
	}
	now := map[string]branches.Draft{}
	for _, x := range a.Now {
		now[x.Key()] = x
	}
	for _, o := range a.Own {
		k := o.Type + "." + o.ID
		// Without what a change named did. The places are compared as
		// operations name them, which is not how a diff names a node of a
		// template, so the part is taken as it would be without them.
		changes := o.Changes
		base, end := diff.Definition(o.Type, a.Taken.Parts[k].Value), diff.Definition(o.Type, now[k].Value)
		if said := slices.DeleteFunc(diff.Places(o.Type, o.ID, base, end), func(p string) bool {
			return whose(o.Type, o.ID, strings.TrimSuffix(p, "#order")) == ""
		}); len(said) > 0 && base != nil && end != nil {
			only, _ := diff.Some(o.Type, o.ID, base, end, said)
			changes = diff.Definitions(o.Type, o.ID, base, only)
		} else if len(said) > 0 {
			changes = nil // all of the part is a change's: made by it, or removed
		}
		g := group(o.Type, o.ID, changes, now[k].Value, a.Taken.Parts[k].Value)
		g.Waiting = !manifests.InUse(args, d.Projections, now[k])
		if len(g.Lines) > 0 {
			out.Yours = append(out.Yours, g)
		}
	}
	parts, err := p.update(a, false, keep(p.App, picks))
	if err != nil {
		return out, log.Wrap(err)
	}
	shipped := map[string]json.RawMessage{}
	for _, s := range p.Parts {
		shipped[s.Key()] = s.State
	}
	for _, m := range parts {
		k := m.Type + "." + m.ID
		name := diff.PartName(m.Type, m.ID, now[k].Value, shipped[k])
		for _, c := range m.Conflicts {
			what := diff.Where(m.Type, m.ID, c.Path)
			if what == "" {
				what = "all of it"
			}
			clash := Clash{App: p.App, Type: m.Type, ID: m.ID, Path: c.Path, Part: name, What: what,
				Before: side(c, "base", c.Base, c.Theirs), Yours: side(c, "ours", c.Ours, c.Base), Theirs: side(c, "theirs", c.Theirs, c.Base),
				Changes: touching(mine, m.Type, m.ID, c.Path)}
			if c.Twice != "" { // both came to say it, each at its own place
				clash.What += ", whose words would stand there twice"
				clash.Theirs = "the same words, on " + diff.Where(m.Type, m.ID, c.Twice)
			}
			out.Clashes = append(out.Clashes, clash)
		}
		if g := group(m.Type, m.ID, m.Changes, now[k].Value, shipped[k]); len(g.Lines) > 0 {
			out.New = append(out.New, g)
		}
	}
	together(out.Clashes, mine)
	return out, nil
}

// touching is every change named that did something at a place, in order.
func touching(mine []Mine, typ, id, path string) []string {
	out := []string{}
	for _, m := range mine {
		if m.Did.Touches(typ, id, path) {
			out = append(out, m.ID)
		}
	}
	return out
}

// together gives each clash every change it is bound up with: a change with
// two clashes binds the others at both, so they are decided about as one.
func together(clashes []Clash, mine []Mine) {
	group := map[string]string{} // change → one that stands for its group
	var root func(id string) string
	root = func(id string) string {
		if to, ok := group[id]; ok && to != id {
			return root(to)
		}
		return id
	}
	for _, c := range clashes {
		for _, id := range c.Changes {
			group[root(id)] = root(c.Changes[0])
		}
	}
	for i, c := range clashes {
		if len(c.Changes) == 0 {
			continue
		}
		all := []string{}
		for _, m := range mine {
			if _, ok := group[m.ID]; ok && root(m.ID) == root(c.Changes[0]) {
				all = append(all, m.ID)
			}
		}
		clashes[i].Changes, clashes[i].Change = all, all[len(all)-1]
	}
}

// side is one side of a clash in words, beside the one it is compared with.
func side(c diff.Conflict, name string, v, other any) string {
	switch {
	case !slices.Contains(c.Absent, name):
		return diff.ValueBeside(v, other)
	case slices.Contains(c.Absent, "base"):
		return "nothing"
	}
	return "removed"
}

// refused is a command the bus did not take.
type refused struct {
	command string
	res     bus.Result
}

func (r *refused) Error() string {
	var why []string
	for _, p := range r.res.Problems {
		why = append(why, p.Message)
	}
	if len(why) == 0 {
		why = append(why, r.res.Common.Message)
	}
	return strings.Join(why, "; ")
}

func (r *refused) code() string { return r.res.Common.ErrorCode }

// taking is one update under way.
type taking struct {
	args features.ServiceArgs
	d    Deps
	p    Package
	run  uint64
	n    int
}

func (t *taking) send(typ, target string, a any) (bus.Result, error) {
	t.n++
	raw, err := json.Marshal(a)
	if err != nil {
		return bus.Result{}, log.Wrap(err)
	}
	res := t.d.Bus.Execute(bus.Request{ServiceArgs: t.args, ID: fmt.Sprintf("update-%d-%d", t.run, t.n), RequestID: fmt.Sprintf("update-%d", t.run), Type: typ, Target: target, App: t.p.App, Args: raw})
	if res.Common.Code >= 300 {
		return res, &refused{command: typ, res: res}
	}
	return res, nil
}

// again are the refusals that say somebody changed the app meanwhile: the
// update is worked out again from what is there now.
var again = []string{"vendor_moved", "merge_stale", "merge_not_found", "app_uncommitted", "conflict", "app_commit_not_head"}

// Moved reports whether an error of Publish says that the app was changed
// meanwhile, so that it may be tried again.
func Moved(err error) bool { return is(err, again...) }

func is(err error, codes ...string) bool {
	r, ok := err.(*refused)
	return ok && slices.Contains(codes, r.code())
}

// ErrClashes says that a person must choose first.
var ErrClashes = log.Code("update_clashes").Errorf("you and the update changed the same thing: choose which stays")

// Take updates the app: args are the tenant's service principal's. With
// whole it goes back to what the package holds, whatever the tenant
// changed, which stays in the app's history. An open clash is ErrClashes,
// and a result that could not be published is refused by name, both
// before anything the tenant has is changed.
func Take(args features.ServiceArgs, d Deps, p Package, whole bool, picks []Pick) error {
	t := &taking{args: args, d: d, p: p, run: features.NewTSID()}
	var err error
	for try := 0; try < 5; try++ {
		if try > 0 {
			time.Sleep(time.Duration(try) * 50 * time.Millisecond)
		}
		if err = t.take(whole, picks); err == nil || !is(err, again...) {
			return err
		}
	}
	return err
}

func (t *taking) take(whole bool, picks []Pick) error {
	ctx, tenant, app := t.args.Context(), t.args.Principal.TenantID, t.p.App
	// An update that landed and stopped before it was committed
	landed, err := branches.LandedUpdate(ctx, t.d.Projections, tenant, app)
	if err != nil {
		return log.Wrap(err)
	}
	if landed != "" {
		if err := t.commit(landed); err != nil {
			return err
		}
	}
	a, err := branches.AppOf(ctx, t.d.Projections, tenant, app)
	if err != nil {
		return log.Wrap(err)
	}
	chosen := keep(app, picks)
	parts, err := t.p.update(a, whole, chosen)
	if err != nil {
		return log.Wrap(err)
	}
	after := map[string]json.RawMessage{}
	for _, m := range parts {
		if len(m.Conflicts) > 0 {
			return ErrClashes
		}
		if !m.Removed {
			after[m.Type+"."+m.ID] = m.Candidate
		}
	}
	if _, err := t.send("app.update.check", app, map[string]any{"parts": after}); err != nil {
		return err
	}

	// The package, on its own branch
	message, what := t.p.Title+" as Axiom ships it", "What was changed here before the update"
	if t.p.isBack {
		message, what = t.p.Title+" as it was before the last update", "What was changed here before the update was taken back"
	}
	if a.Vendor.Shipped != t.p.Digest {
		if _, err := t.send("app.vendor.put", "", map[string]any{"app": app, "branch": a.VendorAs, "digest": t.p.Digest, "base": a.BaseRefs(), "parts": t.p.Parts}); err != nil {
			return err
		}
		left := t.p.left
		if left == nil {
			left = []branches.LeftPlace{}
		}
		if _, err := t.send("app.vendor.commit", "", map[string]any{"app": app, "branch": a.VendorAs, "digest": t.p.Digest, "message": message, "left": left}); err != nil {
			return err
		}
	}
	// What the tenant changed and did not commit, as its own
	if _, err := t.send("app.commit", "", map[string]any{"app": app, "message": what}); err != nil && !is(err, "nothing_to_commit") {
		return err
	}
	switch res, err := t.send("app.merge.request", "", map[string]any{"app": app, "source": a.VendorAs, "whole": whole}); {
	case is(err, "nothing_to_merge"): // it holds all of it
	case err != nil:
		return err
	default:
		if err := t.land(res.Target, chosen); err != nil {
			return err
		}
	}
	return t.publish()
}

// land settles a merge as chosen, lands and commits it.
func (t *taking) land(merge string, chosen map[string]map[string]diff.Resolution) error {
	ctx, tenant := t.args.Context(), t.args.Principal.TenantID
	for {
		if err := t.d.Projections.Settle(ctx, tenant, branches.MergeProjector); err != nil {
			return log.Wrap(err)
		}
		m, ok := branches.GetMerge(ctx, t.d.Projections, tenant, merge)
		if !ok {
			return log.Errorf("the update's merge is gone")
		}
		if m.Open == 0 {
			break
		}
		if !t.settle(m, chosen) {
			return ErrClashes // changed since they chose
		}
	}
	if _, err := t.send("app.merge.complete", "", map[string]any{"merge": merge}); err != nil {
		return err
	}
	return t.commit(merge)
}

// settle resolves the first open conflict that was chosen; false when none
// of them was.
func (t *taking) settle(m branches.Merge, chosen map[string]map[string]diff.Resolution) bool {
	for _, p := range m.Parts {
		for _, c := range p.Conflicts {
			if r, ok := chosen[p.Type+"."+p.ID][c.Path]; ok {
				_, err := t.send("app.merge.resolve", "", map[string]any{"merge": m.ID, "type": p.Type, "id": p.ID, "path": c.Path, "take": r.Take})
				return err == nil
			}
		}
	}
	return false
}

func (t *taking) commit(merge string) error {
	message := "Update of " + t.p.Title
	if t.p.isBack {
		message = "Update of " + t.p.Title + " taken back"
	}
	_, err := t.send("app.commit", "", map[string]any{"app": t.p.App, "message": message, "merge": merge})
	if is(err, "merge_merged") {
		return nil // by another process
	}
	return err
}

// Publish publishes what is committed on an app's main, unless the last
// version is it, and takes the install to it, as whoever args are (forge
// 97c-2). Done again, it does what is left to do.
func Publish(args features.ServiceArgs, d Deps, app string) error {
	return (&taking{args: args, d: d, p: Package{App: app}, run: features.NewTSID()}).publish()
}

// publish publishes main's head, unless the last version is it, and takes
// the install to it.
func (t *taking) publish() error {
	ctx, tenant, app := t.args.Context(), t.args.Principal.TenantID, t.p.App
	a, err := branches.HeadOf(ctx, t.d.Projections, tenant, app)
	if err != nil {
		return log.Wrap(err)
	}
	settle := func() error {
		for _, pr := range []string{manifests.DraftProjector, manifests.VersionProjector, installs.Projector} {
			if err := t.d.Projections.Settle(ctx, tenant, pr); err != nil {
				return log.Wrap(err)
			}
		}
		return nil
	}
	if err := settle(); err != nil {
		return err
	}
	v, ok := manifests.GetVersion(t.args, t.d.Projections, app, 0)
	if !ok || v.Commit != a {
		if _, err := t.send("app.publish", app, map[string]any{"commit": a, "once": true}); err != nil {
			return err
		}
		if err := settle(); err != nil {
			return err
		}
		if v, ok = manifests.GetVersion(t.args, t.d.Projections, app, 0); !ok {
			return log.Errorf("the published version of %s cannot be read", app)
		}
	}
	in, _ := installs.Get(ctx, t.d.Projections, tenant, app)
	typ := ""
	switch {
	case !in.Installed():
		typ = "app.install"
	case in.Version.Version < v.Version:
		typ = "app.upgrade"
	default:
		return nil
	}
	res, err := t.send(typ, app, map[string]any{})
	if err != nil {
		// Another process may have taken it there
		if in, ok := installs.Get(ctx, t.d.Projections, tenant, app); ok && in.Installed() && in.Version.Version >= v.Version {
			return nil
		}
		return err
	}
	_, err = t.d.Projections.WaitFor(ctx, tenant, installs.Projector, live.Target{Type: installs.TargetType, ID: app}.Key(), res.Seq, 5*time.Second)
	return err
}
