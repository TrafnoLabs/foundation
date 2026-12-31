package workflows

import (
	"testing"
	"time"
)

// A run's canvas says how each step went and how many items took each line,
// while it runs and at its end.
func TestRunCanvas(t *testing.T) {
	s := flowOf(map[string]Node{
		"if":   {Action: StepIf, Params: map[string]any{"condition": "{{ $json.n > 1 }}"}},
		"loop": {Action: StepLoop, Params: map[string]any{"size": 1.0}},
		"wait": {Action: StepDelay, Params: map[string]any{"minutes": 5.0}},
		"each": {}, "end": {}, "small": {},
	}, "t>if if.0>loop if.1>small loop.0>each loop.1>wait wait>end")
	item := func(n float64) any { return map[string]any{"n": n} }
	f, held := StartFlow("r-start", "t"), []Hold{}
	todo := []Next{{ID: "r-start", Node: "t", Items: []any{item(1), item(2), item(3), item(4)}}}
	draw := func(status string) (map[string]RunNode, map[string]int) {
		c := RunCanvasOf(map[string]any{"snapshot": s, "flow": f, "status": status}, []any{map[string]any{"_id": "small", "x": 7.0, "y": 9.0, "placed": true}, map[string]any{"_id": "gone", "x": 1.0, "y": 1.0, "placed": true}})
		nodes, lines := map[string]RunNode{}, map[string]int{}
		for _, n := range c.Nodes {
			nodes[n.ID] = n
		}
		for _, e := range c.Edges {
			lines[e.ID] = e.Items
		}
		if !c.Known {
			t.Error("the run is not known")
		}
		return nodes, lines
	}
	if n, _ := draw("running"); n["t"].Status != "running" || n["if"].Status != "" {
		t.Errorf("as it starts: %+v", n)
	}
	seen := map[string]bool{}
	for len(todo) > 0 {
		n := todo[0]
		todo = todo[1:]
		node, _ := s.Find(n.Node)
		in := [][]any{n.Items}
		if len(n.Refs) > 0 {
			in, _ = ReadHeld(n.Refs, held)
		}
		at, _ := draw("running")
		if n.Node == "each" {
			seen[at["loop"].Says] = true
		}
		if n.Node == "end" && (at["end"].Status != "waiting" || at["wait"].Status != "succeeded") {
			t.Errorf("after a delay: %+v", at["end"])
		}
		o := RunStep(node, in[0], in, Context{})
		r := SettleStep(s, "r", f, n.ID, n.Node, o.Outputs, o.DelayMinutes, time.Unix(0, 0))
		f, held, todo = r.Flow, append(held, r.Holds...), append(todo, r.Next...)
	}
	n, lines := draw("succeeded")
	for _, id := range []string{"t", "if", "loop", "each", "wait", "end", "small"} {
		if n[id].Status != "succeeded" || n[id].Step == "" {
			t.Errorf("%s ended %+v", id, n[id])
		}
	}
	if n["each"].Says != "Done, ran 3 times" || !seen["Round 1 of 3"] || !seen["Round 3 of 3"] {
		t.Errorf("rounds: %q, %v", n["each"].Says, seen)
	}
	if n["small"].Place != (Place{X: 7, Y: 9}) {
		t.Errorf("small stands at %+v", n["small"].Place)
	}
	for id, want := range map[string]int{"t-0-if": 4, "if-0-loop": 3, "if-1-small": 1, "loop-0-each": 3, "loop-1-wait": 3, "wait-0-end": 3} {
		if lines[id] != want {
			t.Errorf("%s took %d items, not %d", id, lines[id], want)
		}
	}

	// a run that fails while another branch is under way
	f = StartFlow("r-start", "t")
	f = SettleStep(s, "r", f, "r-start", "t", [][]any{{item(1), item(2)}}, 0, time.Unix(0, 0)).Flow
	for id := range f.Live {
		r := SettleStep(s, "r", f, id, "if", [][]any{{item(2)}, {item(1)}}, 0, time.Unix(0, 0))
		f = r.Flow
	}
	for id, x := range f.Live {
		if x.Node == "small" {
			f = FailStep(f, id, "small")
		}
	}
	if n, _ := draw("failed"); n["small"].Status != "failed" || n["loop"].Status != "stopped" || n["end"].Status != "" {
		t.Errorf("failed: %+v", n)
	}
	// a run of before runs counted
	f.Tally, f.Last = nil, map[string]string{"t": "r-start"}
	if RunCanvasOf(map[string]any{"snapshot": s, "flow": f}, nil).Known || RunCanvasOf(map[string]any{}, nil).Known {
		t.Error("an old run says it is known")
	}
}

func TestKeepSample(t *testing.T) {
	nodes := []any{map[string]any{"_id": "a", "name": "A", "kind": "step", "action": StepNoop, "sample": []any{[]any{1.0}}}}
	e := PlanEdit("w", nodes, nil, Change{Kind: "sample", Node: "a", Items: []any{[]any{2.0}}})
	if e.Problem != "" || len(e.Do.SetSteps) != 1 || e.Label != "Kept as the sample of A" || e.Undo.SetSteps[0].Values["sample"] == nil {
		t.Errorf("%+v", e)
	}
	if e := PlanEdit("w", nodes, nil, Change{Kind: "sample", Node: "gone", Items: []any{1.0}}); e.Problem == "" {
		t.Error("a sample of a step that is gone")
	}
}
