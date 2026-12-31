package workflows

import (
	"strings"
	"testing"
	"time"
)

func TestCallsAndAnswer(t *testing.T) {
	item := func(n float64) map[string]any { return map[string]any{"n": n} }
	node := Node{ID: "call", Name: "Ask", Kind: "step", Action: StepCall, Params: map[string]any{"workflow": "9", "data": map[string]any{"m": "{{ $json.n * 2 }}"}}}
	runs, wait, _, failed := CallsOf("r-1", Prepare(node, []any{item(1), item(2)}, Context{}))
	if failed != "" || !wait || len(runs) != 2 || runs[1].Trigger.(map[string]any)["m"] != 4.0 || runs[0].ID == runs[1].ID || runs[0].Of != 2 {
		t.Fatalf("%+v %v %q", runs, wait, failed)
	}
	node.Params = map[string]any{"workflow": "9", "noWait": true}
	runs, wait, out, _ := CallsOf("r-1", Prepare(node, []any{item(1)}, Context{}))
	if wait || runs[0].Trigger.(map[string]any)["n"] != 1.0 || out[0][0].(map[string]any)["run"] != runs[0].ID {
		t.Errorf("%+v %v", runs, out)
	}
	if _, _, _, failed := CallsOf("r-1", make([]Call, MaxCalls+1)); !strings.Contains(failed, "Loop over items") {
		t.Errorf("too many: %q", failed)
	}

	run := map[string]any{"status": "running", "flow": Flow{Live: map[string]Token{"r-1": {Node: "call"}}}, "snapshot": Snapshot{Nodes: []Node{node}}}
	one := map[string]any{"_id": "a", "status": "succeeded", "callerNo": 1.0, "callerOf": 2.0, "callerItem": item(2), "startedAt": "2"}
	two := map[string]any{"_id": "b", "status": "running", "callerNo": 0.0, "callerOf": 2.0, "callerItem": item(1), "startedAt": "1", "label": "Other · today"}
	held := []any{
		map[string]any{"execution": "a", "key": "result", "order": 1.0, "items": []any{"last"}},
		map[string]any{"execution": "b", "key": "result", "order": 5.0, "items": []any{"second"}},
		map[string]any{"execution": "b", "key": "result", "order": 2.0, "items": []any{"first"}},
		map[string]any{"execution": "b", "key": "else", "order": 1.0, "items": []any{"not this"}}}
	if Answer(run, "r-1", []any{one, two}, held).Ready || Answer(run, "r-1", []any{one}, held).Ready {
		t.Error("answered before all ended")
	}
	two["status"] = "succeeded"
	a := Answer(run, "r-1", []any{one, two}, held)
	if got := a.Step["output"].([]any)[0].([]any); !a.Ready || len(got) != 3 || got[0] != "first" || got[2] != "last" || a.Step["startedAt"] != "1" {
		t.Errorf("%+v", a)
	}
	two["status"], two["error"] = "failed", "no such thing"
	if a := Answer(run, "r-1", []any{one, two}, held); a.Step["error"] != "Ask: Other failed: no such thing" || len(a.Step["output"].([]any)) != 0 {
		t.Errorf("%+v", a)
	}
	if Answer(run, "r-2", []any{one, two}, held).Ready {
		t.Error("answered a step that does not wait")
	}
}

// What a run gives is what its last steps gave, a loop's rounds too.
func TestResultHeld(t *testing.T) {
	s := flowOf(map[string]Node{"loop": {Action: StepLoop}, "say": {}, "side": {}}, "t>loop loop.0>say t>side")
	f := StartFlow("r-start", "t")
	f.Result = true
	held, todo := []Hold{}, []Next{{ID: "r-start", Node: "t", Items: []any{1.0, 2.0}}}
	for len(todo) > 0 {
		n := todo[0]
		todo = todo[1:]
		in := n.Items
		if len(n.Refs) > 0 {
			lists, _ := ReadHeld(n.Refs, held)
			in = lists[0]
		}
		r := SettleStep(s, "r", f, n.ID, n.Node, [][]any{in}, 0, time.Unix(0, 0))
		f, held, todo = r.Flow, append(held, r.Holds...), append(todo, r.Next...)
	}
	got := 0
	for _, h := range held {
		if h.Key == HeldResult {
			got += len(h.Items)
		}
	}
	if got != 4 {
		t.Errorf("%d items given, not 4: %+v", got, held)
	}
}
