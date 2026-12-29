package jobs_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
)

// A job knows the workspace its person was in when they started it (forge
// 16e-3): one a command enqueued, one a graph did, what that enqueues in
// turn, and each when it is tried again by another process.
func TestJobsKeepTheirWorkspace(t *testing.T) {
	f := setup(t, fast)
	f.memos()
	f.publishGraph("last", action("last", nil))
	f.publishGraph("first", map[string]any{"name": "First", "kind": livenodes.KindAction,
		"nodes": []any{
			node("event", "event.call", nil),
			node("hit", "test.hit", map[string]any{"name": "first"}),
			node("next", "jobs.enqueue", map[string]any{"graph": "last"}),
			node("msg", "data.expression", map[string]any{"expr": `"busy"`, "type": "string"}),
			node("fail", "jobs.fail", map[string]any{"retryable": true}),
		},
		"edges": edges("event.then -> hit.then", "hit.then -> next.then", "next.then -> fail.then", "msg.value -> fail.message"),
	})
	spring := features.WorkspaceRef{UserID: features.LocalUserID, ID: "spring"}
	in := args()
	in.Meta.Workspace = spring
	if _, err := f.runner.Enqueue(in, jobs.Request{ID: "chain", Graph: "first"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"reject": false})
	if res := f.bus.Execute(bus.Request{ServiceArgs: in, ID: "made", Type: "memo.make", Target: "m1", Args: raw}); res.Common.Code >= 300 {
		t.Fatalf("%s %+v", res.Common.Message, res.Problems)
	}
	f.enqueue(jobs.Request{ID: "nowhere", Graph: "last"})
	f.start("a", time.Second)
	f.start("b", time.Second)
	f.until("chain", "dead", 15*time.Second, status(jobs.StatusDead))
	for name, n := range map[string]int{"first": 3, "last": 4, "after": 1} {
		for _, h := range f.hits.wait(t, name, n, 10*time.Second) {
			want := spring
			if h.Job == "nowhere" {
				want = features.WorkspaceRef{}
			}
			if h.Workspace != want {
				t.Errorf("%s, attempt %d of %s, ran in %+v", h.Name, h.Attempt, h.Job, h.Workspace)
			}
		}
	}
}
