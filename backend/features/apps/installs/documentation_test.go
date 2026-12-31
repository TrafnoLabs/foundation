package installs_test

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ui"
)

// An app a deployed Volume documents has a Documentation link under its
// pages, which opens the document in the workbench and leaves the app where
// it was; a frame that declares the link gets it as a prop instead, a phone's
// tabs do not have it, and an app without a document has none (forge 170j-8).
func TestDocumentationLink(t *testing.T) {
	const link = "workbench:volumeFile/managed%2Faxiom-docs%2Fapps%2FTasks.md"
	f := setup(t)
	f.tasks(false)
	// A frame that draws its nav, as Forge's starter App frame does
	f.ok("prefab.create", "appFrame", map[string]any{"name": "App frame"})
	f.ok("prefab.setInterface", "appFrame", map[string]any{"props": map[string]any{"nav": map[string]any{"type": "json"}}, "slots": map[string]any{"page": map[string]any{}}})
	f.publishPrefab("appFrame", f.ok("prefab.insertNode", "appFrame", map[string]any{"node": map[string]any{"type": "mui.list", "key": "nav",
		"props": map[string]any{"items": []any{}}, "bind": map[string]any{"items": "props.nav"}}}).Seq)
	f.publishParts()
	f.publish(f.ok("app.setInfo", "tasks", map[string]any{"description": "documented"}).Seq)
	f.lifecycle("app.install", "tasks", map[string]any{})
	src := ui.AppSources.All(f.reg)[0]
	eventually(t, "the app listed", func() bool { a, _ := src.Apps(args()); return len(a) > 0 })

	plain := f.open("tasks/main", nil)
	plain.until("drawn", func(p *page) bool { return p.tree != nil })
	if plain.shows(`"primary":"Help"`) {
		t.Fatal("an app without a document has a link")
	}

	f.install.Documentation = func(_ features.ServiceArgs, app string) (string, bool) {
		return "managed/axiom-docs/apps/Tasks.md", app == "tasks"
	}
	desk := f.openOn("tasks/main", nil, ui.Client{FormFactor: ui.FormDesktop})
	desk.until("showing the link", func(p *page) bool { return p.shows(`"primary":"Help"`) && p.shows(link) })
	desk.s.Event(args(), "app.navigate", nil, map[string]any{"route": link})
	desk.until("opening the document", func(p *page) bool {
		n := len(p.actions)
		return n > 0 && p.actions[n-1].Type == "openLink" && p.actions[n-1].URL == link
	})

	phone := f.openOn("tasks/main", nil, ui.Client{FormFactor: ui.FormPhone})
	phone.until("drawn", func(p *page) bool { return p.tree != nil })
	if phone.shows(`"primary":"Help"`) {
		t.Fatal("a phone's tabs have the link")
	}

	f.publishPrefab("appFrame", f.ok("prefab.setInterface", "appFrame", map[string]any{"props": map[string]any{
		"nav": map[string]any{"type": "json"}, "documentation": map[string]any{"type": "string"}}}).Seq)
	own := f.openOn("tasks/main", map[string]any{"route": "/mine"}, ui.Client{FormFactor: ui.FormDesktop})
	own.until("drawn", func(p *page) bool { return p.tree != nil })
	if own.shows(`"primary":"Help"`) {
		t.Fatal("a frame that declares the link has it in its nav too")
	}
}
