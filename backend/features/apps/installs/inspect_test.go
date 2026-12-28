package installs_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/ui"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui/services/uiservice"
	uiimpl "github.com/SgtFlame/foundation/backend/features/ui/services/uiservice/impl"
)

// Forge 97c-1: a person who may change an app asks its page where each of
// its nodes came from; nobody else may, and nothing is said unasked.
func TestInspect(t *testing.T) {
	f := setup(t)
	f.tasks(false)
	insert := func(prefab, parent string, node map[string]any) uint64 {
		a := map[string]any{"node": node}
		if parent != "" {
			a["parentPath"] = parent
		}
		return f.ok("prefab.insertNode", prefab, a).Seq
	}
	// A row whose chip is given by its user, in a page's repeat
	f.ok("prefab.create", "row", map[string]any{"name": "Row"})
	f.ok("prefab.setInterface", "row", map[string]any{"props": map[string]any{"name": map[string]any{"type": "string"}}, "slots": map[string]any{"end": map[string]any{}}})
	insert("row", "", map[string]any{"type": "mui.stack", "key": "root"})
	insert("row", "root", map[string]any{"type": "mui.text", "key": "name", "bind": map[string]any{"text": "props.name"}})
	f.publishPrefab("row", insert("row", "root", map[string]any{"type": "slot", "key": "end", "props": map[string]any{"name": "end"}}))
	insert("myTasks", "", map[string]any{"type": "mui.stack", "key": "root"})
	insert("myTasks", "root", map[string]any{"type": "repeat", "key": "rows", "props": map[string]any{"each": `=["a","b"]`, "as": "r", "key": "r"},
		"children": []any{map[string]any{"type": "prefab.row", "key": "row", "bind": map[string]any{"name": "r"},
			"slots": map[string]any{"end": []any{map[string]any{"type": "mui.chip", "key": "chip", "props": map[string]any{"label": "Mine"}}}}}}})
	f.publishPrefab("myTasks", insert("myTasks", "root", map[string]any{"type": "mui.heading", "key": "h", "props": map[string]any{"text": "Mine"}}))
	f.publishPrefab("taskDetail", insert("taskDetail", "", map[string]any{"type": "mui.text", "key": "id", "bind": map[string]any{"text": `="Task " + props.id`}}))
	f.ok("prefab.create", "appFrame", map[string]any{"name": "App frame"})
	f.ok("prefab.setInterface", "appFrame", map[string]any{"props": map[string]any{"title": map[string]any{"type": "string"}}, "slots": map[string]any{"page": map[string]any{}}})
	insert("appFrame", "", map[string]any{"type": "mui.stack", "key": "root"})
	insert("appFrame", "root", map[string]any{"type": "mui.heading", "key": "title", "props": map[string]any{"text": ""}, "bind": map[string]any{"text": "props.title"}})
	f.publishPrefab("appFrame", insert("appFrame", "root", map[string]any{"type": "slot", "key": "page", "props": map[string]any{"name": "page"}}))
	f.publishRest()
	f.ok("app.addRole", "tasks", map[string]any{"id": "member", "title": "Member", "actions": []string{"entity:task.read"}})
	f.publish(f.ok("app.setInfo", "tasks", map[string]any{"description": "inspected"}).Seq)
	pol, _ := f.access()
	f.lifecycle("app.install", "tasks", map[string]any{})
	eventually(t, "the app listed", func() bool { a, _ := ui.AppSources.All(f.reg)[0].Apps(args()); return len(a) > 0 })

	svc := uiimpl.New(uiimpl.WithRegistry(f.reg), uiimpl.WithBus(f.bus), uiimpl.WithSubscriptions(f.subs),
		uiimpl.WithGraphs(uinodes.Runner{Deps: func() uinodes.Deps { return uinodes.Deps{Engine: f.eng, Bus: f.bus} }}))
	open := func(user uint64, id, session, params string, inspect bool) *page {
		p := &page{t: t, frames: make(chan any, 256)}
		a := as(user)
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		a.Ctx = ctx
		r := svc.Open(uiservice.OpenArgs{ServiceArgs: a, Session: session, Connection: session, Page: id, Params: json.RawMessage(params), Inspect: inspect, Send: func(fr any) {
			p.frames <- fr
		}})
		if r.Common.Code >= 300 {
			t.Fatalf("%s: %+v", id, r.Common)
		}
		p.s = r.Session
		return p
	}

	p := open(owner, "tasks/main", "s1", `{}`, false)
	p.until("showing My tasks", func(p *page) bool { return p.shows("Mine") })
	if p.shows(`"src"`) || !p.last.MayInspect || p.last.Inspecting {
		t.Fatalf("before asking: %+v", p.last)
	}
	before := p.keys()
	if r := svc.Inspect(uiservice.InspectArgs{ServiceArgs: as(owner), Session: p.s, On: true}); r.Common.Code != 200 {
		t.Fatalf("the owner: %+v", r.Common)
	}
	p.until("saying where its nodes came from", func(p *page) bool { return p.shows(`"src"`) })
	if after := p.keys(); after != before {
		t.Errorf("the tree's keys changed, so the browser would draw it anew:\n%s\n%s", before, after)
	}
	for key, want := range map[string]string{
		"title": "appFrame@1:root/title",
		"root":  "appFrame@1:root page:/mine myTasks:",
		"h":     "myTasks@1:root/h",
		"name":  "row@1:root/name",
		"chip":  "myTasks@1:root/rows/row/chip", // what the page put in the row is the page's
		"rows_": "row@1:root myTasks@1:root/rows/row",
		"page_": "myTasks@1:root page:/mine",
	} {
		if got := p.src(key); got != want {
			t.Errorf("%s came from %q, want %q", key, got, want)
		}
	}
	// Another page of it, while it lasts
	p.s.Event(as(owner), "app.navigate", nil, map[string]any{"route": "/task/t1"})
	p.until("on the task", func(p *page) bool { return p.shows("Task t1") })
	if got := p.src("page_"); got != "taskDetail@1:id page:/task/:id" {
		t.Errorf("the task's page came from %q", got)
	}
	if got := p.src("root"); got != "appFrame@1:root page:/task/:id taskDetail:" {
		t.Errorf("its frame came from %q", got)
	}
	svc.Inspect(uiservice.InspectArgs{ServiceArgs: as(owner), Session: p.s})
	p.until("saying nothing more", func(p *page) bool { return !p.shows(`"src"`) })

	// An editor kind's tab, opened again after its connection was lost
	tab := open(owner, "tasks/task", "s2", `{"id":"t1"}`, true)
	tab.until("the task", func(p *page) bool { return p.shows("Task t1") })
	if got := tab.src("root"); got != "taskDetail@1:id page:/task/:id" || !tab.last.Inspecting {
		t.Errorf("the tab came from %q, %+v", got, tab.last)
	}

	// Someone who may use the app and not change it: no offer, and no answer
	const vera uint64 = 6
	grant := func(role uint64) {
		if _, err := pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: vera, RoleID: role, Resource: "tenant:1", By: owner}); err != nil {
			t.Fatal(err)
		}
	}
	grant(authz.RoleViewer)
	eventually(t, "the app's role", func() bool { return len(appRoles(t, pol, "tasks")) == 1 })
	grant(appRoles(t, pol, "tasks")["member"].ID)
	seen := open(vera, "tasks/main", "s3", `{}`, true)
	seen.until("showing My tasks", func(p *page) bool { return p.shows("Mine") })
	if seen.last.MayInspect || seen.last.Inspecting || seen.shows(`"src"`) {
		t.Errorf("a person who may not change it: %+v", seen.last)
	}
	if r := svc.Inspect(uiservice.InspectArgs{ServiceArgs: as(vera), Session: seen.s, On: true}); r.Common.Code != authz.Status || r.Common.Message == "" {
		t.Errorf("asking anyway: %+v", r.Common)
	}
}

// keys are the tree's nodes, one a line, without where they came from.
func (p *page) keys() string {
	var out []string
	p.tree.Walk(func(at []string, n *ui.Node) { out = append(out, strings.Join(at, "/")+" "+n.Type) })
	return strings.Join(out, "\n")
}

// src is where the first node whose key begins with key came from.
func (p *page) src(key string) string {
	out, found := "", false
	p.tree.Walk(func(_ []string, n *ui.Node) {
		if !found && (n.Key == key || strings.HasSuffix(key, "_") && strings.HasPrefix(n.Key, key)) {
			out, found = n.Src, true
		}
	})
	return out
}
