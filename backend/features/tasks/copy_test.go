package tasks_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/tasks"
)

// Forge 30p-3: a project is copied with its statuses, labels, tasks and
// checklists, its dates moved; kept as a template whose tasks are nobody's
// work, and made from a template or from a ready-made one.
func TestProjectsAreCopied(t *testing.T) {
	f := setup(t)
	f.grantApp(alice, "user")
	f.grantApp(gus, "user")
	a, g := strconv.FormatUint(alice, 10), strconv.FormatUint(gus, 10)
	web := f.newProject(owner, "Website relaunch", []string{a}, []string{g})
	eventually(t, "their grants", 10*time.Second, func() bool { return has(alice, "member", web) && has(gus, "guest", web) })
	ws := f.statuses(web)
	made := 0
	id := func() string { made++; return fmt.Sprintf("%d", time.Now().UnixNano()+int64(made)) }
	mk := func(title string, more map[string]any) string {
		i := id()
		args := map[string]any{"project": web, "title": title}
		for k, v := range more {
			args[k] = v
		}
		f.okOn(alice, "tasks.task.create", tasks.EntityTask, i, args)
		return i
	}
	design := mk("Design", map[string]any{"start": "2027-01-29", "due": "2027-02-01", "assignees": []string{a}, "description": "All pages"})
	home := mk("Home page", map[string]any{"parent": design, "due": "2027-02-10", "status": ws["Doing"], "priority": "high"})
	old := mk("Old idea", nil)
	f.okOn(alice, "tasks.task.block", tasks.EntityTask, home, map[string]any{"by": design})
	f.okOn(alice, "tasks.task.block", tasks.EntityTask, home, map[string]any{"by": old})
	f.okOn(alice, "tasks.task.complete", tasks.EntityTask, design, map[string]any{})
	f.okOn(alice, "tasks.project.archiveTasks", tasks.EntityProject, web, map[string]any{"tasks": []string{old}})
	f.okOn(alice, "record.create", tasks.EntityCheck, id(), map[string]any{"entity": tasks.EntityCheck, "values": map[string]any{"project": web, "task": design, "text": "Colours", "done": true}})

	refused := func(as uint64, args map[string]any) {
		t.Helper()
		if res := f.doAs(user(as), "tasks.project.copy", id(), args); res.Common.Code < 400 || strings.Contains(res.Common.Message, "graph failed") || res.Common.Message == "You may not do that here" {
			t.Errorf("%v was not refused: %s", args, res.Common.Message)
		}
	}
	refused(gus, map[string]any{"name": "Mine", "from": web})
	refused(alice, map[string]any{"name": " ", "from": web})
	refused(alice, map[string]any{"name": "Nothing"})
	refused(alice, map[string]any{"name": "Nothing", "from": "77"})
	refused(alice, map[string]any{"name": "Nothing", "starter": "castle"})
	refused(alice, map[string]any{"name": "Later", "from": web, "start": "soon"})

	// byTitle waits for a copy to be whole and gives its tasks
	byTitle := func(project string) map[string]map[string]any {
		t.Helper()
		eventually(t, "the copy", 20*time.Second, func() bool { p := f.get(tasks.EntityProject, project); return p != nil && p["copying"] == nil })
		f.settle()
		out := map[string]map[string]any{}
		for _, r := range f.find(user(owner), tasks.EntityTask, map[string]any{"project": project}) {
			out[fmt.Sprint(r["title"])] = r
		}
		return out
	}
	next := id()
	f.okOn(alice, "tasks.project.copy", tasks.EntityProject, next, map[string]any{"name": "Shop relaunch", "from": web, "start": "2027-03-01", "people": true, "assignees": true})
	got, st := byTitle(next), f.statuses(next)
	d, h := got["Design"], got["Home page"]
	if len(got) != 2 || len(st) != 4 {
		t.Fatalf("copied %v with statuses %v", got, st)
	}
	if d["start"] != "2027-03-01" || d["due"] != "2027-03-04" || d["completedAt"] != nil || d["status"] != st["To do"] || len(d["assignees"].([]any)) != 1 || d["description"] == nil {
		t.Errorf("Design is %v", d)
	}
	if h["parent"] != d["_id"] || fmt.Sprint(h["blockedBy"]) != fmt.Sprint([]any{d["_id"]}) || h["due"] != "2027-03-13" || h["status"] != st["Doing"] || h["priority"] != "high" || h["state"] != "active" {
		t.Errorf("Home page is %v", h)
	}
	if ks := f.find(user(owner), tasks.EntityCheck, map[string]any{"project": next}); len(ks) != 1 || ks[0]["task"] != d["_id"] || ks[0]["done"] == true {
		t.Errorf("its checklist is %v", ks)
	}
	if p := f.get(tasks.EntityProject, next); len(p["members"].([]any)) != 2 || p["guests"] != nil && len(p["guests"].([]any)) != 0 || fmt.Sprint(p["admins"]) != fmt.Sprint([]any{a}) {
		t.Errorf("its people are %v", p)
	}

	// A template, a task added to it, and a project from it: a copy of a copy
	tpl := id()
	f.okOn(alice, "tasks.project.copy", tasks.EntityProject, tpl, map[string]any{"name": "Relaunch", "from": next, "template": true})
	for _, r := range byTitle(tpl) {
		if r["state"] != "template" || r["assignees"] != nil {
			t.Errorf("in the template: %v", r)
		}
	}
	eventually(t, "the grant on the template", 10*time.Second, func() bool { return has(alice, "projectAdmin", tpl) })
	f.okOn(alice, "tasks.task.create", tasks.EntityTask, id(), map[string]any{"project": tpl, "title": "Tell everyone"})
	from := id()
	f.okOn(alice, "tasks.project.copy", tasks.EntityProject, from, map[string]any{"name": "Blog relaunch", "from": tpl})
	got = byTitle(from)
	if len(got) != 3 || got["Tell everyone"]["state"] != "active" || got["Design"]["start"] != "2027-03-01" || got["Home page"]["parent"] != got["Design"]["_id"] {
		t.Errorf("from the template: %v", got)
	}
	if n := len(f.find(user(owner), tasks.EntityTask, map[string]any{"project": tpl, "state": "template"})); n != 3 {
		t.Errorf("the template holds %d tasks", n)
	}

	for starter, title := range map[string]string{"launch": "Launch day", "client": "Client approves the result", "event": "The event", "campaign": "Start the campaign"} {
		ready := id()
		f.okOn(alice, "tasks.project.copy", tasks.EntityProject, ready, map[string]any{"name": "Ready " + starter, "starter": starter, "start": "2027-03-01"})
		got = byTitle(ready)
		if r := got[title]; len(got) < 10 || r["milestone"] != true || r["state"] != "active" || r["status"] != f.statuses(ready)["To do"] {
			t.Errorf("%s: %d tasks, %v", starter, len(got), r)
		}
		if starter == "launch" && got[title]["due"] != "2027-04-05" {
			t.Errorf("launch day is %v", got[title]["due"])
		}
		if n := len(f.find(user(owner), tasks.EntityCheck, map[string]any{"project": ready})); n < 4 {
			t.Errorf("%s has %d checklist items", starter, n)
		}
	}
}
