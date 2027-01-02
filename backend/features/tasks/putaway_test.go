package tasks_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/tasks"
)

// Forge 30p-1: everything made here has a way out. Tasks are archived, brought
// back and deleted with what hangs on them; a status goes once its tasks have
// another; and a project goes away, comes back and is deleted with its tasks.
func TestTasksHaveAWayOut(t *testing.T) {
	f := setup(t)
	web := f.newProject(owner, "Website relaunch", []string{strconv.FormatUint(alice, 10)}, []string{strconv.FormatUint(gus, 10)})
	other := f.newProject(owner, "Shop", nil, nil)
	eventually(t, "their grants", 10*time.Second, func() bool {
		return has(alice, "member", web) && has(gus, "guest", web) && has(owner, "projectAdmin", web)
	})
	ws := f.statuses(web)
	made := 0
	mk := func(as uint64, project, title string, more map[string]any) string {
		made++
		id := fmt.Sprintf("%d", time.Now().UnixNano()+int64(made))
		args := map[string]any{"project": project, "title": title}
		for k, v := range more {
			args[k] = v
		}
		f.okOn(as, "tasks.task.create", tasks.EntityTask, id, args)
		return id
	}
	state := func(id string) string { return fmt.Sprint(f.get(tasks.EntityTask, id)["state"]) }
	refused := func(as uint64, typ, target string, args map[string]any) {
		t.Helper()
		if res := f.doAs(user(as), typ, target, args); res.Common.Code < 400 || strings.Contains(res.Common.Message, "graph failed") {
			t.Errorf("%s %v was not refused: %s", typ, args, res.Common.Message)
		}
	}
	login, search := mk(alice, web, "Login fails", nil), mk(alice, web, "Search is slow", nil)
	cart := mk(alice, web, "Cart is empty", map[string]any{"parent": login})
	till := mk(owner, other, "Till is stuck", nil)
	f.okOn(alice, "tasks.task.block", tasks.EntityTask, search, map[string]any{"by": login})
	f.okOn(alice, "record.create", tasks.EntityCheck, "88001", map[string]any{"entity": tasks.EntityCheck, "values": map[string]any{"project": web, "task": login, "text": "Try it"}})

	one := func(ids ...string) map[string]any { return map[string]any{"tasks": ids} }
	refused(gus, "tasks.project.archiveTasks", web, one(login))
	refused(alice, "tasks.project.archiveTasks", web, one())
	refused(alice, "tasks.project.archiveTasks", web, one(login, till))
	refused(alice, "tasks.project.deleteTasks", web, one(login))
	refused(owner, "tasks.project.deleteTasks", web, one(till))
	f.okOn(alice, "tasks.project.archiveTasks", tasks.EntityProject, web, one(login, search))
	if state(login) != "archived" || state(cart) != "active" {
		t.Errorf("archived: %s and %s", state(login), state(cart))
	}
	f.okOn(alice, "tasks.project.restoreTasks", tasks.EntityProject, web, one(login))
	if state(login) != "active" || state(search) != "archived" {
		t.Errorf("brought back: %s and %s", state(login), state(search))
	}

	// A status goes, and its tasks, the archived one too, go where they are told
	refused(alice, "tasks.status.remove", ws["To do"], map[string]any{"to": ws["Doing"]})
	refused(owner, "tasks.status.remove", ws["To do"], map[string]any{})
	refused(owner, "tasks.status.remove", ws["To do"], map[string]any{"to": f.statuses(other)["Doing"]})
	refused(owner, "tasks.status.remove", ws["Done"], map[string]any{"to": ws["Doing"]})
	f.okOn(owner, "tasks.status.remove", tasks.EntityStatus, ws["To do"], map[string]any{"to": ws["Doing"]})
	f.okOn(owner, "tasks.status.remove", tasks.EntityStatus, ws["Review"], map[string]any{})
	if n := len(f.statuses(web)); n != 2 {
		t.Errorf("%d statuses are left, not 2", n)
	}
	for _, id := range []string{login, search, cart} {
		if got := fmt.Sprint(f.get(tasks.EntityTask, id)["status"]); got != ws["Doing"] {
			t.Errorf("%s is in %s", id, got)
		}
	}
	f.okOn(alice, "tasks.task.complete", tasks.EntityTask, cart, map[string]any{})

	// The project goes away with its tasks, and comes back without the one put away before
	refused(alice, "tasks.project.archive", web, map[string]any{})
	refused(owner, "tasks.project.sweep", web, map[string]any{})
	f.okOn(owner, "tasks.project.archive", tasks.EntityProject, web, map[string]any{})
	eventually(t, "its tasks put away", 20*time.Second, func() bool { return state(login) == "archived" && state(cart) == "archived" })
	refused(owner, "tasks.task.create", "88002", map[string]any{"project": web, "title": "Late"})
	refused(owner, "tasks.project.restoreTasks", web, one(search))
	f.okOn(owner, "tasks.project.restore", tasks.EntityProject, web, map[string]any{})
	eventually(t, "its tasks back", 20*time.Second, func() bool { return state(login) == "active" && state(cart) == "active" })
	if state(search) != "archived" || state(till) != "active" {
		t.Errorf("after it came back: %s and %s", state(search), state(till))
	}

	// A task goes for good, with its checklist, and nothing points at it
	f.okOn(owner, "tasks.project.deleteTasks", tasks.EntityProject, web, one(login))
	if f.get(tasks.EntityTask, login) != nil || f.get(tasks.EntityCheck, "88001") != nil {
		t.Error("the task or its checklist is still there")
	}
	if c, s := f.get(tasks.EntityTask, cart), f.get(tasks.EntityTask, search); c["parent"] != nil || len(fmt.Sprint(s["blockedBy"])) > 5 {
		t.Errorf("still pointing at it: %v and %v", c["parent"], s["blockedBy"])
	}

	// And the project
	for i := range 130 {
		mk(owner, web, fmt.Sprintf("More %d", i), nil)
	}
	refused(alice, "tasks.project.delete", web, map[string]any{})
	f.okOn(owner, "tasks.project.delete", tasks.EntityProject, web, map[string]any{})
	eventually(t, "the project deleted", 30*time.Second, func() bool { return f.get(tasks.EntityProject, web) == nil })
	if f.get(tasks.EntityTask, cart) != nil || f.get(tasks.EntityTask, search) != nil || len(f.statuses(web)) != 0 {
		t.Error("something of the project is left")
	}
	if state(till) != "active" {
		t.Error("another project's task went too")
	}
}

// Forge 099-169: a project's statuses are put in another order, by its
// administrators, and only among their own.
func TestStatusesAreReordered(t *testing.T) {
	f := setup(t)
	web := f.newProject(owner, "Website relaunch", []string{strconv.FormatUint(alice, 10)}, nil)
	other := f.newProject(owner, "Shop", nil, nil)
	eventually(t, "their grants", 10*time.Second, func() bool { return has(alice, "member", web) && has(owner, "projectAdmin", web) })
	ws, far := f.statuses(web), f.statuses(other)
	order := func(want string) {
		t.Helper()
		f.settle()
		at := map[string]string{}
		var ranks []string
		for name, id := range ws {
			r := fmt.Sprint(f.get(tasks.EntityStatus, id)["rank"])
			at[r] = name
			ranks = append(ranks, r)
		}
		slices.Sort(ranks)
		var names []string
		for _, r := range ranks {
			names = append(names, at[r])
		}
		if got := strings.Join(names, ", "); got != want {
			t.Errorf("the order is %s, not %s", got, want)
		}
	}
	move := func(name string, args map[string]any) {
		t.Helper()
		f.okOn(owner, "tasks.status.move", tasks.EntityStatus, ws[name], args)
	}
	order("To do, Doing, Review, Done")
	move("Review", map[string]any{"after": ws["To do"], "before": ws["Doing"]})
	order("To do, Review, Doing, Done")
	move("Done", map[string]any{"before": ws["To do"]}) // first
	order("Done, To do, Review, Doing")
	move("Done", map[string]any{"after": ws["Doing"]}) // last
	order("To do, Review, Doing, Done")
	move("Doing", map[string]any{"after": ws["To do"]}) // right after it, though what follows is not named
	order("To do, Doing, Review, Done")
	move("To do", map[string]any{"before": ws["Done"]}) // right before it
	order("Doing, Review, To do, Done")

	for why, c := range map[string]struct {
		as   uint64
		args map[string]any
	}{
		"administrator":    {alice, map[string]any{"after": ws["Done"]}},
		"say which status": {owner, map[string]any{}},
		"beside itself":    {owner, map[string]any{"after": ws["To do"]}},
		"in its project":   {owner, map[string]any{"after": far["Done"]}},
	} {
		res := f.doAs(user(c.as), "tasks.status.move", ws["To do"], c.args)
		if said := res.Common.Message + fmt.Sprint(res.Problems); res.Common.Code < 400 || strings.Contains(said, "graph failed") || (c.as == owner && !strings.Contains(said, why)) {
			t.Errorf("%s: %d %s", why, res.Common.Code, said)
		}
	}
	order("Doing, Review, To do, Done")
}
