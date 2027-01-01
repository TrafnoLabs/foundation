package tasks_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/tasks"
)

// A project where only its administrators start tasks: everybody else, an
// agent included, keeps them in its to-do statuses, and does as before with
// what is started (forge 77j).
func TestOnlyAdminsStartTasks(t *testing.T) {
	f := setup(t)
	f.grantApp(alice, "user")
	web := f.newProject(owner, "Website relaunch", []string{fmt.Sprint(alice)}, nil)
	eventually(t, "Alice a member", 10*time.Second, func() bool { return has(alice, "member", web) })

	// Planning and Planned come between To do and Doing, once, whatever else
	// is to do further on
	f.okOn(owner, "record.create", tasks.EntityStatus, "88001", map[string]any{"entity": tasks.EntityStatus, "values": map[string]any{"project": web, "name": "Blocked", "category": "todo"}})
	f.settle()
	f.okOn(owner, "tasks.project.addPlanning", tasks.EntityStatus, web, map[string]any{})
	f.settle()
	ws := f.statuses(web)
	rank := func(name string) string { return fmt.Sprint(f.get(tasks.EntityStatus, ws[name])["rank"]) }
	if r := []string{rank("To do"), rank("Planning"), rank("Planned"), rank("Doing")}; r[0] >= r[1] || r[1] >= r[2] || r[2] >= r[3] {
		t.Errorf("the statuses' places: %v", r)
	}
	if c := f.get(tasks.EntityStatus, ws["Planned"])["category"]; c != "todo" {
		t.Errorf("Planned is %v", c)
	}
	if res := f.doAs(user(owner), "tasks.project.addPlanning", web, map[string]any{}); res.Common.Code < 300 {
		t.Error("Planning and Planned were added twice")
	}
	if res := f.doAs(user(alice), "tasks.project.addPlanning", web, map[string]any{}); res.Common.Code < 300 {
		t.Error("a member added statuses")
	}

	mk := func(title string) string {
		t.Helper()
		f.okOn(owner, "tasks.task.create", tasks.EntityTask, title, map[string]any{"project": web, "title": title})
		return title
	}
	hero, copyT, late := mk("hero"), mk("copy"), mk("late")
	f.okOn(alice, "tasks.task.move", tasks.EntityTask, late, map[string]any{"status": ws["Doing"]}) // not asked for yet
	f.okOn(owner, "record.update", tasks.EntityProject, web, map[string]any{"entity": tasks.EntityProject, "set": map[string]any{"adminsStart": true}})

	bot := f.agent("Helper", "draft")
	f.grantAgent(bot, "projectAdmin", tasks.EntityProject, web)
	for name, as := range map[string]features.ServiceArgs{"a member": user(alice), "an agent, whatever its role": f.asAgent(bot, "")} {
		for what, c := range map[string]struct {
			typ, target string
			args        map[string]any
		}{
			"move":     {"tasks.task.move", hero, map[string]any{"status": ws["Doing"]}},
			"skip":     {"tasks.task.move", hero, map[string]any{"status": ws["Review"]}},
			"update":   {"tasks.task.update", hero, map[string]any{"status": ws["Doing"]}},
			"complete": {"tasks.task.complete", hero, map[string]any{}},
			"many":     {"tasks.project.changeTasks", web, map[string]any{"tasks": []string{hero, late}, "set": map[string]any{"status": ws["Doing"]}}},
			"create":   {"tasks.task.create", "sneak", map[string]any{"project": web, "title": "Sneak", "status": ws["Doing"]}},
			"import":   {"tasks.project.importTasks", web, map[string]any{"batch": "b1", "rows": []map[string]any{{"title": "Sneak", "status": "Doing"}}}},
		} {
			if res := f.doAs(as, c.typ, c.target, c.args); res.Common.Code < 300 || !strings.Contains(fmt.Sprint(res.Problems, res.Common.Message), "only an administrator of the project starts its tasks") {
				t.Errorf("%s, %s: %d %s %v", name, what, res.Common.Code, res.Common.Message, res.Problems)
			}
		}
	}

	// Planning it is anybody's, and so is the rest of a task
	f.okOn(alice, "tasks.task.move", tasks.EntityTask, hero, map[string]any{"status": ws["Planned"]})
	f.okOn(alice, "tasks.task.update", tasks.EntityTask, hero, map[string]any{"title": "Hero image", "status": ws["Planning"]})
	f.okOn(alice, "tasks.task.create", tasks.EntityTask, "idea", map[string]any{"project": web, "title": "Idea"})
	f.okOn(alice, "tasks.project.importTasks", tasks.EntityTask, web, map[string]any{"batch": "b2", "rows": []map[string]any{{"title": "Row", "status": "Planned"}, {"title": "Bare"}}})
	// What is started goes on as before, back to planning too
	f.okOn(alice, "tasks.task.move", tasks.EntityTask, late, map[string]any{"status": ws["Review"]})
	f.okOn(alice, "tasks.task.complete", tasks.EntityTask, late, map[string]any{})
	f.okOn(alice, "tasks.task.move", tasks.EntityTask, late, map[string]any{"status": ws["Planned"]})
	// An administrator starts it, and a member finishes it
	f.okOn(owner, "tasks.task.move", tasks.EntityTask, hero, map[string]any{"status": ws["Doing"]})
	f.okOn(alice, "tasks.task.complete", tasks.EntityTask, hero, map[string]any{})
	f.okOn(owner, "tasks.task.complete", tasks.EntityTask, copyT, map[string]any{})

	// A copy of the project keeps the rule
	f.okOn(owner, "tasks.project.copy", tasks.EntityProject, "again", map[string]any{"name": "Again", "from": web})
	if p := f.get(tasks.EntityProject, "again"); p["adminsStart"] != true {
		t.Errorf("the copy: %v", p)
	}
}
