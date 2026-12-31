package tasks_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/tasks"
)

// Forge 30p-4: a spreadsheet's rows become tasks: their statuses and labels
// by name, made when missing by who may, nothing twice, and nobody told of
// each task they are given.
func TestTasksAreImported(t *testing.T) {
	f := setup(t)
	a, g := strconv.FormatUint(alice, 10), strconv.FormatUint(gus, 10)
	web := f.newProject(owner, "Website relaunch", []string{a}, []string{g})
	eventually(t, "their grants", 10*time.Second, func() bool { return has(alice, "member", web) && has(gus, "guest", web) })
	rows := []map[string]any{
		{"title": "Home page", "description": "First line\nSecond", "status": "Working on it", "assignees": []string{a}, "start": "2027-01-05", "due": "2027-01-09", "priority": "High", "labels": []string{"This week"}},
		{"title": "Logo", "status": "done", "labels": []string{"This week", "Design"}},
		{"title": "Later"},
	}
	refused := func(as uint64, args map[string]any) {
		t.Helper()
		if res := f.doAs(user(as), "tasks.project.importTasks", web, args); res.Common.Code < 400 || strings.Contains(res.Common.Message, "graph failed") {
			t.Errorf("%v was not refused: %s", args, res.Common.Message)
		}
	}
	refused(gus, map[string]any{"batch": "b0", "rows": rows})
	refused(owner, map[string]any{"rows": rows})
	refused(owner, map[string]any{"batch": "b0", "rows": []any{}})
	refused(owner, map[string]any{"batch": "b0", "rows": []any{map[string]any{"title": " "}}})
	refused(owner, map[string]any{"batch": "b0", "rows": []any{map[string]any{"title": "A", "due": "9 Jan"}}})
	refused(owner, map[string]any{"batch": "b0", "rows": []any{map[string]any{"title": "A", "priority": "huge"}}})

	for range 2 {
		f.okOn(owner, "tasks.project.importTasks", tasks.EntityProject, web, map[string]any{"batch": "b1", "rows": rows})
	}
	st := f.statuses(web)
	home, logo, later := f.get(tasks.EntityTask, "b1-1"), f.get(tasks.EntityTask, "b1-2"), f.get(tasks.EntityTask, "b1-3")
	if len(st) != 5 || home["status"] != st["Working on it"] || logo["status"] != st["Done"] || logo["completedAt"] == nil || later["status"] != st["To do"] {
		t.Fatalf("statuses %v: %v, %v, %v", st, home, logo, later)
	}
	if home["due"] != "2027-01-09" || home["start"] != "2027-01-05" || home["priority"] != "high" || home["description"] == nil || len(logo["labels"].([]any)) != 2 || fmt.Sprint(home["rank"]) >= fmt.Sprint(logo["rank"]) {
		t.Errorf("%v and %v", home, logo)
	}
	if n := len(f.find(user(owner), tasks.EntityLabel, map[string]any{"project": web})); n != 2 {
		t.Errorf("%d labels", n)
	}

	// A member brings no statuses along
	f.okOn(alice, "tasks.project.importTasks", tasks.EntityProject, web, map[string]any{"batch": "b2", "rows": []any{map[string]any{"title": "Mine", "status": "Stuck", "labels": []string{"design"}}}})
	if r := f.get(tasks.EntityTask, "b2-1"); r["status"] != st["To do"] || len(f.statuses(web)) != 5 || len(r["labels"].([]any)) != 1 {
		t.Errorf("a member's is %v", r)
	}
}
