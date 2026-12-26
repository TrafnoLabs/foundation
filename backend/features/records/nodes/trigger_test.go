package recordsnodes_test

import (
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	recordsnodes "github.com/SgtFlame/foundation/backend/features/records/nodes"
)

// A trigger learns what a change set only of records its app may read
// (forge 73a-1): a read rule hides the change with the record.
func TestATriggerIsNotToldWhatIsHidden(t *testing.T) {
	f := setup(t)
	f.ok("entity.create", "diary", map[string]any{"name": "Diary", "fields": []any{
		map[string]any{"name": "title", "type": "text"}, map[string]any{"name": "open", "type": "bool"}}})
	f.ok("entity.setAccess", "diary", map[string]any{"access": map[string]any{"read": "principal.kind == 'user' || record.open == true"}})
	res := f.ok("entity.publish", "diary", map[string]any{"rev": 2})
	f.wait(entities.PublishedProjector, "entity.diary", res.Seq)
	f.ok("record.create", "shown", map[string]any{"entity": "diary", "values": map[string]any{"title": "shown", "open": true}})
	f.ok("record.create", "hidden", map[string]any{"entity": "diary", "values": map[string]any{"title": "hidden"}})
	for id, open := range map[string]bool{"gone": true, "goneHidden": false} {
		f.ok("record.create", id, map[string]any{"entity": "diary", "values": map[string]any{"title": id, "open": open}})
		f.ok("record.delete", id, map[string]any{"entity": "diary"})
	}
	f.ok("record.create", "free", map[string]any{"entity": "task", "values": map[string]any{"title": "free"}})

	reg := extensions.NewRegistry()
	recordsnodes.Contribute(reg, func() data.Deps { return f.deps })
	on, ok := livenodes.TriggerEventOf(reg, recordsnodes.OnChanged)
	if !ok {
		t.Fatal("there is no On record changed")
	}
	as := args()
	as.Principal = features.AppPrincipal(features.LocalTenantID, "spy")
	if err := f.p.Settle(as.Context(), features.LocalTenantID, data.Projector); err != nil {
		t.Fatal(err)
	}
	told := func(entity, id, event string, change data.Change) any {
		raw, _ := json.Marshal(change)
		out, err := on.Inputs(as, json.RawMessage(`{"entity":"`+entity+`"}`), live.Event{Type: event, Target: live.Target{Area: live.AreaRecords, Type: entity, ID: id}, Data: raw})
		if err != nil {
			t.Fatal(err)
		}
		v, _ := out["values"].(map[string]any)
		if event == data.EventDeleted {
			v, _ = out["old"].(map[string]any)
		}
		return v["title"]
	}
	values := func(title string, open bool) map[string]json.RawMessage {
		o, _ := json.Marshal(open)
		return map[string]json.RawMessage{"title": json.RawMessage(`"` + title + `"`), "open": o}
	}
	for _, c := range []struct {
		entity, id, event string
		change            data.Change
		want              any
	}{
		{"diary", "shown", data.EventCreated, data.Change{Values: values("shown", true)}, "shown"},
		{"diary", "hidden", data.EventCreated, data.Change{Values: values("hidden", false)}, nil},
		{"diary", "hidden", data.EventUpdated, data.Change{Values: values("hidden", true)}, nil},
		{"diary", "hidden", data.EventCreated, data.Change{Values: values("hidden", true)}, nil}, // hidden since
		{"diary", "gone", data.EventCreated, data.Change{Values: values("gone", true)}, "gone"},
		{"diary", "gone", data.EventUpdated, data.Change{Values: values("gone", true)}, "gone"},
		{"diary", "goneHidden", data.EventCreated, data.Change{Values: values("goneHidden", true)}, nil}, // hidden since
		{"diary", "gone", data.EventDeleted, data.Change{Old: values("gone", true)}, "gone"},
		{"diary", "gone", data.EventDeleted, data.Change{Old: values("gone", false)}, nil},
		{"task", "free", data.EventCreated, data.Change{Values: values("free", false)}, "free"},
		{"task", "gone", data.EventDeleted, data.Change{Old: values("gone", false)}, "gone"},
	} {
		if got := told(c.entity, c.id, c.event, c.change); got != c.want {
			t.Errorf("%s of %s %s tells %v, want %v", c.event, c.entity, c.id, got, c.want)
		}
	}
}
