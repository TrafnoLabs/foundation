package followupsnodes_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	followupsnodes "github.com/SgtFlame/foundation/backend/features/followups/nodes"
)

func run(t *testing.T, id, config string, in cognition.Values) cognition.Values {
	t.Helper()
	reg := extensions.NewRegistry()
	followupsnodes.Contribute(reg)
	var n cognition.NodeType
	for _, one := range cognition.Nodes.All(reg) {
		if one.ID == id {
			n = one
		}
	}
	if n.Run == nil {
		t.Fatalf("no node %s", id)
	}
	x := &cognition.Exec{Node: cognition.Node{ID: "n", Type: id, Config: json.RawMessage(config)}}
	x.Ctx = context.Background()
	out, _, err := n.Run(x, in)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The two nodes, as a plan goes through them: values travel as plain JSON.
func TestNodes(t *testing.T) {
	steps := []any{map[string]any{"id": "a", "kind": "tell", "title": "Hi {{firstName}}", "after": 0.0}, map[string]any{"id": "b", "kind": "wait", "after": 2.0, "unit": "hours"}}
	out := run(t, followupsnodes.StepsID, `{"of":"plan"}`, cognition.Values{"change": map[string]any{"op": "copy", "id": "n", "steps": steps}})
	plan := out["set"].(map[string]any)
	if out["problem"] != "" || len(plan["steps"].([]any)) != 2 {
		t.Fatalf("copied %v", out)
	}
	plan["_id"], plan["status"], plan["owner"] = "7", "active", "1"
	kept := run(t, followupsnodes.KeepID, `{}`, cognition.Values{"plan": plan, "values": map[string]any{"firstName": "Ana"}, "now": "2027-01-06T16:00:00Z"})
	writes := kept["writes"].([]any)
	if kept["changed"] != true || len(writes) != 1 || kept["wake"] != "" {
		t.Fatalf("kept %v", kept)
	}
	if v := writes[0].(map[string]any)["values"].(map[string]any); v["subject"] != "Hi Ana" || v["due"] != "2027-01-06T16:00:00Z" {
		t.Errorf("the follow-up is %v", v)
	}
	for k, v := range kept["set"].(map[string]any) {
		plan[k] = v
	}
	kept = run(t, followupsnodes.KeepID, `{}`, cognition.Values{"plan": plan, "now": "2027-01-06T17:00:00Z",
		"followUps": []any{map[string]any{"_id": "fu-7-1", "_seq": 12.0, "done": true, "at": "2027-01-06T16:30:00Z"}}})
	if kept["wake"] != "2027-01-06T19:00:00Z" || len(kept["writes"].([]any)) != 0 {
		t.Errorf("then kept %v", kept)
	}
	for _, change := range []map[string]any{{"op": "skip", "step": "gone"}, {"op": "add", "set": map[string]any{"kind": "wait", "after": 1.5}}} {
		if out := run(t, followupsnodes.StepsID, `{"of":"plan"}`, cognition.Values{"record": plan, "change": change}); out["problem"] == "" {
			t.Errorf("%v was done", change)
		}
	}
}
