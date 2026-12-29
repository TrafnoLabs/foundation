package tasks_test

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/tasks"
)

// Forge 61d: done is not out. A done task is marked as out, alone or with all
// that are finished in its project; opening it again takes the mark off; and a
// guest, who may move a task, says nothing about what is out.
func TestTasksAreOut(t *testing.T) {
	f := setup(t)
	web := f.newProject(owner, "Website relaunch", []string{strconv.FormatUint(alice, 10)}, []string{strconv.FormatUint(gus, 10)})
	other := f.newProject(owner, "Shop", nil, nil)
	eventually(t, "their grants", 10*time.Second, func() bool { return has(alice, "member", web) && has(gus, "guest", web) })
	ws := f.statuses(web)
	made := 0
	mk := func(as uint64, project, title string, done bool) string {
		made++
		id := fmt.Sprintf("%d", time.Now().UnixNano()+int64(made))
		f.okOn(as, "tasks.task.create", tasks.EntityTask, id, map[string]any{"project": project, "title": title})
		if done {
			f.okOn(as, "tasks.task.complete", tasks.EntityTask, id, map[string]any{})
		}
		return id
	}
	out := func(id, in string) {
		t.Helper()
		r := f.get(tasks.EntityTask, id)
		if got := fmt.Sprint(r["outIn"]); in == "-" && r["outAt"] != nil || in != "-" && (r["outAt"] == nil || got != in) {
			t.Errorf("%v is out since %v in %v, not in %s", r["title"], r["outAt"], r["outIn"], in)
		}
	}
	refused := func(as uint64, typ, target string, args map[string]any) {
		t.Helper()
		if res := f.doAs(user(as), typ, target, args); res.Common.Code < 400 {
			t.Errorf("%s %v was not refused", typ, args)
		}
	}
	login, search, cart := mk(alice, web, "Login fails", true), mk(alice, web, "Search is slow", true), mk(alice, web, "Cart is empty", false)
	till := mk(owner, other, "Till is stuck", true)

	refused(alice, "tasks.task.markOut", cart, map[string]any{}) // not done
	refused(gus, "tasks.task.markOut", login, map[string]any{})
	refused(gus, "tasks.project.markOut", web, map[string]any{})
	refused(alice, "tasks.project.markOut", web, map[string]any{"tasks": []string{login, cart}})
	refused(alice, "tasks.project.markOut", web, map[string]any{"tasks": []string{login, till}})
	refused(alice, "tasks.project.markOut", other, map[string]any{})
	out(login, "-")

	f.okOn(alice, "tasks.task.markOut", tasks.EntityTask, login, map[string]any{"version": " 0.5.3 "})
	out(login, "0.5.3")
	f.okOn(alice, "tasks.project.markOut", tasks.EntityProject, web, map[string]any{"version": "0.5.4"})
	out(login, "0.5.3") // it was out already
	out(search, "0.5.4")
	out(cart, "-")
	out(till, "-")
	refused(alice, "tasks.project.markOut", web, map[string]any{}) // nothing is left

	// Opened again it is out no more, by whoever may open it
	f.okOn(gus, "tasks.task.move", tasks.EntityTask, login, map[string]any{"status": ws["Doing"]})
	out(login, "-")
	f.okOn(alice, "tasks.task.update", tasks.EntityTask, search, map[string]any{"status": ws["To do"]})
	out(search, "-")
	f.okOn(alice, "tasks.task.complete", tasks.EntityTask, login, map[string]any{})
	f.okOn(alice, "tasks.task.complete", tasks.EntityTask, search, map[string]any{})
	out(login, "-")

	f.okOn(alice, "tasks.project.markOut", tasks.EntityProject, web, map[string]any{"tasks": []string{login, search}})
	out(search, "<nil>")
	refused(gus, "tasks.project.markNotOut", web, map[string]any{"tasks": []string{login}})
	f.okOn(alice, "tasks.project.markNotOut", tasks.EntityProject, web, map[string]any{"tasks": []string{search, cart}})
	out(search, "-")
	f.okOn(alice, "tasks.task.markNotOut", tasks.EntityTask, login, map[string]any{})
	out(login, "-")
	refused(alice, "tasks.task.markNotOut", login, map[string]any{})
}
