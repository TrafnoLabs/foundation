package installs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/updates"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

// ship installs the Tasks app as a deployment does, with two texts on its
// page, and returns the package.
func (f *fixture) ship() updates.Package {
	f.t.Helper()
	f.served = true
	f.tasks(true)
	f.ok("prefab.insertNode", "myTasks", map[string]any{"node": map[string]any{"type": "mui.stack", "key": "root"}})
	for _, k := range []string{"title", "note"} {
		f.ok("prefab.insertNode", "myTasks", map[string]any{"parentPath": "root", "node": map[string]any{"type": "mui.text", "key": k, "props": map[string]any{"text": k}}})
	}
	f.publishDraft("myTasks")
	eventually(f.t, "the page published", func() bool { return f.publishedPrefab("myTasks").Version == 2 })
	raw, _, _ := f.p.Get(context.Background(), 1, manifests.DraftProjector, "app.tasks")
	f.publish(raw.Seq)
	f.lifecycle("app.install", "tasks", map[string]any{})
	f.served = false
	return f.packaged("one", nil)
}

// packaged is a package of the app's parts as they are now, changed.
func (f *fixture) packaged(digest string, change func(key string, state map[string]any)) updates.Package {
	f.t.Helper()
	p := updates.Package{App: "tasks", Title: "Tasks", Digest: digest}
	all, err := branches.DraftsOf(f.reg, func() branches.Deps { return branches.Deps{Projections: f.p} })(args(), live.Branch{App: "tasks"})
	if err != nil {
		f.t.Fatal(err)
	}
	for _, d := range all {
		var s map[string]any
		_ = json.Unmarshal(d.Value, &s)
		if change != nil {
			change(d.Key(), s)
		}
		raw, _ := json.Marshal(s)
		p.Parts = append(p.Parts, branches.ShippedPart{Type: d.Type, ID: d.ID, State: raw})
	}
	return p
}

// text sets a text of the page in a draft's state.
func text(state map[string]any, key, to string) {
	root := state["prefab"].(map[string]any)["template"].(map[string]any)
	for _, c := range root["children"].([]any) {
		if n := c.(map[string]any); n["key"] == key {
			n["props"].(map[string]any)["text"] = to
		}
	}
}

// texts are the texts of the page as published.
func (f *fixture) texts() map[string]any {
	out := map[string]any{}
	if t := f.publishedPrefab("myTasks").Template; t != nil {
		for _, n := range t.Children {
			out[n.Key] = n.Props["text"]
		}
	}
	return out
}

func (f *fixture) updateDeps() updates.Deps { return updates.Deps{Bus: f.bus, Projections: f.p} }

func served() features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(features.LocalTenantID)}
}

func (f *fixture) take(p updates.Package, whole bool, picks ...updates.Pick) error {
	return updates.Take(served(), f.updateDeps(), p, whole, picks)
}

func (f *fixture) review(p updates.Package, picks ...updates.Pick) updates.Review {
	f.t.Helper()
	a, _, err := updates.Changed(served(), f.updateDeps(), "tasks")
	if err != nil {
		f.t.Fatal(err)
	}
	r, err := updates.ReviewOf(served(), f.updateDeps(), a, p, picks, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fixture) say(key, to string) {
	f.t.Helper()
	res := f.ok("prefab.updateNode", "myTasks", map[string]any{"path": "root/" + key, "props": map[string]any{"text": to}})
	f.wait(prefabs.DraftProjector, "prefab.myTasks", res.Seq)
}

func (f *fixture) installed() int {
	in, _ := installs.Get(context.Background(), f.p, 1, "tasks")
	return in.Version.Version
}

func (f *fixture) head() string {
	h, err := branches.HeadOf(context.Background(), f.p, 1, "tasks")
	if err != nil {
		f.t.Fatal(err)
	}
	return h
}

// An update keeps what the tenant changed (forge 97a-1, defect 099-092):
// published through a commit of its own, as the defect was found, and
// changed by hand and left there, before the first update and after it.
func TestUpdateKeepsChanges(t *testing.T) {
	f := setup(t)
	f.ship()
	if _, changed, err := updates.Changed(served(), f.updateDeps(), "tasks"); err != nil || changed {
		t.Fatalf("nobody changed it: %v %v", changed, err)
	}
	next := f.packaged("two", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "title", "Theirs")
		}
	})
	f.say("note", "Ours")
	f.ok("app.commit", "", map[string]any{"app": "tasks", "message": "Our note"})
	res := f.ok("app.publish", "tasks", map[string]any{"commit": f.head()})
	f.wait(manifests.VersionProjector, "appVersion."+apps.VersionID("tasks", 2), res.Seq)
	f.lifecycle("app.upgrade", "tasks", map[string]any{})
	was := f.installed()

	r := f.review(next)
	if len(r.Clashes) != 0 || len(r.Yours) != 1 || !slices.Equal(r.Yours[0].Lines, []string{"Text of “note”: “Ours”, was “note”"}) || r.Yours[0].Waiting ||
		len(r.New) != 1 || !slices.Equal(r.New[0].Lines, []string{"Text of “title”: “Theirs”, was “title”"}) {
		t.Fatalf("review: %+v", r)
	}
	if err := f.take(next, false); err != nil {
		t.Fatal(err)
	}
	if got := f.texts(); got["title"] != "Theirs" || got["note"] != "Ours" || f.installed() != was+1 {
		t.Fatalf("after the update: %v, version %d", got, f.installed())
	}
	// Again changes nothing
	head := f.head()
	if err := f.take(next, false); err != nil || f.head() != head || f.installed() != was+1 {
		t.Fatalf("again: %v, %s, version %d", err, f.head(), f.installed())
	}

	// A change left in the draft goes on with the next one
	third := f.packaged("three", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "title", "Theirs again")
			text(s, "note", "note")
		}
	})
	f.say("note", "Ours too")
	if r = f.review(third); len(r.Clashes) != 0 || len(r.Yours) != 1 || !r.Yours[0].Waiting {
		t.Fatalf("review: %+v", r)
	}
	if err := f.take(third, false); err != nil {
		t.Fatal(err)
	}
	if got := f.texts(); got["title"] != "Theirs again" || got["note"] != "Ours too" {
		t.Fatalf("after the next update: %v", got)
	}

	// Back to what is shipped, whatever they changed
	if err := f.take(third, true); err != nil {
		t.Fatal(err)
	}
	if got := f.texts(); got["title"] != "Theirs again" || got["note"] != "note" {
		t.Fatalf("after the reset: %v", got)
	}
	if a, _, _ := updates.Changed(served(), f.updateDeps(), "tasks"); len(a.Own) != 0 {
		t.Errorf("after the reset they still have %+v", a.Own)
	}
}

// Where both changed one thing nothing is written until it is chosen.
func TestUpdateAsksWhereBothChanged(t *testing.T) {
	f := setup(t)
	f.ship()
	next := f.packaged("two", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "title", "Theirs")
			text(s, "note", "Theirs")
		}
	})
	f.say("title", "Ours")
	was := f.installed()
	stream := func() uint64 {
		s, _ := f.p.Stream(context.Background(), 1, live.AreaDefinitions)
		i, err := s.Info(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return i.State.LastSeq
	}
	at := stream()
	r := f.review(next)
	if len(r.Clashes) != 1 || r.Clashes[0].What != "text of “title”" || r.Clashes[0].Yours != "“Ours”" || r.Clashes[0].Theirs != "“Theirs”" || r.Clashes[0].Before != "“title”" {
		t.Fatalf("clashes: %+v", r.Clashes)
	}
	if err := f.take(next, false); !errors.Is(err, updates.ErrClashes) {
		t.Fatalf("an open clash: %v", err)
	}
	if stream() != at || f.installed() != was {
		t.Errorf("an open clash wrote something")
	}
	c := r.Clashes[0]
	pick := updates.Pick{App: c.App, Type: c.Type, ID: c.ID, Path: c.Path, Yours: true}
	if r = f.review(next, pick); len(r.Clashes) != 0 {
		t.Fatalf("once chosen: %+v", r.Clashes)
	}
	if err := f.take(next, false, pick); err != nil {
		t.Fatal(err)
	}
	if got := f.texts(); got["title"] != "Ours" || got["note"] != "Theirs" || f.installed() != was+1 {
		t.Fatalf("after the update: %v, version %d", got, f.installed())
	}
	// What was chosen stays chosen until they change it again
	if r = f.review(next); len(r.Clashes) != 0 || len(r.New) != 0 {
		t.Fatalf("asked again: %+v", r)
	}
}

// An update whose result could not be published changes nothing.
func TestUpdateRefusedWhole(t *testing.T) {
	f := setup(t)
	f.ship()
	f.say("title", "Ours")
	bad := f.packaged("two", func(k string, s map[string]any) {
		if k == "app.tasks" {
			m := s["manifest"].(map[string]any)
			m["pages"].([]any)[0].(map[string]any)["prefab"] = "nowhere"
		}
	})
	was := f.installed()
	err := f.take(bad, false)
	if err == nil || !strings.Contains(err.Error(), "nowhere") {
		t.Fatalf("not refused by name: %v", err)
	}
	if v, _, ok := branches.VendorBranch(context.Background(), f.p, 1, "tasks"); ok || f.head() != "" || f.installed() != was || f.texts()["title"] != "title" {
		t.Errorf("a refused update left %+v, head %q", v, f.head())
	}
}

// Two processes updating at once commit the package once and publish it
// once.
func TestUpdateFromTwoProcesses(t *testing.T) {
	f := setup(t)
	f.ship()
	f.say("note", "Ours")
	next := f.packaged("two", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "title", "Theirs")
			text(s, "note", "note")
		}
	})
	was := f.installed()
	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		wg.Go(func() { errs[i] = f.take(next, false) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	v, _, _ := branches.VendorBranch(context.Background(), f.p, 1, "tasks")
	if v.Head != "tasks-ctwo" || v.Commits != 1 {
		t.Errorf("the shipped branch: %+v", v)
	}
	if got := f.texts(); got["title"] != "Theirs" || got["note"] != "Ours" || f.installed() != was+1 {
		t.Errorf("after both: %v, version %d (was %d)", got, f.installed(), was)
	}
}

// The branch of shipped versions is the server's alone.
func TestVendorBranchIsTheServers(t *testing.T) {
	f := setup(t)
	f.ship()
	f.say("note", "Ours")
	if err := f.take(f.packaged("two", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "note", "note")
		}
	}), false); err != nil {
		t.Fatal(err)
	}
	refused := func(on, typ, target string, a any) {
		t.Helper()
		if res := f.doOn(on, typ, target, a); res.Common.Code < 300 {
			t.Errorf("%s on the shipped branch was taken", typ)
		} else if m := fmt.Sprint(res.Problems); !strings.Contains(m, "axiom") {
			t.Errorf("%s: %s %s", typ, res.Common.Message, m)
		}
	}
	refused("tasks:axiom", "prefab.updateNode", "myTasks", map[string]any{"path": "root/note", "props": map[string]any{"text": "x"}})
	refused("", "app.commit", "", map[string]any{"app": "tasks", "branch": "axiom", "message": "x"})
	refused("", "app.branch.abandon", "", map[string]any{"app": "tasks", "branch": "axiom"})
	refused("", "app.vendor.put", "", map[string]any{"app": "tasks", "branch": "axiom", "digest": "x", "parts": []any{}})
}
