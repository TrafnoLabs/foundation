package changes_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/changes"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
)

// A model outside Axiom neither changes nor is shown what is closed to AI
// (forge 77g-1): not by a preview, an old preview, a list of changes, a
// change read again, or by taking one back. A person still does all of it.
func TestChangesClosedToAI(t *testing.T) {
	f := setup(t)
	f.ok("entity.addField", "note", map[string]any{"id": data.ClosedField, "name": "Closed", "type": "bool"})
	f.wait(entities.PublishedProjector, "entity.note", f.ok("entity.publish", "note", map[string]any{"rev": 4}).Seq)
	f.note("open", map[string]any{"title": "Plain words"})
	f.note("shut", map[string]any{"title": "Zanthe hid", data.ClosedField: true})
	f.note("later", map[string]any{"title": "Morwenna"})
	model := args()
	model.Ctx = dataclass.ForModel(model.Ctx)
	set := func(id, title string) changes.Command {
		return cmd("record.update", id, map[string]any{"entity": "note", "set": map[string]any{"title": title}})
	}
	refused := func(what string, got any, fail *features.ServiceResponse) {
		t.Helper()
		raw, _ := json.Marshal(got)
		if fail == nil || fail.ErrorCode != live.CodeClosedToAI || strings.Contains(string(raw)+fail.Message, "Zanthe") || strings.Contains(string(raw)+fail.Message, "Morwenna") {
			t.Fatalf("%s: %+v %s", what, fail, raw)
		}
	}
	show := func(cmds ...changes.Command) (changes.Preview, *features.ServiceResponse) {
		return changes.Show(model, f.deps, changes.PreviewArgs{Title: "A change", Commands: cmds, Actor: "claude-code"})
	}

	p, fail := show(set("open", "New words"))
	if fail != nil || p.Status != "ready" {
		t.Fatalf("what is open: %+v %+v", p, fail)
	}
	if _, fail := changes.Apply(model, f.deps, changes.ApplyArgs{Preview: p.ID, Summary: p.Summary}); fail != nil {
		t.Fatalf("what is open is applied: %+v", fail)
	}
	p, fail = show(set("shut", "New words"))
	refused("a closed record", p, fail)
	p, fail = show(set("open", "More"), set("shut", "New words"))
	refused("one of two", p, fail)

	// Closed between the preview and the yes
	p, fail = show(set("later", "Changed"))
	if fail != nil {
		t.Fatal(fail.Message)
	}
	byPerson := f.apply(f.ready(cmd("record.update", "later", map[string]any{"entity": "note", "set": map[string]any{data.ClosedField: true}})))
	a, fail := changes.Apply(model, f.deps, changes.ApplyArgs{Preview: p.ID, Summary: p.Summary})
	if fail == nil {
		t.Fatalf("a preview of what is closed since was applied: %+v", a)
	}
	if f.stored("later")["title"] != "Morwenna" {
		t.Fatal("it changed what is closed")
	}

	// What people changed there is not listed, read or taken back
	theirs := f.apply(f.ready(set("shut", "Zanthe hid again")))
	made, fail := changes.Made(model, f.deps, changes.MadeArgs{})
	if raw, _ := json.Marshal(made); fail != nil || strings.Contains(string(raw), "Zanthe") || strings.Contains(string(raw), "Morwenna") || !strings.Contains(string(raw), "New words") {
		t.Fatalf("the changes a model is told of: %s %+v", raw, fail)
	}
	for _, id := range []string{theirs.Request, byPerson.Request} {
		got, fail := changes.Read(model, f.deps, changes.ReadArgs{Request: id})
		refused("reading "+id, got, fail)
		back, fail := changes.TakeBack(model, f.deps, changes.TakeBackArgs{Request: id})
		refused("taking back "+id, back, fail)
	}
	if _, fail := changes.TakeBack(args(), f.deps, changes.TakeBackArgs{Request: theirs.Request}); fail != nil {
		t.Fatalf("a person takes theirs back: %+v", fail)
	}
}
