package tasks_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/tasks"
	"github.com/SgtFlame/foundation/backend/features/tasks/tracker"
	"github.com/SgtFlame/foundation/backend/features/tasks/tracker/jira"
	"github.com/SgtFlame/foundation/backend/features/tasks/tracker/jira/jirasim"
	"github.com/SgtFlame/foundation/backend/features/web/connecttest"
)

// Forge 30o: the two-way sync of 30h with a Jira project, the tasks.jira
// type over the Jira simulator. Connecting imports the project's open issues;
// a task moved and renamed in Jira moves and renames ours; a task moved
// and renamed here moves and renames Jira's.
func TestJiraSync(t *testing.T) {
	f := setup(t)
	sim := jirasim.New()
	board, lists := sim.Seed(jirasim.Project{Key: "LCH", Name: "Launch", Statuses: []string{"To do", "Doing", "Done"}, Issues: 20})
	srv := httptest.NewServer(sim)
	connecttest.Local()
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := connections.Serve(ctx, f.srv.Conn(), f.connDeps); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = adapter.Serve(ctx, f.srv.Conn(), adapter.Options{Name: "jira", Types: []connectors.Type{jira.Type()}, Contracts: []connectors.Contract{tracker.Contract()},
			Impls: []adapter.Impl{jira.Impl(jira.Options{Base: srv.URL, Poll: 100 * time.Millisecond})}})
	}()
	go connections.Start(ctx, f.connDeps, func() ([]uint64, error) { return []uint64{features.LocalTenantID}, nil })
	res := f.doAs(user(owner), "connection.create", "", map[string]any{"type": jira.TypeID, "name": "Jira", "owner": "tenant", "settings": map[string]any{"site": srv.URL, "email": jirasim.Email}, "secrets": map[string]any{"apiToken": jirasim.Token}})
	if res.Common.Code >= 300 {
		t.Fatalf("connection.create: %s %+v", res.Common.Message, res.Problems)
	}
	conn := res.Target
	eventually(t, "Jira reached", 10*time.Second, func() bool {
		_, e := f.tracker(conn, tracker.Ref, "check", map[string]any{})
		return e == nil
	})

	web := f.newProject(owner, "Launch", nil, nil)
	f.okOn(owner, "record.update", tasks.EntityProject, web, map[string]any{"entity": tasks.EntityProject, "set": map[string]any{"connection": conn, "board": board}})
	eventually(t, "the import", 30*time.Second, func() bool {
		s, _ := f.get(tasks.EntityProject, web)["sync"].(map[string]any)
		return s != nil && s["state"] == "ok"
	})
	all := f.find(user(owner), tasks.EntityTask, map[string]any{"project": web})
	if open := len(sim.Issues(board)); len(all) != open || open < 10 {
		t.Fatalf("%d tasks for %d open issues", len(all), open)
	}
	status := map[string]string{} // list id → status id
	for _, s := range f.find(user(owner), tasks.EntityStatus, map[string]any{"project": web}) {
		if l := str(s["outsideList"]); l != "" {
			status[l] = fmt.Sprint(s["_id"])
		}
	}
	if len(status) != 3 {
		t.Fatalf("mapped lists %v", status)
	}

	// Moved and renamed in Jira
	card := sim.Issues(board)[0]
	tk := ""
	for _, x := range all {
		if x["outsideId"] == card.ID {
			tk = fmt.Sprint(x["_id"])
		}
	}
	sim.Change(card.ID, map[string]any{"status": lists[1], "summary": "Renamed in Jira"})
	eventually(t, "Jira's change on the task", 20*time.Second, func() bool {
		x := f.get(tasks.EntityTask, tk)
		return x["title"] == "Renamed in Jira" && x["status"] == status[lists[1]]
	})

	// Moved and renamed here
	f.okOn(owner, "record.update", tasks.EntityTask, tk, map[string]any{"entity": tasks.EntityTask, "set": map[string]any{"title": "Renamed here"}})
	f.okOn(owner, "tasks.task.move", tasks.EntityTask, tk, map[string]any{"status": status[lists[0]]})
	eventually(t, "our change on the task", 20*time.Second, func() bool {
		for _, c := range sim.Issues(board) {
			if c.ID == card.ID {
				return c.Summary == "Renamed here" && c.Status == lists[0]
			}
		}
		return false
	})
	time.Sleep(time.Second)
	if x := f.get(tasks.EntityTask, tk); x["title"] != "Renamed here" || x["status"] != status[lists[0]] {
		t.Errorf("the task after the echo: %v in %v", x["title"], x["status"])
	}
}
