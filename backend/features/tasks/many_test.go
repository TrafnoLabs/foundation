package tasks_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/tasks"
)

// Forge 30p-5: many tasks are changed at once, going to a status as one that
// is moved there does.
func TestManyTasksChange(t *testing.T) {
	f := setup(t)
	web := f.newProject(owner, "Website relaunch", []string{strconv.FormatUint(alice, 10)}, []string{strconv.FormatUint(gus, 10)})
	other := f.newProject(owner, "Shop", nil, nil)
	eventually(t, "their grants", 10*time.Second, func() bool { return has(alice, "member", web) && has(gus, "guest", web) })
	ws := f.statuses(web)
	ids := []string{}
	for i := range 3 {
		id := fmt.Sprintf("%d", time.Now().UnixNano())
		f.okOn(alice, "tasks.task.create", tasks.EntityTask, id, map[string]any{"project": web, "title": fmt.Sprintf("Task %d", i), "due": "2027-02-01"})
		ids = append(ids, id)
	}
	refused := func(as uint64, set map[string]any, which ...string) {
		t.Helper()
		if res := f.doAs(user(as), "tasks.project.changeTasks", web, map[string]any{"tasks": which, "set": set}); res.Common.Code < 400 || strings.Contains(res.Common.Message, "graph failed") {
			t.Errorf("%v was not refused: %s", set, res.Common.Message)
		}
	}
	refused(gus, map[string]any{"priority": "high"}, ids...)
	refused(alice, map[string]any{}, ids...)
	refused(alice, map[string]any{"title": "No"}, ids...)
	refused(alice, map[string]any{"priority": "huge"}, ids...)
	refused(alice, map[string]any{"due": "tomorrow"}, ids...)
	refused(alice, map[string]any{"status": f.statuses(other)["Done"]}, ids...)
	refused(alice, map[string]any{"status": "77"}, ids...)

	f.okOn(alice, "tasks.project.changeTasks", tasks.EntityProject, web, map[string]any{"tasks": ids[:2], "set": map[string]any{
		"status": ws["Done"], "due": nil, "priority": "high", "assignees": []string{strconv.FormatUint(alice, 10)}}})
	a, b, c := f.get(tasks.EntityTask, ids[0]), f.get(tasks.EntityTask, ids[1]), f.get(tasks.EntityTask, ids[2])
	for _, r := range []map[string]any{a, b} {
		if r["status"] != ws["Done"] || r["completedAt"] == nil || r["due"] != nil || r["priority"] != "high" || len(r["assignees"].([]any)) != 1 {
			t.Errorf("changed to %v", r)
		}
	}
	if fmt.Sprint(a["rank"]) >= fmt.Sprint(b["rank"]) || c["due"] != "2027-02-01" || c["status"] != ws["To do"] {
		t.Errorf("ranks %v and %v, and the one not chosen is %v", a["rank"], b["rank"], c)
	}
	f.okOn(alice, "tasks.project.changeTasks", tasks.EntityProject, web, map[string]any{"tasks": ids, "set": map[string]any{"status": ws["Doing"]}})
	if r := f.get(tasks.EntityTask, ids[0]); r["completedAt"] != nil || r["status"] != ws["Doing"] {
		t.Errorf("opened again: %v", r)
	}
}
