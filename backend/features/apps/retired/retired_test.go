package retired_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/apps/retired"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/ui"
	uicomponents "github.com/SgtFlame/foundation/backend/features/ui/components"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

type m = map[string]any

type fixture struct {
	t *testing.T
	b *bus.Bus
	p *project.Projections
	n int
}

func setup(t *testing.T) *fixture {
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
		dataDeps   data.Deps
		prefabDeps prefabs.Deps
		appDeps    manifests.Deps
		installDep installs.Deps
	)
	livenodes.Contribute(reg, func() livenodes.Deps { return nodeDeps })
	drafts.Contribute(reg, func() drafts.Deps { return draftDeps })
	entities.Contribute(reg, func() entities.Deps { return entityDeps })
	data.Contribute(reg, func() data.Deps { return dataDeps })
	prefabs.Contribute(reg, func() prefabs.Deps { return prefabDeps })
	manifests.Contribute(reg, func() manifests.Deps { return appDeps })
	installs.Contribute(reg, func() installs.Deps { return installDep })
	ops.Contribute(reg)
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(cognition.Models(), records.Models(), ui.Models(), apps.Models())...); err != nil {
		t.Fatal(err)
	}
	p := project.New(natsd.StartTest(t).JS(), reg)
	t.Cleanup(p.Close)
	eng := engine.New(traces.In(gdb), reg, nil)
	eng.SetSource(drafts.Source{Store: p})
	b := bus.New(p)
	nodeDeps = livenodes.Deps{Engine: eng, Bus: b, Store: p}
	draftDeps = drafts.Deps{Engine: eng, Projections: p}
	dataDeps = data.Deps{Projections: p, Bus: b}
	entityDeps = entities.Deps{Projections: p, DB: gdb, OnPublish: func(args features.ServiceArgs) error { return data.Follow(args, dataDeps) }}
	prefabDeps = prefabs.Deps{Projections: p, DB: gdb}
	appDeps = manifests.Deps{Projections: p, DB: gdb}
	installDep = installs.Deps{Projections: p, DB: gdb, Nodes: nodeDeps}
	return &fixture{t: t, b: b, p: p}
}

func (f *fixture) try(typ, target string, a m) bus.Result {
	raw, _ := json.Marshal(a)
	f.n++
	return f.b.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 1, TenantID: 1}},
		ID: fmt.Sprintf("c%d", f.n), Type: typ, Target: target, Args: raw})
}

func (f *fixture) ok(typ, target string, a m) {
	f.t.Helper()
	if res := f.try(typ, target, a); res.Common.Code >= 300 {
		f.t.Fatalf("%s on %s: %s %+v", typ, target, res.Common.Message, res.Problems)
	}
}

func (f *fixture) read(projector, key string, into any) bool {
	f.t.Helper()
	if err := f.p.Settle(context.Background(), 1, projector); err != nil {
		f.t.Fatal(err)
	}
	v, ok, err := f.p.Get(context.Background(), 1, projector, key)
	if err != nil {
		f.t.Fatal(err)
	}
	return ok && json.Unmarshal(v.Value, into) == nil
}

// publish publishes a prefab or entity type at the rev it is at.
func (f *fixture) publish(kind, id, projector string) {
	f.t.Helper()
	var d struct{ Rev int }
	f.read(projector, kind+"."+id, &d)
	f.ok(kind+".publish", id, m{"rev": d.Rev})
}

func (f *fixture) prefabHidden(id string) bool {
	var d prefabs.Draft
	return f.read(prefabs.DraftProjector, "prefab."+id, &d) && d.Deleted
}

func (f *fixture) entityHidden(id string) bool {
	var d entities.Draft
	return f.read(entities.DraftProjector, "entity."+id, &d) && d.Entity.Hidden
}

func (f *fixture) graphThere(id string) bool {
	var d drafts.Draft
	return f.read(drafts.DraftProjector, "graph."+id, &d)
}

func (f *fixture) hide() {
	f.t.Helper()
	if err := retired.Hide(context.Background(), f.p, f.b, 1); err != nil {
		f.t.Fatal(err)
	}
}

// hello makes what the Hello app left in a tenant whose people opened its
// task list: Task with a record, Task list using Task row, and a graph.
func (f *fixture) hello() {
	f.t.Helper()
	own := "app:hello"
	f.ok("entity.create", "task", m{"name": "Task", "owner": own, "titleField": "title", "fields": []m{{"id": "title", "name": "Title", "type": "text"}}})
	f.publish("entity", "task", entities.DraftProjector)
	f.ok("record.create", "t1", m{"entity": "task", "values": m{"title": "Buy milk"}})
	f.ok("prefab.create", "taskRow", m{"name": "Task row", "owner": own})
	f.ok("prefab.insertNode", "taskRow", m{"node": m{"type": "mui.text", "key": "root", "props": m{"text": "A task"}}})
	f.publish("prefab", "taskRow", prefabs.DraftProjector)
	f.ok("prefab.create", "taskList", m{"name": "Task list", "owner": own})
	f.ok("prefab.insertNode", "taskList", m{"node": m{"type": "prefab.taskRow", "key": "root"}})
	f.ok("bp.create", "hello-onReset", m{"kind": "ui.handler", "name": "Reset", "owner": own})
	// A handler that is gone, as Hello's built-in graphs are: the draft no
	// longer checks, which must not keep it from being hidden
	f.ok("bp.create", "hello-onAdd", m{"kind": "ui.handler", "name": "Add", "owner": own})
	f.ok("prefab.attachGraph", "taskList", m{"name": "onAdd", "graph": "hello-onAdd"})
	f.publish("prefab", "taskList", prefabs.DraftProjector)
	f.ok("bp.delete", "hello-onAdd", m{})
	if res := f.try("prefab.setInfo", "taskList", m{"description": "x"}); res.Common.Code < 300 {
		f.t.Fatal("the draft still checks without its handler")
	}
	// Somebody's own things
	f.ok("prefab.create", "card", m{"name": "Card"})
	f.ok("prefab.setInterface", "card", m{"props": m{"entity": m{"type": "string"}}})
	f.ok("prefab.setPreview", "card", m{"props": m{"entity": "task"}}) // sample data uses nothing
	f.ok("entity.create", "note", m{"name": "Note", "fields": []m{{"name": "title", "type": "text"}}})
}

// What Hello left is hidden, a person's own things are not, and restoring
// Task brings its records back for good: the next start leaves it.
func TestHideWhatHelloLeft(t *testing.T) {
	f := setup(t)
	f.hello()
	f.hide()
	if !f.prefabHidden("taskList") || !f.prefabHidden("taskRow") || !f.entityHidden("task") || f.graphThere("hello-onReset") {
		t.Fatalf("still shown: list %v, row %v, task %v, graph %v", !f.prefabHidden("taskList"), !f.prefabHidden("taskRow"), !f.entityHidden("task"), f.graphThere("hello-onReset"))
	}
	if f.prefabHidden("card") || f.entityHidden("note") {
		t.Fatal("a person's own things were hidden")
	}
	if res := f.try("record.create", "t2", m{"entity": "task", "values": m{"title": "Late"}}); res.Common.Code < 300 {
		t.Fatal("a hidden entity type still takes records")
	}
	f.ok("entity.restore", "task", m{})
	f.ok("prefab.restore", "taskRow", m{})
	f.ok("prefab.restore", "taskList", m{})
	f.ok("prefab.delete", "taskList", m{})
	f.hide()
	if f.entityHidden("task") || f.prefabHidden("taskRow") {
		t.Fatal("what a person restored was hidden again")
	}
	if !f.prefabHidden("taskList") {
		t.Fatal("what nobody restored came back")
	}
	f.ok("record.update", "t1", m{"entity": "task", "set": m{"title": "Buy oat milk"}}) // the record was kept
}

// A tenant's own application may be called Hello.
func TestAnOwnAppCalledHelloStays(t *testing.T) {
	f := setup(t)
	f.hello()
	f.ok("app.create", "", m{"name": "Hello"})
	f.hide()
	if f.prefabHidden("taskList") || f.entityHidden("task") || !f.graphThere("hello-onReset") {
		t.Fatal("the parts of a person's own app were hidden")
	}
}

// What something of the tenant's own uses stays.
func TestWhatIsUsedStays(t *testing.T) {
	f := setup(t)
	f.hello()
	f.ok("prefab.insertNode", "card", m{"node": m{"type": "prefab.taskRow", "key": "root"}})
	f.publish("prefab", "card", prefabs.DraftProjector)
	f.ok("entity.addField", "note", m{"name": "About", "type": "relation", "relation": m{"entity": "task"}})
	f.hide()
	if !f.prefabHidden("taskList") {
		t.Fatal("Task list, which nothing uses, stays")
	}
	if f.prefabHidden("taskRow") || f.entityHidden("task") {
		t.Fatalf("hidden while used: row %v, task %v", f.prefabHidden("taskRow"), f.entityHidden("task"))
	}
}

// A tenant Hello left nothing in has nothing done to it.
func TestNothingToHide(t *testing.T) {
	f := setup(t)
	f.ok("prefab.create", "card", m{"name": "Card"})
	f.hide()
	if f.prefabHidden("card") {
		t.Fatal("hidden")
	}
}
