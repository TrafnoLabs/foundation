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
	refused(bob, "entity.own.updateField", map[string]any{"field": "own_budget", "name": "Mine", "in": quiet}, 422, "also used in another project")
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
}
