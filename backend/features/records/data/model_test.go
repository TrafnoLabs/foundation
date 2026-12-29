package data_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// What a model outside Axiom reads holds nothing that is closed to AI
// (forge 77g-1), whether a type keeps its records in KV or in a table: not
// by a page, one record, a number, or what another record points to.
func TestAModelReadsOnlyWhatIsOpen(t *testing.T) {
	for _, sql := range []bool{false, true} {
		t.Run(fmt.Sprintf("sql=%v", sql), func(t *testing.T) {
			f := setup(t)
			f.withTables()
			data.SetClosedVolumes(func(features.Principal) []string { return []string{"7"} })
			t.Cleanup(func() { data.SetClosedVolumes(nil) })
			f.ok("entity.create", "note", map[string]any{"name": "Note", "titleField": "title", "fields": []any{
				map[string]any{"name": "title", "type": "text"},
				map[string]any{"name": "volume", "type": "text"},
				map[string]any{"id": data.ClosedField, "name": "Closed", "type": "bool"},
				map[string]any{"name": "words", "type": "number"},
				map[string]any{"name": "about", "type": "relation", "relation": map[string]any{"entity": "note"}},
			}})
			rev := 1
			if sql {
				f.ok("entity.setStorage", "note", map[string]any{"storage": map[string]any{"projection": "sql"}})
				rev++
			}
			f.publish("note", rev)
			note := func(id string, v map[string]any) {
				f.ok("record.create", id, map[string]any{"entity": "note", "values": v})
			}
			note("b1", map[string]any{"title": "Closed book", "volume": "7", "words": 100})
			note("p1", map[string]any{"title": "Plain", "words": 1})
			note("p2", map[string]any{"title": "Placed", "volume": "8", "words": 2, "about": "b1"})
			note("m1", map[string]any{"title": "Said so", "words": 1000, data.ClosedField: true})
			f.settle()

			model := args()
			model.Ctx = dataclass.ForModel(model.Ctx)
			titles := func(a features.ServiceArgs, q data.Query) (string, bool) {
				t.Helper()
				q.Entity, q.Sort = "note", []data.Sort{{Field: "title"}}
				res, err := data.Find(a, *f.deps, q)
				if err != nil {
					t.Fatal(err)
				}
				var out []string
				for _, r := range res.Records {
					out = append(out, str(r["title"]))
				}
				return strings.Join(out, ","), res.Plan.LeftOut
			}
			if got, left := titles(args(), data.Query{}); got != `"Closed book","Placed","Plain","Said so"` || left {
				t.Fatalf("a person reads %s (left out %v)", got, left)
			}
			if got, left := titles(model, data.Query{}); got != `"Placed","Plain"` || !left {
				t.Fatalf("a model reads %s (left out %v)", got, left)
			}
			eight := json.RawMessage(`"8"`)
			if got, left := titles(model, data.Query{Filter: &data.Filter{Field: "volume", Op: "eq", Value: eight}}); got != `"Placed"` || left {
				t.Fatalf("a filter that meets nothing closed: %s (left out %v)", got, left)
			}
			sum, err := data.Summarize(model, *f.deps, data.Aggregation{Entity: "note", Aggregates: []data.Aggregate{{Op: "count", As: "n"}, {Op: "sum", Field: "words", As: "words"}}})
			if raw, _ := json.Marshal(sum.Groups); err != nil || !strings.Contains(string(raw), `"n":2`) || strings.Contains(string(raw), "1103") || !sum.Plan.LeftOut {
				t.Fatalf("a model counts %s %v (left out %v)", raw, err, sum.Plan.LeftOut)
			}
			res, err := data.Find(model, *f.deps, data.Query{Entity: "note", Where: map[string]json.RawMessage{"title": json.RawMessage(`"Placed"`)}, Expand: []string{"about"}})
			if raw, _ := json.Marshal(res.Records); err != nil || len(res.Records) != 1 || strings.Contains(string(raw), "Closed book") {
				t.Fatalf("what a record points to: %s %v", raw, err)
			}

			// One record by its id, and a subscription, are refused or
			// filtered where queries are opened
			ask := func(query string, params any) (any, *features.ServiceResponse) {
				raw, _ := json.Marshal(params)
				got, _, fail := f.subs.Once(model, query, raw)
				return got, fail
			}
			if _, fail := ask("records.get", map[string]any{"entity": "note", "id": "b1"}); fail == nil || fail.ErrorCode != live.CodeClosedToAI {
				t.Fatalf("a closed record by its id: %+v", fail)
			}
			if got, fail := ask("records.get", map[string]any{"entity": "note", "id": "p1"}); fail != nil || !strings.Contains(fmt.Sprintf("%s", got), "Plain") {
				t.Fatalf("an open record by its id: %s %+v", got, fail)
			}
			for _, q := range []string{"records.find", "records.list"} {
				got, fail := ask(q, map[string]any{"entity": "note"})
				if raw, _ := json.Marshal(got); fail != nil || strings.Contains(string(raw), "Closed book") || strings.Contains(string(raw), "Said so") || !strings.Contains(string(raw), "Plain") {
					t.Fatalf("%s: %s %+v", q, raw, fail)
				}
			}

			got, fail := ask("records.aggregate", map[string]any{"entity": "note", "groupBy": "title", "aggregates": []any{map[string]any{"op": "count"}}})
			if raw, _ := json.Marshal(got); fail != nil || strings.Contains(string(raw), "Closed book") || !strings.Contains(string(raw), "Plain") || !strings.Contains(string(raw), "someClosedToAi") {
				t.Fatalf("records.aggregate: %s %+v", raw, fail)
			}

			// Deciding a command sees all, and notes it
			ctx, held := dataclass.With(dataclass.Deciding(model.Ctx))
			deciding := model
			deciding.Ctx = ctx
			if got, _ := titles(deciding, data.Query{Where: map[string]json.RawMessage{"title": json.RawMessage(`"Plain"`)}}); got != `"Plain"` || held.Set().Has(dataclass.Closed) {
				t.Fatalf("deciding over what is open: %s, held %s", got, held.Set())
			}
			if got, _ := titles(deciding, data.Query{}); len(strings.Split(got, ",")) != 4 || !held.Set().Has(dataclass.Closed) {
				t.Fatalf("deciding: %s, held %s", got, held.Set())
			}
		})
	}
}

// A subscription for a model gives one answer and follows nothing.
func TestAModelGetsOneAnswer(t *testing.T) {
	f := setup(t)
	f.task()
	f.ok("record.create", "a", map[string]any{"entity": "task", "values": map[string]any{"title": "One"}})
	f.settle()
	a := args()
	a.Ctx = dataclass.ForModel(t.Context())
	s := &listSink{}
	if fail := f.subs.Open(subscribe.OpenArgs{ServiceArgs: a, Query: "records.list", Params: json.RawMessage(`{"entity":"task"}`), Sink: s}); fail != nil {
		t.Fatal(fail.Message)
	}
	person := &listSink{}
	b := args()
	b.Ctx = t.Context()
	if fail := f.subs.Open(subscribe.OpenArgs{ServiceArgs: b, Query: "records.list", Params: json.RawMessage(`{"entity":"task"}`), Sink: person}); fail != nil {
		t.Fatal(fail.Message)
	}
	eventually(t, waiting(func() bool { return s.count() == 1 && person.count() == 1 }))
	f.ok("record.create", "b", map[string]any{"entity": "task", "values": map[string]any{"title": "Two"}})
	eventually(t, waiting(func() bool { return person.count() == 2 }))
	if s.count() != 1 {
		t.Fatal("a model's subscription followed a change")
	}
}

// A query that says nothing of models is refused to one.
func TestAModelIsRefusedWhatIsNotMarked(t *testing.T) {
	f := setup(t)
	for i, use := range []live.ModelUse{"", live.ModelNever} {
		id := fmt.Sprintf("test.private%d", i)
		live.Queries.Register(f.reg, live.Query{Descriptor: extensions.Descriptor{ID: id}, Title: "Private", Model: use, Run: func(fd live.Feed) error { fd.Snapshot("secret", live.Position{}); return nil }})
		a := args()
		if got, _, fail := f.subs.Once(a, id, nil); fail != nil || got != "secret" {
			t.Fatalf("a person: %v %+v", got, fail)
		}
		a.Ctx = dataclass.ForModel(a.Ctx)
		if got, _, fail := f.subs.Once(a, id, nil); fail == nil || fail.ErrorCode != "not_for_models" {
			t.Fatalf("a model: %v %+v", got, fail)
		}
	}
}

func waiting(ok func() bool) func() string {
	return func() string {
		if ok() {
			return ""
		}
		return "it did not happen"
	}
}
