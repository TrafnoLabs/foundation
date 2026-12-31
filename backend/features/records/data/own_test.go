package data_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// TestFieldsPeopleAddInALargeTable: a field people added (forge 57a) is a
// column like any other: written, filtered and sorted by, converted when
// its type changes, and back with its values after it was removed. With the
// most fields a type keeps, the table is still built again whole.
func TestFieldsPeopleAddInALargeTable(t *testing.T) {
	f := setup(t)
	f.withTables()
	res := f.ok("entity.import", "contact", map[string]any{"entity": map[string]any{"name": "Contact", "own": map[string]any{"max": 300},
		"storage": map[string]any{"projection": "sql"}, "fields": []any{map[string]any{"id": "name", "name": "Name", "type": "text"}}}})
	f.wait("records.entity", "entity.contact", res.Seq)
	f.publish("contact", 1)
	own := func(command string, a map[string]any) {
		t.Helper()
		res := f.ok("entity.own."+command, "contact", a)
		f.wait("records.entityPublished", "entity.contact", res.Seq)
	}
	own("addField", map[string]any{"name": "Score", "type": "number"})
	for i := range 250 {
		f.ok("record.create", fmt.Sprint(1000+i), map[string]any{"entity": "contact", "values": map[string]any{"name": fmt.Sprint("c", i), "own_score": i}})
	}
	top := func(filter string) string {
		t.Helper()
		q := data.Query{Entity: "contact", Sort: []data.Sort{{Field: "own_score", Desc: true}}, Limit: 1, Filter: &data.Filter{}}
		if err := json.Unmarshal([]byte(filter), q.Filter); err != nil {
			t.Fatal(err)
		}
		got, err := data.Find(args(), *f.deps, q)
		if err != nil || len(got.Records) != 1 || got.Plan.Index != "sql" {
			t.Fatalf("%s: %v %+v", filter, err, got)
		}
		return string(got.Records[0]["_id"])
	}
	if got := top(`{"field":"own_score","op":"lt","value":100}`); got != `"1099"` {
		t.Errorf("the highest score under 100 is %s", got)
	}
	own("removeField", map[string]any{"field": "own_score"})
	if _, err := data.Find(args(), *f.deps, data.Query{Entity: "contact", Sort: []data.Sort{{Field: "own_score"}}}); err == nil {
		t.Error("sorted by a removed field")
	}
	// More columns than 200 rows may have values for in one statement; the
	// field put back builds the table again
	for i := range 120 {
		own("addField", map[string]any{"name": fmt.Sprint("Column ", i), "type": "number"})
	}
	own("restoreField", map[string]any{"field": "own_score"})
	if got := top(`{"field":"own_score","op":"lt","value":50}`); got != `"1049"` {
		t.Errorf("after putting it back the highest score under 50 is %s", got)
	}
	own("updateField", map[string]any{"field": "own_score", "type": "text"})
	f.settle()
	if got := top(`{"field":"own_score","op":"eq","value":"7"}`); got != `"1007"` {
		t.Errorf("the text 7 is of %s", got)
	}
}

// TestAskedForAFieldThatWasRemoved: a saved view may go on asking for a
// field people added after it was removed, or for a choice it no longer
// offers. It then finds nothing and says why, rather than failing or
// showing everybody, also through a group that follows it, and answers
// again once the field is back (forge 57c).
func TestAskedForAFieldThatWasRemoved(t *testing.T) {
	for _, large := range []bool{false, true} {
		t.Run(map[bool]string{false: "kv", true: "table"}[large], func(t *testing.T) {
			f := setup(t)
			f.withTables()
			storage := ""
			if large {
				storage = "sql"
			}
			for id, e := range map[string]map[string]any{
				"contact": {"name": "Contact", "own": map[string]any{}, "storage": map[string]any{"projection": storage}, "fields": []any{map[string]any{"id": "name", "name": "Name", "type": "text"}}},
				"saved":   {"name": "Saved", "fields": []any{map[string]any{"id": "filter", "name": "Filter", "type": "json"}}},
			} {
				res := f.ok("entity.import", id, map[string]any{"entity": e})
				f.wait("records.entity", "entity."+id, res.Seq)
				f.publish(id, 1)
			}
			own := func(command string, a map[string]any) {
				t.Helper()
				res := f.ok("entity.own."+command, "contact", a)
				f.wait("records.entityPublished", "entity.contact", res.Seq)
			}
			own("addField", map[string]any{"name": "Region", "type": "enum", "options": []any{map[string]any{"name": "North"}, map[string]any{"name": "South"}}})
			f.ok("record.create", "1", map[string]any{"entity": "contact", "values": map[string]any{"name": "Ana", "own_region": "north"}})
			f.ok("record.create", "2", map[string]any{"entity": "contact", "values": map[string]any{"name": "Bo"}})
			ask := `{"field":"own_region","op":"in","value":["north"]}`
			view := f.ok("record.create", "", map[string]any{"entity": "saved", "values": map[string]any{"filter": json.RawMessage(ask)}}).Target
			f.settle()
			check := func(what string, n int, problem bool) {
				t.Helper()
				for _, filter := range []string{ask, `{"not":{"not":` + ask + `}}`, `{"field":"_id","op":"in","among":{"entity":"contact","saved":{"entity":"saved","id":"` + view + `"}}}`} {
					res, err := data.Find(args(), *f.deps, data.Query{Entity: "contact", Filter: filterOf(t, filter)})
					if err != nil || len(res.Records) != n || (res.Plan.Problem != "") != problem {
						t.Errorf("%s: %s finds %d, %q, %v", what, filter, len(res.Records), res.Plan.Problem, err)
					}
				}
			}
			check("asked", 1, false)
			own("updateField", map[string]any{"field": "own_region", "options": []any{map[string]any{"name": "South"}}})
			check("without the choice", 0, true)
			own("removeField", map[string]any{"field": "own_region"})
			check("without the field", 0, true)
			own("restoreField", map[string]any{"field": "own_region"})
			own("updateField", map[string]any{"field": "own_region", "options": []any{map[string]any{"id": "north", "name": "North"}, map[string]any{"name": "South"}}})
			check("put back", 1, false)
			if _, err := data.Find(args(), *f.deps, data.Query{Entity: "contact", Filter: filterOf(t, `{"field":"own_never","op":"eq","value":1}`)}); err == nil {
				t.Error("a field that never was is no mistake")
			}
		})
	}
}
