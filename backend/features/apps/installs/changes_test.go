package installs_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	appchanges "github.com/SgtFlame/foundation/backend/features/apps/changes"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/replay"
	"github.com/SgtFlame/foundation/backend/features/apps/updates"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

func (f *fixture) changeDeps() appchanges.Deps { return appchanges.Deps{Bus: f.bus, Projections: f.p} }

// captured is what was done on a branch, as it is kept.
func (f *fixture) captured(branch string) appchanges.Change {
	f.t.Helper()
	did, fail := replay.Capture(args(), replay.Deps{Projections: f.p, Bus: f.bus}, live.Branch{App: "tasks", Name: branch})
	if fail != nil {
		f.t.Fatal(fail.Message)
	}
	raw, _ := json.Marshal(did)
	c := appchanges.Change{App: "tasks", Branch: branch, What: branch}
	if err := json.Unmarshal(raw, &c.Did); err != nil {
		f.t.Fatal(err)
	}
	return c
}

// made makes a change on a branch of its own: the texts of the page given.
func (f *fixture) made(branch string, texts ...string) appchanges.Change {
	f.t.Helper()
	f.ok("app.branch.create", "", map[string]any{"app": "tasks", "name": branch, "title": branch, "origin": "requirements"})
	for i := 0; i < len(texts); i += 2 {
		f.okOn("tasks:"+branch, "prefab.updateNode", "myTasks", map[string]any{"path": "root/" + texts[i], "props": map[string]any{"text": texts[i+1]}})
	}
	if err := f.p.Settle(context.Background(), 1, prefabs.DraftProjector); err != nil {
		f.t.Fatal(err)
	}
	return f.captured(branch)
}

func (f *fixture) land(c appchanges.Change) appchanges.Result {
	f.t.Helper()
	r, err := appchanges.Land(args(), f.changeDeps(), c)
	if err != nil {
		f.t.Fatalf("landing %s: %v", c.Branch, err)
	}
	return r
}

func (f *fixture) takeBack(commit string, later ...appchanges.Later) appchanges.Result {
	f.t.Helper()
	r, err := appchanges.TakeBack(args(), f.changeDeps(), "tasks", commit, "Taken back", later)
	if err != nil {
		f.t.Fatalf("taking %s back: %v", commit, err)
	}
	return r
}

// A change used is in everyone's version, one landed meanwhile stays, and
// taking the first back takes only it (forge 97c-2).
func TestLandAndTakeBack(t *testing.T) {
	f := setup(t)
	f.ship()
	was := f.installed()
	one, two := f.made("one", "title", "Ada's"), f.made("two", "note", "Ben's")
	if w := appchanges.Weigh(one.Did); w.Parts != 1 || w.Ops != 1 || w.Data || w.Removes || w.Unknown {
		t.Errorf("its weight: %+v", w)
	}
	r1 := f.land(one)
	if got := f.texts(); r1.Status != appchanges.Used || r1.Commit == "" || got["title"] != "Ada's" || got["note"] != "note" || f.installed() != was+1 {
		t.Fatalf("the first: %+v, %v, version %d", r1, got, f.installed())
	}
	r2 := f.land(two)
	if got := f.texts(); r2.Status != appchanges.Used || r2.Branch == "two" || got["title"] != "Ada's" || got["note"] != "Ben's" || f.installed() != was+2 {
		t.Fatalf("the second: %+v, %v, version %d", r2, got, f.installed())
	}
	if rec, _ := branches.GetRecord(context.Background(), f.p, 1, "tasks", "two"); rec.Status != branches.StatusAbandoned {
		t.Errorf("the branch it was done again from is %s", rec.Status)
	}

	// Asked for again, nothing happens twice
	head := f.head()
	if again := f.land(one); again.Status != appchanges.Used || again.Commit != r1.Commit || f.head() != head || f.installed() != was+2 {
		t.Errorf("the first again: %+v, version %d", again, f.installed())
	}

	back := f.takeBack(r1.Commit, appchanges.Later{ID: "two", Did: two.Did})
	if got := f.texts(); back.Status != appchanges.Taken || got["title"] != "title" || got["note"] != "Ben's" || f.installed() != was+3 {
		t.Fatalf("taken back: %+v, %v, version %d", back, got, f.installed())
	}
	head = f.head()
	if back = f.takeBack(r1.Commit); back.Status != appchanges.Taken || f.head() != head || f.installed() != was+3 {
		t.Errorf("taken back again: %+v, version %d", back, f.installed())
	}
}

// Two changes of one thing: the second is asked about, never written over
// the first, and the first is not taken back from under it.
func TestLandSameThing(t *testing.T) {
	f := setup(t)
	f.ship()
	one, two := f.made("one", "title", "Ada's"), f.made("two", "title", "Ben's", "note", "Ben's")
	r1 := f.land(one)
	was, head := f.installed(), f.head()
	r := f.land(two)
	if r.Status != appchanges.Misfits || len(r.Misfits) != 1 || f.head() != head || f.installed() != was {
		t.Fatalf("the second: %+v, version %d", r, f.installed())
	}
	if got := f.texts(); got["title"] != "Ada's" || got["note"] != "note" {
		t.Fatalf("some of the second went in: %v", got)
	}
	// Made again over the first
	three := f.made("three", "title", "Ben's")
	if r = f.land(three); r.Status != appchanges.Used {
		t.Fatalf("made again: %+v", r)
	}
	was, head = f.installed(), f.head()
	r = f.takeBack(r1.Commit, appchanges.Later{ID: "three", Did: three.Did})
	if r.Status != appchanges.Stands || !slices.Equal(r.Standing, []string{"three"}) || len(r.Places) != 1 || f.head() != head || f.installed() != was || f.texts()["title"] != "Ben's" {
		t.Fatalf("taking the first back: %+v, version %d", r, f.installed())
	}
	t.Log(r.Places)
}

// Changes used at the same moment, one of them by two processes, all land,
// each once.
func TestLandAtOnce(t *testing.T) {
	f := setup(t)
	f.ship()
	one, two := f.made("one", "title", "Ada's"), f.made("two", "note", "Ben's")
	var wg sync.WaitGroup
	errs := make([]error, 3)
	other := process(t, f.srv)
	for i, x := range []struct {
		on *fixture
		c  appchanges.Change
	}{{f, one}, {other, two}, {f, two}} {
		wg.Go(func() {
			r, err := appchanges.Land(args(), x.on.changeDeps(), x.c)
			if err == nil && r.Status != appchanges.Used {
				err = errors.New(r.Status)
			}
			errs[i] = err
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if got := f.texts(); got["title"] != "Ada's" || got["note"] != "Ben's" {
		t.Errorf("after all: %v", got)
	}
	if err := f.p.Settle(context.Background(), 1, branches.CommitProjector); err != nil {
		t.Fatal(err)
	}
	n := 0
	for id := f.head(); id != ""; n++ {
		c, ok := branches.GetCommit(context.Background(), f.p, 1, id)
		if !ok {
			t.Fatalf("no commit %s", id)
		}
		t.Log(c.ID, c.Message, c.MergeParent)
		id = c.Parent
	}
	if n != 3 {
		t.Errorf("main has %d commits", n)
	}
}

// Work somebody left in the editors is not published by using a change.
func TestLandLeavesOthersWork(t *testing.T) {
	f := setup(t)
	f.ship()
	one := f.made("one", "title", "Ada's")
	f.say("note", "Half done")
	was := f.installed()
	if _, err := appchanges.Land(args(), f.changeDeps(), one); err == nil {
		t.Fatal("landed over work not committed")
	} else {
		t.Log(err)
	}
	if f.installed() != was || f.texts()["note"] != "note" {
		t.Errorf("published version %d, %v", f.installed(), f.texts())
	}
}

// Two changes that each needed the app's own copy of one shared prefab: the
// second goes into the copy the first made.
func TestLandTwoCopiesOfOneSharedPart(t *testing.T) {
	f := setup(t)
	f.ok("prefab.create", "card", map[string]any{"name": "Card"})
	f.ok("prefab.insertNode", "card", map[string]any{"node": map[string]any{"type": "mui.stack", "key": "root"}})
	for _, k := range []string{"head", "foot"} {
		f.ok("prefab.insertNode", "card", map[string]any{"parentPath": "root", "node": map[string]any{"type": "mui.text", "key": k, "props": map[string]any{"text": k}}})
	}
	f.publishDraft("card")
	f.tasks(true)
	f.ok("prefab.insertNode", "myTasks", map[string]any{"node": map[string]any{"type": "prefab.card", "key": "root"}})
	f.publishDraft("myTasks")
	raw, _, _ := f.p.Get(context.Background(), 1, manifests.DraftProjector, "app.tasks")
	f.publish(raw.Seq)
	f.lifecycle("app.install", "tasks", map[string]any{})

	make := func(branch, key string) appchanges.Change {
		f.ok("app.branch.create", "", map[string]any{"app": "tasks", "name": branch})
		if _, fail := updates.Adopt(args(), f.updateDeps(), updates.AdoptArgs{App: "tasks", Prefab: "card", Branch: branch}, "", ""); fail != nil {
			t.Fatal(fail.Message)
		}
		f.okOn("tasks:"+branch, "prefab.updateNode", "tasks_card", map[string]any{"path": "root/" + key, "props": map[string]any{"text": branch}})
		return f.captured(branch)
	}
	one, two := make("one", "head"), make("two", "foot")
	r1 := f.land(one)
	if r1.Status != appchanges.Used {
		t.Fatalf("the first: %+v", r1)
	}
	r2 := f.land(two)
	if r2.Status != appchanges.Used {
		t.Fatalf("the second: %+v", r2)
	}
	says := func(id string) map[string]any {
		out := map[string]any{}
		for _, n := range f.publishedPrefab(id).Template.Children {
			out[n.Key] = n.Props["text"]
		}
		return out
	}
	if got := says("tasks_card"); got["head"] != "one" || got["foot"] != "two" {
		t.Errorf("the copy: %v", got)
	}
	if got := says("card"); got["head"] != "head" || got["foot"] != "foot" {
		t.Errorf("the shared one: %v", got)
	}
	if n := f.publishedPrefab("myTasks").Template; n.Type != "prefab.tasks_card" {
		t.Errorf("the page uses %s", n.Type)
	}
	// The first back: the second still has the copy
	if r := f.takeBack(r1.Commit, appchanges.Later{ID: "two", Did: two.Did}); r.Status == appchanges.Taken {
		if got := says("tasks_card"); got["head"] != "head" || got["foot"] != "two" || f.publishedPrefab("myTasks").Template.Type != "prefab.tasks_card" {
			t.Errorf("the first taken back: %v, the page uses %s", got, f.publishedPrefab("myTasks").Template.Type)
		}
	} else {
		t.Errorf("the first taken back: %+v", r)
	}
}

// A preview is a branch's page on the reader's own data, and nothing done
// in it is saved.
func TestPreviewWritesNothing(t *testing.T) {
	f := setup(t)
	f.tasks(false)
	res := f.ok("entity.publish", "task", map[string]any{"rev": 1})
	f.wait(entities.PublishedProjector, "entity.task", res.Seq)
	f.ok("record.create", "t1", map[string]any{"entity": "task", "values": map[string]any{"title": "Write docs", "assignee": "ada"}})
	f.publishGraph("myTasks-onGive", map[string]any{"id": "myTasks-onGive", "name": "Give", "kind": "ui.handler", "version": 1, "owner": "app:tasks",
		"nodes": []any{node("event", "ui.onEvent", nil), node("send", "live.sendCommand", map[string]any{"command": "record.update", "target": "t1"}),
			node("args", "data.expression", map[string]any{"expr": `{entity: "task", set: {assignee: "eve"}}`, "type": "json"})},
		"edges": edges("event.then -> send.then", "args.value -> send.args")})
	f.ok("prefab.insertNode", "myTasks", map[string]any{"node": map[string]any{"type": "mui.stack", "key": "root"}})
	f.ok("app.branch.create", "", map[string]any{"app": "tasks", "name": "give"})
	f.okOn("tasks:give", "prefab.attachGraph", "myTasks", map[string]any{"name": "onGive", "graph": "myTasks-onGive"})
	f.okOn("tasks:give", "prefab.insertNode", "myTasks", map[string]any{"parentPath": "root", "node": map[string]any{"type": "mui.button", "key": "give",
		"props": map[string]any{"label": "Give it to Eve"}, "on": map[string]any{"click": map[string]any{"handler": "onGive"}}}})

	at := func() uint64 {
		s, err := f.p.Stream(context.Background(), 1, live.AreaRecords)
		if err != nil {
			t.Fatal(err)
		}
		i, err := s.Info(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return i.State.LastSeq
	}
	was := at()
	p := f.open("tasks/preview@give", map[string]any{})
	p.until("showing the change", func(p *page) bool { return p.shows("Give it to Eve") })
	p.event("give", "click", nil)
	p.until("saying what it would have sent", func(p *page) bool {
		return slices.ContainsFunc(p.actions, func(a ui.Action) bool { return a.Type == "dryRun" && a.Name == "record.update" })
	})
	if at() != was || f.record("t1")["assignee"] != "ada" {
		t.Errorf("a preview saved: %+v", f.record("t1"))
	}
	// The branch's draft run, for its authors, does
	d := f.open("tasks/draft@give", map[string]any{})
	d.until("showing the change", func(p *page) bool { return p.shows("Give it to Eve") })
	d.event("give", "click", nil)
	eventually(t, "the draft run saving", func() bool { return f.record("t1")["assignee"] == "eve" })
}
