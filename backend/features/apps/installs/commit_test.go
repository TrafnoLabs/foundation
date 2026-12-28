package installs_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

// Publishing a commit (forge 19c, iteration question 6): once an app has
// commits only main's head is published, and only while main has no
// uncommitted changes; the version names the commit.
func TestPublishCommit(t *testing.T) {
	f := setup(t)
	seq := f.tasks(true)
	f.draft("tasks", seq)
	read := func() string {
		rec, _ := branches.GetRecord(context.Background(), f.p, 1, "tasks", live.Main)
		return rec.Head
	}
	last := ""
	head := func() string {
		eventually(t, "the head moving", func() bool { h := read(); return h != "" && h != last })
		last = read()
		return last
	}

	f.ok("app.commit", "", map[string]any{"app": "tasks", "message": "The first version"})
	first := head()
	f.refused("app.publish", "tasks", map[string]any{"rev": 1}, "args.commit", "only a commit on main is published")

	// A change after the head stops the publish until it is committed
	f.ok("app.setInfo", "tasks", map[string]any{"description": "Who does what"})
	f.refused("app.publish", "tasks", map[string]any{"commit": first}, "args.commit", "main has changes after")
	f.ok("app.commit", "", map[string]any{"app": "tasks", "message": "Describes the app"})
	second := head()
	f.refused("app.publish", "tasks", map[string]any{"commit": first}, "args.commit", "not main's head")

	res := f.ok("app.publish", "tasks", map[string]any{"commit": second})
	raw := f.wait(manifests.VersionProjector, manifests.VersionTargetType+"."+apps.VersionID("tasks", 1), res.Seq).Value
	var v apps.Version
	if err := json.Unmarshal(raw, &v); err != nil || v.Commit != second || v.Manifest.Description != "Who does what" {
		t.Errorf("version: commit %q, description %q, %v", v.Commit, v.Manifest.Description, err)
	}
}

// Publishing a commit publishes the parts it changed (forge 97a-1, defect
// 099-093), in the same commit: a part changed and committed but not
// published on its own used to be left behind.
func TestPublishCommitPublishesParts(t *testing.T) {
	f := setup(t)
	f.draft("tasks", f.tasks(false)) // not one part is published
	head := ""
	commit := func(message string) string {
		t.Helper()
		f.ok("app.commit", "", map[string]any{"app": "tasks", "message": message})
		eventually(t, "the head moving", func() bool {
			rec, _ := branches.GetRecord(context.Background(), f.p, 1, "tasks", live.Main)
			moved := rec.Head != "" && rec.Head != head
			if moved {
				head = rec.Head
			}
			return moved
		})
		return head
	}
	version := func(n int, seq uint64) apps.Version {
		t.Helper()
		var v apps.Version
		_ = json.Unmarshal(f.wait(manifests.VersionProjector, manifests.VersionTargetType+"."+apps.VersionID("tasks", n), seq).Value, &v)
		return v
	}

	res := f.ok("app.publish", "tasks", map[string]any{"commit": commit("The first version")})
	v := version(1, res.Seq)
	if v.Prefabs["myTasks"] != 1 || v.Prefabs["taskDetail"] != 1 || v.Entities["task"] != 1 || v.Graphs["cmd-tasks-task-reassign"].Version != 1 {
		t.Fatalf("the first version's parts: %+v %+v", v.Prefabs, v.Entities)
	}
	// Publishing changed nothing main has to commit
	f.refused("app.commit", "", map[string]any{"app": "tasks", "message": "Nothing"}, "branch", "no changes")

	// Only what changed is published again, its prop's removal with the
	// page that stops passing it
	f.ok("prefab.setInterface", "taskDetail", map[string]any{"props": map[string]any{"id": map[string]any{"type": "string"}, "tone": map[string]any{"type": "string"}}})
	f.ok("prefab.insertNode", "myTasks", map[string]any{"node": map[string]any{"type": "mui.stack", "key": "root"}})
	f.publishDraft("taskDetail")
	f.ok("prefab.insertNode", "myTasks", map[string]any{"parentPath": "root", "node": map[string]any{"type": "prefab.taskDetail", "key": "one", "props": map[string]any{"tone": "loud"}}})
	res = f.ok("app.publish", "tasks", map[string]any{"commit": commit("Shows a task")})
	if v = version(2, res.Seq); v.Prefabs["myTasks"] != 2 || v.Prefabs["taskDetail"] != 2 || v.Entities["task"] != 1 || v.Graphs["cmd-tasks-task-reassign"].Version != 1 {
		t.Errorf("the second version's parts: %+v %+v", v.Prefabs, v.Entities)
	}

	// A change that breaks another published prefab is refused by name, and
	// nothing is published
	f.ok("prefab.create", "other", map[string]any{"name": "Other"})
	f.ok("prefab.insertNode", "other", map[string]any{"node": map[string]any{"type": "prefab.taskDetail", "key": "root", "props": map[string]any{"tone": "soft"}}})
	f.publishDraft("other")
	f.ok("prefab.updateNode", "myTasks", map[string]any{"path": "root/one", "props": map[string]any{"tone": nil}})
	f.ok("prefab.setInterface", "taskDetail", map[string]any{"props": map[string]any{"id": map[string]any{"type": "string"}}})
	third := commit("No tone")
	f.refused("app.publish", "tasks", map[string]any{"commit": third}, "parts.prefab[taskDetail].prefab.props.tone", "breaks other at")
	if p := f.publishedPrefab("myTasks"); p.Version != 2 {
		t.Errorf("a refused publish left My tasks at version %d", p.Version)
	}
	f.ok("prefab.updateNode", "other", map[string]any{"path": "root", "props": map[string]any{"tone": nil}})
	f.publishDraft("other")
	// My tasks still passes it as published, and is published with it
	res = f.ok("app.publish", "tasks", map[string]any{"commit": third})
	if v = version(3, res.Seq); v.Prefabs["myTasks"] != 3 || v.Prefabs["taskDetail"] != 3 {
		t.Errorf("the third version's parts: %+v", v.Prefabs)
	}
}

// publishDraft publishes a prefab's draft as it is.
func (f *fixture) publishDraft(id string) {
	f.t.Helper()
	raw, _, _ := f.p.Get(context.Background(), 1, prefabs.DraftProjector, "prefab."+id)
	f.publishPrefab(id, raw.Seq)
}

// publishedPrefab is a prefab's last published version.
func (f *fixture) publishedPrefab(id string) ui.Prefab {
	f.t.Helper()
	var p ui.Prefab
	raw, _, _ := f.p.Get(context.Background(), 1, prefabs.PublishedProjector, "prefab."+id)
	_ = json.Unmarshal(raw.Value, &p)
	return p
}

// An upgrade reaches the pages open on the app without a click (forge
// 97a-1, defect 099-093): they are told to open again.
func TestOpenPagesFollowAnUpgrade(t *testing.T) {
	f := setup(t)
	f.publish(f.tasks(true))
	f.lifecycle("app.install", "tasks", map[string]any{})
	src := ui.AppSources.All(f.reg)[0]
	eventually(t, "the app listed", func() bool { a, _ := src.Apps(args()); return len(a) > 0 })
	main, tab := f.open("tasks/main", map[string]any{}), f.open("tasks/task", map[string]any{"id": "t1"})
	f.publish(f.ok("app.setInfo", "tasks", map[string]any{"description": "v2"}).Seq)
	f.lifecycle("app.upgrade", "tasks", map[string]any{})
	for _, p := range []*page{main, tab} {
		p.until("told to open again", func(p *page) bool {
			return slices.ContainsFunc(p.errs, func(e ui.ErrorFrame) bool { return e.ErrorCode == "page_changed" })
		})
	}
}
