package replay_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/apps/replay"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/ui"
	uicomponents "github.com/SgtFlame/foundation/backend/features/ui/components"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

type m = map[string]any

// fixture is one server process over a JetStream.
type fixture struct {
	t    *testing.T
	reg  *extensions.Registry
	bus  *bus.Bus
	p    *project.Projections
	name string
	n    *atomic.Int64
}

func setup(t *testing.T) *fixture {
	return process(t, natsd.StartTest(t), "a", new(atomic.Int64))
}

func process(t *testing.T, srv *natsd.Server, name string, n *atomic.Int64) *fixture {
	t.Helper()
	reg := extensions.NewRegistry()
	cognitionnodes.Contribute(reg)
	uinodes.Contribute(reg)
	if err := uicomponents.Contribute(reg); err != nil {
		t.Fatal(err)
	}
	var (
		nodeDeps   livenodes.Deps
		draftDeps  drafts.Deps
		entityDeps entities.Deps
		prefabDeps prefabs.Deps
		appDeps    manifests.Deps
		branchDeps branches.Deps
		undoDeps   ops.Deps
	)
	livenodes.Contribute(reg, func() livenodes.Deps { return nodeDeps })
	drafts.Contribute(reg, func() drafts.Deps { return draftDeps })
	entities.Contribute(reg, func() entities.Deps { return entityDeps })
	prefabs.Contribute(reg, func() prefabs.Deps { return prefabDeps })
	manifests.Contribute(reg, func() manifests.Deps { return appDeps })
	branches.Contribute(reg, func() branches.Deps { return branchDeps })
	ops.Contribute(reg)
	ops.ContributeUndo(reg, func() ops.Deps { return undoDeps })
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(cognition.Models(), records.Models(), ui.Models(), apps.Models())...); err != nil {
		t.Fatal(err)
	}
	p := project.New(srv.JS(), reg)
	t.Cleanup(p.Close)
	eng := engine.New(traces.In(gdb), reg, nil)
	eng.SetSource(drafts.Source{Store: p})
	f := &fixture{t: t, reg: reg, bus: bus.New(p), p: p, name: name, n: n}
	nodeDeps = livenodes.Deps{Engine: eng, Bus: f.bus, Subscriptions: subscribe.New(p, reg), Store: p}
	draftDeps = drafts.Deps{Engine: eng, Projections: p}
	entityDeps = entities.Deps{Projections: p, DB: gdb}
	prefabDeps = prefabs.Deps{Projections: p, DB: gdb}
	appDeps = manifests.Deps{Projections: p, DB: gdb}
	branchDeps = branches.Deps{Projections: p}
	undoDeps = ops.Deps{Bus: f.bus, Store: p}
	return f
}

var ada = features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 1, TenantID: 1}}

func (f *fixture) id() string { return fmt.Sprintf("%s%d", f.name, f.n.Add(1)) }

// do sends a command on a branch ("" for main) of the Tasks app.
func (f *fixture) do(branch, typ, target string, a any) bus.Result {
	f.t.Helper()
	raw, _ := json.Marshal(a)
	res := f.bus.Execute(bus.Request{ServiceArgs: ada, ID: f.id(), Type: typ, Target: target, App: "tasks", Branch: branch, Args: raw})
	if res.Common.Code >= 300 {
		f.t.Fatalf("%s on %s (branch %q): %s %+v", typ, target, branch, res.Common.Message, res.Problems)
	}
	return res
}

func node(typ, key string, props m) m {
	n := m{"type": typ}
	if key != "" {
		n["key"] = key
	}
	if props != nil {
		n["props"] = props
	}
	return n
}

func label(key, text string) m { return node("mui.text", key, m{"text": text}) }

// tasks makes the Tasks app on main: a page of three texts, an entity type,
// a query and a page in the manifest.
func (f *fixture) tasks() {
	own := "app:tasks"
	f.do("", "app.create", "tasks", m{"name": "Tasks"})
	f.do("", "entity.create", "task", m{"name": "Task", "owner": own, "fields": []m{
		{"name": "title", "type": "text"},
		{"name": "status", "type": "enum", "options": []m{{"id": "open", "name": "Open"}, {"id": "done", "name": "Done"}}}}})
	f.do("", "prefab.create", "myTasks", m{"name": "My tasks", "owner": own})
	f.do("", "prefab.setInterface", "myTasks", m{"props": m{"who": m{"type": "string", "description": "Whose"}}})
	root := node("mui.stack", "root", nil)
	root["children"] = []m{label("title", "Tasks"), label("due", "Due"), label("foot", "End")}
	f.do("", "prefab.insertNode", "myTasks", m{"node": root})
	f.do("", "bp.create", "qry-tasks-mine", m{"kind": "data.query", "name": "Mine", "owner": own, "spec": m{"query": "mine", "title": "Mine", "description": "My tasks", "action": "record.read"}})
	f.do("", "app.addEntity", "tasks", m{"entity": "task"})
	f.do("", "app.addPage", "tasks", m{"route": "/mine", "prefab": "myTasks", "title": "Mine"})
	f.do("", "app.setNav", "tasks", m{"nav": []m{{"route": "/mine", "title": "Mine"}}})
}

// branch makes a branch of main as it is now.
func (f *fixture) branch(names ...string) {
	f.t.Helper()
	_ = f.p.Settle(context.Background(), 1, branches.Projector)
	if rec, ok := branches.GetRecord(context.Background(), f.p, 1, "tasks", "main"); ok {
		raw, _ := json.Marshal(m{"app": "tasks", "message": "Next", "expectedHead": rec.Head})
		_ = f.bus.Execute(bus.Request{ServiceArgs: ada, ID: f.id(), Type: "app.commit", App: "tasks", Args: raw}) // nothing to commit is fine
	}
	for _, name := range names {
		f.do("", "app.branch.create", "", m{"app": "tasks", "name": name, "title": name})
	}
}

func (f *fixture) deps() replay.Deps { return replay.Deps{Projections: f.p, Bus: f.bus} }

func (f *fixture) capture(branch string) replay.Change {
	f.t.Helper()
	c, failed := replay.Capture(ada, f.deps(), live.Branch{App: "tasks", Name: branch})
	if failed != nil {
		f.t.Fatalf("capture %s: %+v", branch, failed)
	}
	// What is kept is JSON, so a replay is always of what came back from it
	raw, err := json.Marshal(c)
	if err != nil {
		f.t.Fatal(err)
	}
	var back replay.Change
	if err := json.Unmarshal(raw, &back); err != nil {
		f.t.Fatal(err)
	}
	return back
}

func (f *fixture) replay(c replay.Change, onto string) replay.Result {
	f.t.Helper()
	res, failed := replay.Replay(ada, f.deps(), replay.Args{Change: c, Onto: live.Branch{App: "tasks", Name: onto}, Request: f.id()})
	if failed != nil {
		f.t.Fatalf("replay onto %s: %+v", onto, failed)
	}
	return res
}

func (f *fixture) lands(c replay.Change, onto string) replay.Result {
	f.t.Helper()
	res := f.replay(c, onto)
	if res.Status != replay.Done {
		f.t.Fatalf("replay onto %s: %s %+v", onto, res.Status, res.Misfits)
	}
	return res
}

// misfits replays a change that does not fit, checking that nothing was
// written, and gives the misfits as "<op> <code> <path>".
func (f *fixture) misfits(c replay.Change, onto string) []string {
	f.t.Helper()
	was := f.last()
	res := f.replay(c, onto)
	if res.Status != replay.Misfits || len(res.Misfits) == 0 {
		f.t.Fatalf("replay onto %s: %+v", onto, res)
	}
	if now := f.last(); now != was {
		f.t.Fatalf("a change that does not fit wrote something: %d, then %d", was, now)
	}
	var out []string
	for _, x := range res.Misfits {
		if x.Message == "" {
			f.t.Errorf("a misfit without its reason: %+v", x)
		}
		out = append(out, fmt.Sprintf("%d %s %s", x.Op, x.Code, x.Path))
	}
	return out
}

// last is the definitions' last sequence.
func (f *fixture) last() uint64 {
	s, err := f.p.Stream(context.Background(), 1, live.AreaDefinitions)
	if err != nil {
		f.t.Fatal(err)
	}
	info, err := s.Info(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return info.State.LastSeq
}

func (f *fixture) raw(branch, projector, key string) json.RawMessage {
	f.t.Helper()
	if err := f.p.Settle(context.Background(), 1, projector); err != nil {
		f.t.Fatal(err)
	}
	v, ok, err := live.OnBranch(f.p, f.reg, live.Branch{App: "tasks", Name: branch}).Get(context.Background(), 1, projector, key)
	if err != nil {
		f.t.Fatal(err)
	}
	if !ok {
		return nil
	}
	return v.Value
}

func (f *fixture) page(branch string) ui.Prefab {
	f.t.Helper()
	var d prefabs.Draft
	if err := json.Unmarshal(f.raw(branch, prefabs.DraftProjector, "prefab.myTasks"), &d); err != nil {
		f.t.Fatal(err)
	}
	return d.Prefab
}

func (f *fixture) manifest(branch string) apps.Manifest {
	f.t.Helper()
	var d manifests.Draft
	if err := json.Unmarshal(f.raw(branch, manifests.DraftProjector, "app.tasks"), &d); err != nil {
		f.t.Fatal(err)
	}
	return d.Manifest
}

func (f *fixture) graph(branch string) cognition.Graph {
	f.t.Helper()
	var d drafts.Draft
	if err := json.Unmarshal(f.raw(branch, drafts.DraftProjector, "graph.qry-tasks-mine"), &d); err != nil {
		f.t.Fatal(err)
	}
	return d.Graph
}

// tree is a page as "key(text) key(text)", its root's children in order.
func (f *fixture) tree(branch string) string {
	f.t.Helper()
	var draw func(l []*ui.Node) string
	draw = func(l []*ui.Node) string {
		var out []string
		for _, n := range l {
			s := n.Key
			if t, ok := n.Props["text"].(string); ok {
				s += "(" + t + ")"
			}
			if len(n.Children) > 0 {
				s += "[" + draw(n.Children) + "]"
			}
			out = append(out, s)
		}
		return strings.Join(out, " ")
	}
	return draw(f.page(branch).Template.Children)
}

func want(t *testing.T, what, got, expect string) {
	t.Helper()
	if got != expect {
		t.Errorf("%s:\n got %s\nwant %s", what, got, expect)
	}
}

// A change lands on a newer version with both sides' work kept, in the
// place it was put, whatever was added around it.
func TestReplayKeepsBothSides(t *testing.T) {
	f := setup(t)
	f.tasks()
	f.branch("mine")
	f.do("mine", "prefab.insertNode", "myTasks", m{"parentPath": "root", "index": 1, "node": label("owner", "Owner")})
	f.do("mine", "prefab.updateNode", "myTasks", m{"path": "root/title", "props": m{"text": "Our tasks"}})
	f.do("mine", "prefab.moveNode", "myTasks", m{"path": "root/foot", "parentPath": "root", "index": 0})
	f.do("mine", "prefab.setInterface", "myTasks", m{"props": m{"who": m{"type": "string", "description": "Whose"}, "team": m{"type": "string", "description": "Which team's"}}})
	f.do("mine", "entity.updateField", "task", m{"field": "status", "options": []m{{"id": "open", "name": "Open"}, {"id": "waiting", "name": "Waiting"}, {"id": "done", "name": "Done"}}})
	f.do("mine", "app.setNav", "tasks", m{"nav": []m{{"route": "/mine", "title": "Mine"}, {"route": "/mine", "title": "Again"}}})
	change := f.capture("mine")
	if len(change.Ops) != 6 || len(change.Parts) != 3 {
		t.Fatalf("the change has %d operations on %d parts", len(change.Ops), len(change.Parts))
	}

	// The newer version
	f.do("", "prefab.insertNode", "myTasks", m{"parentPath": "root", "index": 0, "node": label("banner", "New")})
	f.do("", "prefab.updateNode", "myTasks", m{"path": "root/due", "props": m{"text": "Due soon"}})
	f.do("", "prefab.updateNode", "myTasks", m{"path": "root/title", "props": m{"variant": "subtitle1"}})
	f.do("", "prefab.setInterface", "myTasks", m{"props": m{"who": m{"type": "string", "description": "Whose"}, "limit": m{"type": "number", "description": "How many"}}})
	f.do("", "entity.updateField", "task", m{"field": "status", "options": []m{{"id": "open", "name": "Open"}, {"id": "done", "name": "Done"}, {"id": "dropped", "name": "Dropped"}}})
	f.do("", "entity.addField", "task", m{"name": "priority", "type": "number"})
	f.branch("next")

	// Asked first, it says that it fits and writes nothing
	was := f.last()
	res, failed := replay.Replay(ada, f.deps(), replay.Args{Change: change, Onto: live.Branch{App: "tasks", Name: "next"}, Request: f.id(), DryRun: true})
	if failed != nil || res.Status != replay.Fits || res.Ops != 6 || f.last() != was {
		t.Fatalf("a dry run: %+v %+v", res, failed)
	}
	if res := f.lands(change, "next"); res.Ops != 6 || res.Seq == 0 {
		t.Fatalf("%+v", res)
	}
	want(t, "the page", f.tree("next"), "banner(New) foot(End) title(Our tasks) owner(Owner) due(Due soon)")
	page := f.page("next")
	if page.Template.Children[2].Props["variant"] != "subtitle1" {
		t.Errorf("the newer version's property is gone: %+v", page.Template.Children[2].Props)
	}
	for _, p := range []string{"who", "team", "limit"} {
		if _, ok := page.Props[p]; !ok {
			t.Errorf("the prop %s is gone", p)
		}
	}
	var e entities.Draft
	_ = json.Unmarshal(f.raw("next", entities.DraftProjector, "entity.task"), &e)
	var fields []string
	for _, x := range e.Entity.Fields {
		s := x.ID
		for _, o := range x.Options {
			s += "/" + o.ID
		}
		fields = append(fields, s)
	}
	want(t, "the fields", strings.Join(fields, " "), "title status/open/waiting/done/dropped priority")
	if nav := f.manifest("next").Nav; len(nav) != 2 {
		t.Errorf("the navigation: %+v", nav)
	}
	want(t, "main", f.tree(""), "banner(New) title(Tasks) due(Due soon) foot(End)")

	// Done again, it is there already
	was = f.last()
	if res := f.replay(change, "next"); res.Status != replay.Already || f.last() != was {
		t.Errorf("a second replay: %+v", res)
	}
}

// Three changes of one page all land, whatever the order, though each made
// a node its command gave the same key.
func TestReplaySeveralChangesOfOnePage(t *testing.T) {
	f := setup(t)
	f.tasks()
	f.branch("c1", "c2", "c3")
	f.do("c1", "prefab.insertNode", "myTasks", m{"parentPath": "root", "index": 1, "node": label("", "One")})
	f.do("c1", "prefab.updateNode", "myTasks", m{"path": "root/text", "props": m{"variant": "caption"}})
	f.do("c2", "prefab.insertNode", "myTasks", m{"parentPath": "root", "index": 1, "node": label("", "Two")})
	f.do("c2", "prefab.wrapNodes", "myTasks", m{"paths": []string{"root/text"}, "wrapper": node("mui.box", "", nil)})
	f.do("c3", "prefab.insertNode", "myTasks", m{"parentPath": "root", "node": label("", "Three")})
	f.do("c3", "prefab.updateNode", "myTasks", m{"path": "root/title", "props": m{"text": "All"}})
	changes := map[string]replay.Change{}
	for _, c := range []string{"c1", "c2", "c3"} {
		changes[c] = f.capture(c)
	}
	for i, order := range [][]string{{"c1", "c2", "c3"}, {"c3", "c2", "c1"}, {"c2", "c3", "c1"}} {
		onto := fmt.Sprintf("order%d", i)
		f.branch(onto)
		renamed := 0
		for _, c := range order {
			renamed += len(f.lands(changes[c], onto).Renamed)
		}
		if renamed != 2 {
			t.Errorf("%v: %d nodes renamed", order, renamed)
		}
		page := f.tree(onto)
		for _, s := range []string{"title(All)", "(One)", "box[", "(Two)]", "(Three)"} {
			if !strings.Contains(page, s) {
				t.Errorf("%v: %s is not in %s", order, s, page)
			}
		}
		var one *ui.Node
		for _, n := range f.page(onto).Template.Children {
			if n.Props["text"] == "One" {
				one = n
			}
		}
		if one == nil || one.Props["variant"] != "caption" {
			t.Errorf("%v: the second operation did not follow the renamed node: %+v", order, one)
		}
	}
}

// Graphs give their nodes numbers, so two changes to one graph make the
// same ones.
func TestReplayRenumbersGraphNodes(t *testing.T) {
	f := setup(t)
	f.tasks()
	f.branch("g1", "g2")
	f.do("g1", "bp.addNode", "qry-tasks-mine", m{"type": "data.compare", "config": m{"op": "=="}})
	f.do("g2", "bp.addNode", "qry-tasks-mine", m{"type": "data.math", "config": m{"op": "+"}})
	f.do("g2", "bp.addNode", "qry-tasks-mine", m{"type": "data.math", "config": m{"op": "-"}})
	f.do("g2", "bp.connect", "qry-tasks-mine", m{"from": m{"node": "n1", "pin": "result"}, "to": m{"node": "n2", "pin": "a"}})
	g1, g2 := f.capture("g1"), f.capture("g2")
	f.branch("both")
	f.lands(g1, "both")
	res := f.lands(g2, "both")
	if len(res.Renamed) != 1 || res.Renamed[0].From != "n1" || res.Renamed[0].To != "n3" {
		t.Fatalf("renamed: %+v", res.Renamed)
	}
	g := f.graph("both")
	types := map[string]string{}
	for _, n := range g.Nodes {
		types[n.ID] = n.Type
	}
	if types["n1"] != "data.compare" || types["n2"] != "data.math" || types["n3"] != "data.math" || len(g.Edges) != 1 || g.Edges[0].From.Node != "n3" || g.Edges[0].To.Node != "n2" {
		t.Fatalf("the graph: %v %+v", types, g.Edges)
	}
}

// What no longer fits is named, all of it, and none of the change is
// written: not the part of it that would have fitted either.
func TestReplayMisfits(t *testing.T) {
	f := setup(t)
	f.tasks()
	f.branch("mine")
	f.do("mine", "app.updatePage", "tasks", m{"route": "/mine", "description": "This one fits"})
	f.do("mine", "prefab.updateNode", "myTasks", m{"path": "root/title", "props": m{"text": "Ours"}})
	f.do("mine", "prefab.updateNode", "myTasks", m{"path": "root/due", "props": m{"text": "When"}})
	f.do("mine", "entity.addField", "task", m{"name": "Size", "type": "text"})
	change := f.capture("mine")

	f.do("", "prefab.updateNode", "myTasks", m{"path": "root/title", "props": m{"text": "Theirs"}})
	f.do("", "prefab.removeNode", "myTasks", m{"path": "root/due"})
	f.do("", "entity.addField", "task", m{"name": "Size", "type": "number"})
	f.branch("next")
	got := f.misfits(change, "next")
	slices.Sort(got)
	want(t, "the misfits", strings.Join(got, "\n"), strings.Join([]string{
		"1 changed_since prefab:myTasks.template.children[title].props.text",
		"2 gone prefab:myTasks.template.children[due]",
		"3 changed_since entity:task.fields[size].type"}, "\n"))
	res := f.replay(change, "next")
	c := res.Misfits[0].Conflict
	if c == nil || c.Base != "Tasks" || c.Ours != "Theirs" || c.Theirs != "Ours" {
		t.Errorf("the values either side: %+v", c)
	}
	if d := f.manifest("next").Pages[0].Description; d != "" {
		t.Errorf("half of the change was done: %s", d)
	}
}

// An operation its command accepts may still take away what the newer
// version has, and does not fit then.
func TestReplayTakesNothingBack(t *testing.T) {
	f := setup(t)
	f.tasks()
	f.do("", "bp.addNode", "qry-tasks-mine", m{"type": "data.math", "id": "one", "config": m{"op": "+"}})
	f.do("", "bp.addNode", "qry-tasks-mine", m{"type": "data.math", "id": "two", "config": m{"op": "+"}})
	f.do("", "bp.addNode", "qry-tasks-mine", m{"type": "data.math", "id": "sum", "config": m{"op": "+"}})
	f.branch("mine")
	join := func(from string) m {
		return m{"from": m{"node": from, "pin": "result"}, "to": m{"node": "sum", "pin": "a"}}
	}
	f.do("mine", "bp.connect", "qry-tasks-mine", join("one"))
	change := f.capture("mine")
	f.do("", "bp.connect", "qry-tasks-mine", join("two"))
	f.branch("next")
	want(t, "an input the newer version feeds", strings.Join(f.misfits(change, "next"), "\n"), "0 takes_back graph:qry-tasks-mine.edges[two.result->sum.a]")
}

// Two sides that put one list in different orders do not fit; one that did
// alone does.
func TestReplayOrders(t *testing.T) {
	f := setup(t)
	f.tasks()
	f.branch("mine")
	f.do("mine", "prefab.moveNode", "myTasks", m{"path": "root/foot", "parentPath": "root", "index": 0})
	change := f.capture("mine")
	f.do("", "prefab.insertNode", "myTasks", m{"parentPath": "root", "index": 0, "node": label("banner", "New")})
	f.branch("added")
	f.lands(change, "added")
	want(t, "the page", f.tree("added"), "banner(New) foot(End) title(Tasks) due(Due)")
	f.do("", "prefab.moveNode", "myTasks", m{"path": "root/title", "parentPath": "root"})
	f.branch("moved")
	want(t, "both moved", strings.Join(f.misfits(change, "moved"), "\n"), "0 changed_since prefab:myTasks.template.children")
}

// What was taken back is not part of a change; what was made on the branch
// comes with it, and what it removed goes.
func TestCaptureLeavesOutWhatWasTakenBack(t *testing.T) {
	f := setup(t)
	f.tasks()
	f.do("", "prefab.create", "old", m{"name": "Old", "owner": "app:tasks"})
	f.branch("mine")
	undone := f.do("mine", "prefab.updateNode", "myTasks", m{"path": "root/title", "props": m{"text": "Oops"}})
	if _, failed := ops.Undo(ada, ops.Deps{Bus: f.bus, Store: f.p}, ops.UndoArgs{Request: undone.RequestID}, false, ""); failed != nil {
		t.Fatalf("undo: %+v", failed)
	}
	f.do("mine", "entity.updateField", "task", m{"field": "title", "description": "Discarded"})
	f.do("", "app.discard", "", m{"app": "tasks", "branch": "mine", "type": "entity", "id": "task"})
	f.do("mine", "prefab.create", "report", m{"name": "Report", "owner": "app:tasks"})
	f.do("mine", "prefab.insertNode", "report", m{"node": label("", "Report")})
	f.do("mine", "app.addPage", "tasks", m{"route": "/report", "prefab": "report", "title": "Report", "index": 0})
	f.do("mine", "prefab.delete", "old", m{})
	change := f.capture("mine")
	var got []string
	for _, op := range change.Ops {
		got = append(got, op.Command)
	}
	want(t, "the operations", strings.Join(got, " "), "prefab.create prefab.insertNode app.addPage prefab.delete")
	f.do("", "app.addPage", "tasks", m{"route": "/all", "prefab": "myTasks", "title": "All"})
	f.branch("next")
	f.lands(change, "next")
	var routes []string
	for _, p := range f.manifest("next").Pages {
		routes = append(routes, p.Route)
	}
	want(t, "the pages", strings.Join(routes, " "), "/report /mine /all")
	var d prefabs.Draft
	_ = json.Unmarshal(f.raw("next", prefabs.DraftProjector, "prefab.old"), &d)
	if !d.Deleted {
		t.Error("the prefab the change deleted is there")
	}

	// Discarded back to a commit: what came before it stays
	_ = f.p.Settle(context.Background(), 1, branches.Projector)
	f.branch("later")
	f.do("later", "prefab.updateNode", "myTasks", m{"path": "root/title", "props": m{"text": "Kept"}})
	rec, _ := branches.GetRecord(context.Background(), f.p, 1, "tasks", "later")
	f.do("", "app.commit", "", m{"app": "tasks", "branch": "later", "message": "Kept", "expectedHead": rec.Head})
	f.do("later", "prefab.updateNode", "myTasks", m{"path": "root/title", "props": m{"text": "Dropped"}})
	f.do("", "app.discard", "", m{"app": "tasks", "branch": "later", "type": "prefab", "id": "myTasks"})
	change = f.capture("later")
	if len(change.Ops) != 1 || !strings.Contains(string(change.Ops[0].Args), "Kept") {
		t.Errorf("after a discard to a commit: %+v", change.Ops)
	}
}

// A part changed by something no operation holds cannot be replayed, and
// says so.
func TestReplayOfWhatIsNotRecorded(t *testing.T) {
	f := setup(t)
	f.tasks()
	f.branch("mine")
	f.do("mine", "prefab.updateNode", "myTasks", m{"path": "root/title", "props": m{"text": "Ours"}})
	change := f.capture("mine")
	change.Parts[0].Unexplained = "app.merge.complete"
	f.branch("next")
	want(t, "the misfits", strings.Join(f.misfits(change, "next"), "\n"), "-1 not_recorded prefab:myTasks")

	// A merge into the branch writes the merged parts, not operations
	f.branch("other", "merged")
	f.do("other", "prefab.setInfo", "myTasks", m{"description": "From the other"})
	f.do("", "app.commit", "", m{"app": "tasks", "branch": "other", "message": "Other"})
	merge := f.do("", "app.merge.request", "", m{"app": "tasks", "source": "other", "target": "merged"}).Target
	f.do("", "app.merge.approve", "", m{"merge": merge})
	f.do("", "app.merge.complete", "", m{"merge": merge})
	if c := f.capture("merged"); len(c.Parts) != 1 || c.Parts[0].Unexplained != "app.merge.complete" {
		t.Errorf("a branch another was merged into: %+v", c)
	}
}

// An operation may fit everything it touches and still be refused, by a rule
// about something else; and removing what the newer version worked on is not
// done over it.
func TestReplayRefusedByItsCommand(t *testing.T) {
	f := setup(t)
	f.tasks()
	f.do("", "prefab.create", "other", m{"name": "Other", "owner": "app:tasks"})
	f.branch("adds", "removes")
	f.do("adds", "app.addPage", "tasks", m{"route": "/other", "prefab": "other", "title": "Other"})
	f.do("adds", "app.updatePage", "tasks", m{"route": "/other", "title": "Others"})
	f.do("removes", "prefab.removeNode", "myTasks", m{"path": "root/due"})
	adds, removes := f.capture("adds"), f.capture("removes")
	f.do("", "app.addPage", "tasks", m{"route": "/other", "prefab": "myTasks", "title": "Other"})
	f.do("", "prefab.updateNode", "myTasks", m{"path": "root/due", "props": m{"text": "Due soon"}})
	f.branch("next")
	for _, got := range f.misfits(adds, "next") {
		if !strings.Contains(got, "app:tasks.pages[/other].") {
			t.Errorf("a page both made: %s", got)
		}
	}
	want(t, "a node removed that the newer version changed", strings.Join(f.misfits(removes, "next"), "\n"), "0 changed_since prefab:myTasks.template.children[due]")

	f.do("", "app.addPage", "tasks", m{"route": "/all", "prefab": "myTasks", "title": "All"})
	f.branch("home")
	f.do("home", "app.updatePage", "tasks", m{"route": "/mine", "description": "Fits"})
	f.do("home", "app.setInfo", "tasks", m{"home": "/all"})
	home := f.capture("home")
	f.do("", "app.removePage", "tasks", m{"route": "/all"})
	f.branch("without")
	want(t, "a home that is gone", strings.Join(f.misfits(home, "without"), "\n"), "1 refused app:tasks.home")
}

// A branch that was worked on, and put back, takes a change like any other.
func TestReplayOntoABranchInUse(t *testing.T) {
	f := setup(t)
	f.tasks()
	f.branch("mine", "next")
	f.do("mine", "prefab.updateNode", "myTasks", m{"path": "root/title", "props": m{"text": "Ours"}})
	change := f.capture("mine")
	f.do("next", "prefab.updateNode", "myTasks", m{"path": "root/foot", "props": m{"text": "Put back"}})
	f.do("", "app.discard", "", m{"app": "tasks", "branch": "next", "type": "prefab", "id": "myTasks"})
	f.lands(change, "next")
	want(t, "after a discard", f.tree("next"), "title(Ours) due(Due) foot(End)")
	f.do("next", "prefab.updateNode", "myTasks", m{"path": "root/title", "props": m{"text": "Tasks"}})
	f.do("next", "prefab.updateNode", "myTasks", m{"path": "root/foot", "props": m{"text": "Kept"}})
	f.lands(change, "next")
	want(t, "over the branch's own work", f.tree("next"), "title(Ours) due(Due) foot(Kept)")
}

func TestReplayRefusesWhereItMayNotGo(t *testing.T) {
	f := setup(t)
	f.tasks()
	f.branch("mine", "closed")
	f.do("mine", "prefab.setInfo", "myTasks", m{"description": "Ours"})
	change := f.capture("mine")
	f.do("", "app.branch.abandon", "", m{"app": "tasks", "branch": "closed"})
	for code, onto := range map[string]live.Branch{
		"not_a_branch": {App: "tasks"}, "other_app": {App: "mail", Name: "x"}, "branch_not_found": {App: "tasks", Name: "none"}, "branch_closed": {App: "tasks", Name: "closed"},
	} {
		if _, failed := replay.Replay(ada, f.deps(), replay.Args{Change: change, Onto: onto, Request: f.id()}); failed == nil || failed.ErrorCode != code {
			t.Errorf("onto %s: %+v, not %s", onto, failed, code)
		}
	}
	if _, failed := replay.Capture(ada, f.deps(), live.Branch{App: "tasks"}); failed == nil {
		t.Error("main was captured as a change")
	}
}

// Two server processes replay two changes onto one branch at once: both
// land, each worked out against what the other left; and one change sent by
// both is done once.
func TestReplayFromTwoProcesses(t *testing.T) {
	srv := natsd.StartTest(t)
	n := new(atomic.Int64)
	a, b := process(t, srv, "a", n), process(t, srv, "b", n)
	a.tasks()
	const each = 4
	var names []string
	for i := range each * 2 {
		names = append(names, fmt.Sprintf("c%d", i))
	}
	a.branch(names...)
	changes := make([]replay.Change, len(names))
	for i, name := range names {
		a.do(name, "prefab.insertNode", "myTasks", m{"parentPath": "root", "index": 1, "node": label("", name)})
		changes[i] = a.capture(name)
	}
	a.branch("next")
	var wg sync.WaitGroup
	run := func(f *fixture, cs []replay.Change) {
		defer wg.Done()
		for _, c := range cs {
			for {
				res, failed := replay.Replay(ada, f.deps(), replay.Args{Change: c, Onto: live.Branch{App: "tasks", Name: "next"}, Request: f.id()})
				if failed != nil && failed.ErrorCode == "conflict" {
					continue
				}
				if failed != nil || res.Status != replay.Done {
					t.Errorf("%+v %+v", res, failed)
				}
				break
			}
		}
	}
	wg.Add(2)
	go run(a, changes[:each])
	go run(b, changes[each:])
	wg.Wait()
	page := b.tree("next")
	for _, name := range names {
		if strings.Count(page, "("+name+")") != 1 {
			t.Errorf("%s is not there once: %s", name, page)
		}
	}

	// One change, sent by both under one request
	a.branch("once")
	a.do("once", "prefab.setInfo", "myTasks", m{"description": "Once"})
	once := a.capture("once")
	a.branch("target")
	statuses := make([]string, 2)
	wg.Add(2)
	for i, f := range []*fixture{a, b} {
		go func() {
			defer wg.Done()
			res, failed := replay.Replay(ada, f.deps(), replay.Args{Change: once, Onto: live.Branch{App: "tasks", Name: "target"}, Request: "one-request"})
			statuses[i] = res.Status
			if failed != nil {
				statuses[i] = failed.ErrorCode
			}
		}()
	}
	wg.Wait()
	slices.Sort(statuses)
	if !slices.Contains(statuses, replay.Done) || statuses[0] == statuses[1] {
		t.Errorf("one change sent twice: %v", statuses)
	}
}

// Thirty changes over an update of forty parts give the same parts each
// time they are done from the same start.
func TestReplayThirtyChangesOverAnUpdate(t *testing.T) {
	f := setup(t)
	f.tasks()
	const pages, changes = 40, 30
	for i := range pages {
		root := node("mui.stack", "root", nil)
		root["children"] = []m{label("title", fmt.Sprint("Page ", i)), label("foot", "End")}
		id := fmt.Sprint("page", i)
		f.do("", "prefab.create", id, m{"name": id, "owner": "app:tasks"})
		f.do("", "prefab.insertNode", id, m{"node": root})
	}
	var names []string
	for i := range changes {
		names = append(names, fmt.Sprintf("c%d", i))
	}
	f.branch(names...)
	var all []replay.Change
	for i, name := range names {
		id := fmt.Sprint("page", i%10) // three changes to each of ten pages
		f.do(name, "prefab.insertNode", id, m{"parentPath": "root", "index": 1, "node": label("", name)})
		f.do(name, "prefab.updateNode", id, m{"path": "root/text", "props": m{"variant": "caption"}})
		f.do(name, "app.addPage", "tasks", m{"route": "/" + name, "prefab": id, "title": name})
		all = append(all, f.capture(name))
	}
	for i := range pages {
		f.do("", "prefab.insertNode", fmt.Sprint("page", i), m{"parentPath": "root", "index": 1, "node": label("", "Newer")})
	}
	f.branch("first", "second")
	parts := map[string]string{}
	for _, onto := range []string{"first", "second"} {
		start := time.Now()
		for _, c := range all {
			f.lands(c, onto)
		}
		t.Logf("%d changes over an update of %d parts: %s", changes, pages, time.Since(start).Round(time.Millisecond))
		var got []any
		for i := range 10 {
			var d prefabs.Draft
			_ = json.Unmarshal(f.raw(onto, prefabs.DraftProjector, fmt.Sprint("prefab.page", i)), &d)
			if len(d.Prefab.Template.Children) != 6 {
				t.Errorf("page %d on %s has %d nodes", i, onto, len(d.Prefab.Template.Children))
			}
			got = append(got, d.Prefab)
		}
		raw, _ := json.Marshal(append(got, f.manifest(onto)))
		parts[onto] = string(raw)
	}
	if parts["first"] != parts["second"] {
		t.Error("the same changes from the same start gave different parts")
	}
}
