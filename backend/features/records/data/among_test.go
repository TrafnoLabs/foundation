package data_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// groups defines person (a large table or not), club, member, which puts a
// person in a club and is read by whom it names in reader, and saved, a
// kept filter.
func (f *fixture) clubs(large bool) {
	f.t.Helper()
	text := func(names ...string) []any {
		var out []any
		for _, n := range names {
			out = append(out, map[string]any{"name": n, "type": "text"})
		}
		return out
	}
	f.ok("entity.create", "person", map[string]any{"name": "person", "fields": text("name", "job")})
	rev := 1
	if large {
		f.ok("entity.setStorage", "person", map[string]any{"storage": map[string]any{"projection": "sql"}})
		rev++
	}
	f.publish("person", rev)
	f.ok("entity.create", "club", map[string]any{"name": "club", "fields": text("name")})
	f.publish("club", 1)
	f.ok("entity.create", "member", map[string]any{"name": "member", "fields": append(text("reader"),
		map[string]any{"name": "club", "type": "relation", "relation": map[string]any{"entity": "club"}},
		map[string]any{"name": "person", "type": "relation", "relation": map[string]any{"entity": "person"}})})
	f.ok("entity.addIndex", "member", map[string]any{"fields": []string{"club"}})
	f.ok("entity.setAccess", "member", map[string]any{"access": records.Access{Read: "(record.reader ?? '') == '' || record.reader == principal.user"}})
	f.publish("member", 3)
	f.ok("entity.create", "saved", map[string]any{"name": "saved", "fields": []any{
		map[string]any{"name": "next", "type": "relation", "relation": map[string]any{"entity": "saved"}},
		map[string]any{"name": "where", "type": "json"}, map[string]any{"name": "filter", "type": "json"}}})
	f.publish("saved", 1)
}

func inClub(club string) string {
	return fmt.Sprintf(`{"field":"_id","op":"in","among":{"entity":"member","field":"person","filter":{"field":"club","value":%q},"about":{"entity":"club","id":%q}}}`, club, club)
}

func filterOf(t *testing.T, s string) *data.Filter {
	t.Helper()
	var f data.Filter
	if err := json.Unmarshal([]byte(s), &f); err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return &f
}

// TestAmong asks who has a job like something and is in, or not in, a club,
// from a type kept in the KV and from a large table, and follows it live.
func TestAmong(t *testing.T) {
	for _, large := range []bool{false, true} {
		t.Run(map[bool]string{false: "kv", true: "table"}[large], func(t *testing.T) {
			f := setup(t)
			f.withTables()
			f.clubs(large)
			create := func(entity string, values map[string]any) string {
				return f.ok("record.create", "", map[string]any{"entity": entity, "values": values}).Target
			}
			who := map[string]string{}
			for name, job := range map[string]string{"Ana": "Head of Marketing", "Bo": "marketing manager", "Cy": "Engineer", "Marketa": "", "Di": "Sales"} {
				v := map[string]any{"name": name}
				if job != "" {
					v["job"] = job
				}
				who[name] = create("person", v)
			}
			club, other := create("club", map[string]any{"name": "Beta"}), create("club", map[string]any{"name": "Other"})
			ana := create("member", map[string]any{"club": club, "person": who["Ana"]})
			create("member", map[string]any{"club": club, "person": who["Cy"]})
			create("member", map[string]any{"club": other, "person": who["Di"]})
			create("member", map[string]any{"club": club, "person": who["Marketa"], "reader": "7"})
			like := `{"or":[{"field":"name","op":"contains","value":"market"},{"field":"job","op":"contains","value":"MARKET"}]}`
			view := create("saved", map[string]any{"filter": json.RawMessage(like)})
			named := create("saved", map[string]any{"where": map[string]any{"name": "Di"}})
			f.settle()
			q := func(filter string) data.Query {
				return data.Query{Entity: "person", Filter: filterOf(t, filter), Sort: []data.Sort{{Field: "name"}}}
			}
			ask := func(filter string, want ...string) {
				t.Helper()
				res, err := data.Find(args(), *f.deps, q(filter))
				if err != nil {
					t.Fatalf("%s: %v", filter, err)
				}
				var got []string
				for _, r := range res.Records {
					var n string
					_ = json.Unmarshal(r["name"], &n)
					got = append(got, n)
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s: %v, want %v", filter, got, want)
				}
				s, err := data.Summarize(args(), *f.deps, data.Aggregation{Entity: "person", Filter: filterOf(t, filter), Aggregates: []data.Aggregate{{Op: "count"}}})
				if err != nil || len(want) > 0 && string(s.Groups[0].Values["count"]) != fmt.Sprint(len(want)) {
					t.Errorf("%s counts %+v, %v, want %d", filter, s.Groups, err, len(want))
				}
			}
			in := inClub(club)
			saved := func(id string) string {
				return fmt.Sprintf(`{"field":"_id","op":"in","among":{"entity":"person","saved":{"entity":"saved","id":%q}}}`, id)
			}
			ask(like, "Ana", "Bo", "Marketa")
			ask(`{"not":`+like+`}`, "Cy", "Di")
			ask(`{"not":{"field":"job","op":"contains","value":"market"}}`, "Cy", "Di", "Marketa") // one without a job is not like it
			ask(in, "Ana", "Cy")                                                                   // the membership its reader may not see does not count
			ask(`{"and":[`+like+`,`+in+`]}`, "Ana")
			ask(`{"and":[`+like+`,{"not":`+in+`}]}`, "Bo", "Marketa")
			ask(`{"or":[{"field":"name","value":"Bo"},`+inClub(other)+`]}`, "Bo", "Di")
			ask(saved(view), "Ana", "Bo", "Marketa")
			ask(saved(named), "Di")
			ask(`{"and":[{"not":`+saved(view)+`},`+in+`]}`, "Cy")

			live, notIn := f.find(q(`{"and":[`+like+`,`+in+`]}`)), f.find(q(`{"not":`+in+`}`))
			same := func() {
				t.Helper()
				f.matches(t, live, q(`{"and":[`+like+`,`+in+`]}`))
				f.matches(t, notIn, q(`{"not":`+in+`}`))
			}
			same()
			create("member", map[string]any{"club": club, "person": who["Bo"]})
			f.settle()
			ask(`{"and":[`+like+`,`+in+`]}`, "Ana", "Bo")
			same()
			f.ok("record.delete", ana, map[string]any{"entity": "member"})
			f.ok("record.update", who["Bo"], map[string]any{"entity": "person", "set": map[string]any{"name": "Bob"}})
			f.settle()
			ask(`{"and":[`+like+`,`+in+`]}`, "Bob")
			same()

			// A saved filter is followed as it is now
			follows := f.find(q(saved(view)))
			f.matches(t, follows, q(saved(view)))
			f.ok("record.update", view, map[string]any{"entity": "saved", "set": map[string]any{"filter": json.RawMessage(in)}})
			f.settle()
			ask(saved(view), "Bob", "Cy")
			f.matches(t, follows, q(saved(view)))

			// The one a field of a record names, whichever it names now
			group := create("saved", map[string]any{"next": view})
			through := `{"field":"_id","op":"in","among":{"entity":"person","saved":{"entity":"saved","id":"` + group + `","field":"next"}}}`
			f.settle()
			ask(through, "Bob", "Cy")
			members := f.find(q(through))
			f.matches(t, members, q(through))
			f.ok("record.update", group, map[string]any{"entity": "saved", "set": map[string]any{"next": named}})
			f.settle()
			ask(through, "Di")
			f.matches(t, members, q(through))
			f.ok("record.update", group, map[string]any{"entity": "saved", "set": map[string]any{"next": nil}})
			f.settle()

			// What cannot be answered finds nobody and says why, never everybody,
			// and a live query goes on
			circle := create("saved", map[string]any{})
			f.ok("record.update", circle, map[string]any{"entity": "saved", "set": map[string]any{"filter": json.RawMessage(`{"not":` + saved(circle) + `}`)}})
			f.ok("record.delete", club, map[string]any{"entity": "club"})
			f.settle()
			for filter, want := range map[string]string{
				`{"not":` + in + `}`: "gone", saved("404"): "gone", through: "not there", `{"not":` + through + `}`: "not there",
				saved(circle): "circle", `{"or":[` + in + `,{"field":"name","value":"Cy"}]}`: "gone",
				`{"not":` + saved(view) + `}`: "gone", // whose own filter is about the club
			} {
				ask(filter)
				res, _ := data.Find(args(), *f.deps, q(filter))
				s, _ := data.Summarize(args(), *f.deps, data.Aggregation{Entity: "person", Filter: filterOf(t, filter), Aggregates: []data.Aggregate{{Op: "count"}}})
				if !strings.Contains(res.Plan.Problem, want) || s.Plan.Problem != res.Plan.Problem {
					t.Errorf("%s: the problem is %q and %q, want %q", filter, res.Plan.Problem, s.Plan.Problem, want)
				}
			}
			same()
			f.matches(t, members, q(through))
			f.ok("record.update", group, map[string]any{"entity": "saved", "set": map[string]any{"next": named}})
			f.settle()
			ask(through, "Di")
			f.matches(t, members, q(through))
			for filter, want := range map[string]string{
				`{"field":"_id","op":"eq","among":{"entity":"member"}}`:                "in condition",
				`{"field":"_id","op":"in","among":{"entity":"nothing"}}`:               "nothing",
				`{"field":"_id","op":"in","among":{"entity":"member","field":"nope"}}`: "no field",
				`{"field":"name","not":{"field":"name","value":"Bo"}}`:                 "one of them",
				`{"field":"_id","op":"in","value":["a"],"among":{"entity":"member"}}`:  "in place of value",
			} {
				if _, err := data.Find(args(), *f.deps, q(filter)); err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("%s: %v, want %q", filter, err, want)
				}
			}
		})
	}
}
