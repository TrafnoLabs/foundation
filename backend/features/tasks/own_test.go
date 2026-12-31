package tasks_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/tasks"
)

// TestAProjectsOwnFields: a project's admin adds a column to its tasks
// (forge 57a); a member fills it in and may not change the column; nobody
// outside the project is told its name; and a second project of the same
// admin uses the same one.
func TestAProjectsOwnFields(t *testing.T) {
	f := setup(t)
	for _, who := range []uint64{alice, gus, bob} {
		f.grantApp(who, "user")
		if _, err := f.pol.Grant(t.Context(), nil, authz.GrantArgs{UserID: who, RoleID: authz.RoleEditor, Resource: "tenant:1", By: owner}); err != nil {
			t.Fatal(err)
		}
	}
	f.pol.Changed()
	bill := f.newProject(bob, "Billing", []string{strconv.FormatUint(alice, 10)}, nil)
	quiet := f.newProject(bob, "Quiet", nil, nil)
	web := f.newProject(owner, "Website", nil, nil)
	eventually(t, "Alice a member of Billing", 10*time.Second, func() bool { return has(alice, "member", bill) })

	refused := func(who uint64, command string, a map[string]any, code uint16, why string) {
		t.Helper()
		if res := f.doAs(user(who), command, tasks.EntityTask, a); res.Common.Code != code || !strings.Contains(res.Common.Message, why) {
			t.Errorf("%s as %d: %d %s, not %d %s", command, who, res.Common.Code, res.Common.Message, code, why)
		}
	}
	ok := func(who uint64, command string, a map[string]any) bus.Result {
		t.Helper()
		res := f.okOn(who, command, "", tasks.EntityTask, a)
		if err := f.p.Settle(t.Context(), features.LocalTenantID, entities.PublishedProjector); err != nil {
			t.Fatal(err)
		}
		return res
	}
	budget := map[string]any{"name": "Budget", "type": "money", "currency": "USD", "in": bill}
	refused(alice, "entity.own.addField", budget, 403, "")
	refused(gus, "entity.own.addField", budget, 403, "")
	refused(bob, "entity.own.addField", map[string]any{"name": "Budget", "type": "money"}, 422, "belong to a project")
	refused(owner, "entity.own.addField", map[string]any{"name": "Budget", "type": "money"}, 422, "belong to a project")
	refused(bob, "entity.own.addField", map[string]any{"name": "Budget", "type": "money", "in": web}, 403, "")
	refused(bob, "entity.own.addField", map[string]any{"name": "status", "type": "text", "in": bill}, 422, "already a field named")
	ok(bob, "entity.own.addField", budget)
	ok(bob, "entity.own.addField", map[string]any{"name": "Layoffs", "type": "text", "in": quiet})

	view := func(who uint64, in string) entities.OwnView {
		t.Helper()
		var v entities.OwnView
		raw, _ := json.Marshal(f.query(who, "entity.own", map[string]any{"entity": tasks.EntityTask, "in": in}))
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := view(bob, bill); !v.MayChange || v.By != "project" || v.Max != 60 || len(v.Fields) != 1 || v.Fields[0].ID != "own_budget" || len(v.Others) != 1 {
		t.Errorf("Billing's fields for Bob: %+v", v)
	}
	if v := view(alice, bill); v.MayChange || len(v.Fields) != 1 || len(v.Others) != 0 {
		t.Errorf("Billing's fields for Alice: %+v", v)
	}
	names := func(who uint64) string {
		t.Helper()
		raw, _ := json.Marshal(f.query(who, "entity.describe", map[string]any{"id": tasks.EntityTask, "published": true}))
		return string(raw)
	}
	if d := names(alice); !strings.Contains(d, "own_budget") || strings.Contains(d, "Layoffs") {
		t.Error("Alice is told of the column of a project she cannot see, or not of her own's")
	}
	if d := names(gus); strings.Contains(d, "own_budget") {
		t.Error("Gus is told of a column of a project he is not in")
	}

	// A member fills it in, by its id as any field
	task := strconv.FormatInt(time.Now().UnixNano(), 10)
	f.okOn(alice, "tasks.task.create", tasks.EntityTask, task, map[string]any{"project": bill, "title": "Invoice run"})
	f.okOn(alice, "record.update", tasks.EntityTask, task, map[string]any{"entity": tasks.EntityTask, "set": map[string]any{"own_budget": "1200.50"}})
	if got := f.get(tasks.EntityTask, task)["own_budget"]; got == nil {
		t.Error("the budget was not kept")
	}

	// Tasks' own commands take it too, for one task and for many, and a
	// null clears it (forge 57d)
	f.okOn(alice, "tasks.task.update", tasks.EntityTask, task, map[string]any{"title": "Invoices", "own_budget": "80"})
	if r := f.get(tasks.EntityTask, task); r["title"] != "Invoices" || !strings.HasPrefix(fmt.Sprint(r["own_budget"]), "80") {
		t.Errorf("changed with its own command: %v", r)
	}
	f.okOn(alice, "tasks.project.changeTasks", tasks.EntityProject, bill, map[string]any{"tasks": []string{task}, "set": map[string]any{"own_budget": "90"}})
	if r := f.get(tasks.EntityTask, task); !strings.HasPrefix(fmt.Sprint(r["own_budget"]), "90") {
		t.Errorf("changed with many: %v", r)
	}
	if res := f.doAs(user(alice), "tasks.task.update", task, map[string]any{"own_nothing": "1"}); res.Common.Code < 400 {
		t.Error("a column that does not exist was taken")
	}
	f.okOn(alice, "tasks.task.update", tasks.EntityTask, task, map[string]any{"own_budget": nil})
	if r := f.get(tasks.EntityTask, task); r["own_budget"] != nil {
		t.Errorf("not cleared: %v", r["own_budget"])
	}

	// The same column in the other project of its admin; a project of
	// somebody else's keeps him from changing it for both
	ok(bob, "entity.own.useField", map[string]any{"field": "own_budget", "in": quiet})
	ok(bob, "entity.own.updateField", map[string]any{"field": "own_budget", "name": "Money", "in": quiet})
	refused(bob, "entity.own.useField", map[string]any{"field": "own_budget", "in": web}, 403, "")
	ok(owner, "entity.own.useField", map[string]any{"field": "own_budget", "in": web})
	// It was made in Billing, so its admin still renames it, but does not
	// change what it holds for everybody
	ok(bob, "entity.own.updateField", map[string]any{"field": "own_budget", "name": "Cash", "in": quiet})
	ok(bob, "entity.own.updateField", map[string]any{"field": "own_budget", "name": "Money", "in": bill})
	refused(bob, "entity.own.updateField", map[string]any{"field": "own_budget", "type": "text", "in": bill}, 422, "also used in another project")
	refused(bob, "entity.own.updateField", map[string]any{"field": "own_budget", "currency": "EUR", "in": bill}, 422, "also used in another project")
	refused(bob, "entity.own.updateField", map[string]any{"field": "own_budget", "name": "Mine", "in": web}, 403, "")
	// nor by naming no project
	for _, c := range []string{"updateField", "moveField", "removeField"} {
		a := map[string]any{"field": "own_budget"}
		if c == "updateField" {
			a["name"] = "Mine"
		}
		refused(bob, "entity.own."+c, a, 422, "also used in another project")
	}
	ok(bob, "entity.own.removeField", map[string]any{"field": "own_budget", "in": quiet})
	ok(owner, "entity.own.removeField", map[string]any{"field": "own_budget"})
	refused(bob, "entity.own.restoreField", map[string]any{"field": "own_budget"}, 422, "also used in another project")
	ok(owner, "entity.own.restoreField", map[string]any{"field": "own_budget"})
	if v := view(bob, bill); len(v.Fields) != 1 || v.Fields[0].Name != "Money" {
		t.Errorf("Billing's fields after it left Quiet: %+v", v.Fields)
	}

	// A project's columns said all at once (forge 57e): only of projects
	// one sees, and Quiet keeps those it is left
	refused(bob, "entity.own.useFields", map[string]any{"fields": []string{"own_nothing"}, "in": quiet}, 422, "no field")
	refused(bob, "entity.own.useFields", map[string]any{"fields": []string{}, "in": web}, 403, "")
	refused(alice, "entity.own.useFields", map[string]any{"fields": []string{"own_budget"}, "in": bill}, 403, "")
	ok(bob, "entity.own.useFields", map[string]any{"fields": []string{"own_budget"}, "in": quiet})
	if v := view(bob, quiet); len(v.Fields) != 1 || v.Fields[0].ID != "own_budget" || len(v.Removed) != 1 {
		t.Errorf("Quiet's fields: %+v", v)
	}
}

// TestAProjectsOwnFieldsAreCopied (forge 57e): a project made from another
// has the same columns with what its tasks hold in them, dates moved and
// people only when they come along; whoever made it may not rename them,
// and a deleted project gives them up.
func TestAProjectsOwnFieldsAreCopied(t *testing.T) {
	f := setup(t)
	for _, who := range []uint64{alice, bob} {
		f.grantApp(who, "user")
		if _, err := f.pol.Grant(t.Context(), nil, authz.GrantArgs{UserID: who, RoleID: authz.RoleEditor, Resource: "tenant:1", By: owner}); err != nil {
			t.Fatal(err)
		}
	}
	f.pol.Changed()
	a := strconv.FormatUint(alice, 10)
	from := f.newProject(bob, "Campaign", []string{a}, nil)
	eventually(t, "the grants on Campaign", 10*time.Second, func() bool { return has(alice, "member", from) && has(bob, "projectAdmin", from) })
	add := func(args map[string]any) {
		t.Helper()
		args["in"] = from
		f.okOn(bob, "entity.own.addField", "", tasks.EntityTask, args)
	}
	add(map[string]any{"name": "Channel", "type": "enum", "options": []map[string]any{{"name": "Mail"}, {"name": "Social"}}})
	add(map[string]any{"name": "Cost", "type": "money", "currency": "USD"})
	add(map[string]any{"name": "Live on", "type": "date"})
	add(map[string]any{"name": "Reviewer", "type": "user"})
	add(map[string]any{"name": "Old", "type": "text"})
	id := func(n int64) string { return strconv.FormatInt(time.Now().UnixNano()+n, 10) }
	task := id(1)
	f.okOn(alice, "tasks.task.create", tasks.EntityTask, task, map[string]any{"project": from, "title": "Newsletter", "start": "2027-01-04"})
	f.okOn(alice, "tasks.task.update", tasks.EntityTask, task, map[string]any{"own_channel": "mail", "own_cost": "80", "own_live_on": "2027-01-10", "own_reviewer": a, "own_old": "x"})
	f.okOn(bob, "entity.own.removeField", "", tasks.EntityTask, map[string]any{"field": "own_old", "in": from})

	// The chat's tools name them and their choices as people do (forge
	// 57e); an import and a new task take them by id
	saw, _ := json.Marshal(f.tool(user(alice), "tasks.list", map[string]any{"project": from}))
	for _, want := range []string{`"columns":{"Channel":"Mail"`, `"Live on":"2027-01-10"`, `"choices":["Mail","Social"]`} {
		if !strings.Contains(string(saw), want) {
			t.Errorf("tasks.list does not say %s: %s", want, saw)
		}
	}
	if strings.Contains(string(saw), "Old") {
		t.Error("tasks.list says a removed column")
	}
	if r := f.tool(user(alice), "tasks.update", map[string]any{"task": task, "columns": map[string]any{"channel": "social", "Cost": 80.5}}); r["changed"] != true {
		t.Errorf("tasks.update: %v", r)
	}
	if r := f.get(tasks.EntityTask, task); r["own_channel"] != "social" || !strings.HasPrefix(fmt.Sprint(r["own_cost"]), "80.5") {
		t.Errorf("after tasks.update: %v", r)
	}
	for _, c := range []struct {
		columns map[string]any
		why     string
	}{{map[string]any{"Chanel": "Mail"}, "no column called Chanel; it has: Channel, Cost, Live on, Reviewer"}, {map[string]any{"Channel": "Radio"}, "Channel is one of: Mail, Social"}, {map[string]any{"Old": "y"}, "no column called Old"}} {
		if r := f.tool(user(alice), "tasks.update", map[string]any{"task": task, "columns": c.columns}); r["changed"] != false || !strings.Contains(fmt.Sprint(r["error"]), c.why) {
			t.Errorf("tasks.update %v: %v", c.columns, r)
		}
	}
	made := f.tool(user(alice), "tasks.create", map[string]any{"project": from, "title": "Post", "columns": map[string]any{"Channel": "Social"}})
	if r := f.get(tasks.EntityTask, fmt.Sprint(made["task"])); r == nil || r["own_channel"] != "social" {
		t.Errorf("tasks.create %v: %v", made, r)
	}
	f.okOn(alice, "tasks.project.importTasks", tasks.EntityProject, from, map[string]any{"batch": "own", "rows": []any{map[string]any{"title": "Flyer", "own_channel": "mail", "own_cost": "12.00"}}})
	if r := f.get(tasks.EntityTask, "own-1"); r["own_channel"] != "mail" || r["own_cost"] == nil {
		t.Errorf("imported: %v", r)
	}
	f.okOn(bob, "tasks.project.deleteTasks", tasks.EntityProject, from, map[string]any{"tasks": []string{"own-1", fmt.Sprint(made["task"])}})
	f.okOn(alice, "tasks.task.update", tasks.EntityTask, task, map[string]any{"own_channel": "mail", "own_cost": "80"})

	view := func(who uint64, in string) (v entities.OwnView) {
		t.Helper()
		raw, _ := json.Marshal(f.query(who, "entity.own", map[string]any{"entity": tasks.EntityTask, "in": in}))
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	copied := func(args map[string]any) (string, map[string]any) {
		t.Helper()
		to := id(2)
		f.okOn(alice, "tasks.project.copy", tasks.EntityProject, to, args)
		eventually(t, "the copy", 20*time.Second, func() bool {
			p := f.get(tasks.EntityProject, to)
			return p != nil && p["copying"] == nil && has(alice, "projectAdmin", to)
		})
		f.settle()
		if v := view(alice, to); len(v.Fields) != 4 || v.Fields[0].ID != "own_channel" || !v.MayChange {
			t.Errorf("the copy's columns: %+v", v)
		}
		rows := f.find(user(owner), tasks.EntityTask, map[string]any{"project": to})
		if len(rows) != 1 {
			t.Fatalf("the copy's tasks: %v", rows)
		}
		return to, rows[0]
	}
	tpl, r := copied(map[string]any{"name": "Every campaign", "from": from, "template": true})
	if r["own_channel"] != "mail" || !strings.HasPrefix(fmt.Sprint(r["own_cost"]), "80") || r["own_live_on"] != "2027-01-10" || r["own_reviewer"] != nil || r["own_old"] != nil {
		t.Errorf("in the template: %v", r)
	}
	next, r := copied(map[string]any{"name": "Spring", "from": from, "start": "2027-03-04", "assignees": true})
	if r["own_live_on"] != "2027-03-10" || fmt.Sprint(r["own_reviewer"]) != a {
		t.Errorf("in the next one: %v", r)
	}

	// Alice's copies do not take the column from Bob, nor give it to her
	f.okOn(bob, "entity.own.updateField", "", tasks.EntityTask, map[string]any{"field": "own_channel", "name": "Medium", "in": from})
	if res := f.doAs(user(alice), "entity.own.updateField", tasks.EntityTask, map[string]any{"field": "own_channel", "name": "Mine", "in": next}); res.Common.Code != 422 || !strings.Contains(res.Common.Message, "also used in another project") {
		t.Errorf("renamed by a copy's admin: %d %s", res.Common.Code, res.Common.Message)
	}

	f.okOn(alice, "tasks.project.delete", tasks.EntityProject, next, map[string]any{})
	eventually(t, "Spring is deleted", 20*time.Second, func() bool { return f.get(tasks.EntityProject, next) == nil })
	raw, _ := json.Marshal(f.query(owner, "entity.describe", map[string]any{"id": tasks.EntityTask, "published": true}))
	if strings.Contains(string(raw), next) || !strings.Contains(string(raw), tpl) {
		t.Error("the deleted project still has columns, or the template lost its own")
	}
}
