package workflows

import (
	"fmt"
	"math"
	"testing"
)

func rec(id string, kv ...any) map[string]any {
	m := map[string]any{"_id": id, "workflow": "w"}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func line(id, from string, output int, to string) map[string]any {
	return rec(id, "from", from, "output", float64(output), "to", to)
}

func branchy() (nodes, conns []any) {
	nodes = []any{
		rec("t", "name", "Start", "kind", "trigger", "action", TriggerManual),
		rec("if", "name", "Big?", "action", StepIf),
		rec("a", "name", "A", "action", StepSet, "params", map[string]any{"fields": map[string]any{"x": 1.0}}),
		rec("b", "name", "B", "action", StepSet),
		rec("m", "name", "Together", "action", StepMerge),
	}
	conns = []any{line("c1", "t", 0, "if"), line("c2", "if", 0, "a"), line("c3", "if", 1, "b"), line("c4", "a", 0, "m"), line("c5", "b", 0, "m")}
	return nodes, conns
}

// apply writes an edit to a copy of the records.
func apply(t *testing.T, nodes, conns []any, w Writes) ([]any, []any) {
	t.Helper()
	d := newDraft("w", nodes, conns)
	if p := d.write(w); p != "" {
		t.Fatalf("%s: %+v", p, w)
	}
	list := func(at map[string]map[string]any) (out []any) {
		for _, id := range sortedKeys(at) {
			m := map[string]any{"_id": id}
			for k, v := range at[id] {
				m[k] = v
			}
			out = append(out, m)
		}
		return out
	}
	return list(d.steps), list(d.lines)
}

func shape(nodes, conns []any) map[string]bool {
	out := map[string]bool{}
	for _, v := range nodes {
		m := v.(map[string]any)
		out[fmt.Sprintf("%s %v %v %v", recordID(m), m["name"], m["action"], m["params"])] = true
	}
	for _, v := range conns {
		m := v.(map[string]any)
		out[fmt.Sprintf("%s: %v.%d to %v", recordID(m), m["from"], outputNo(m), m["to"])] = true
	}
	return out
}

func TestCanvasOf(t *testing.T) {
	nodes, conns := branchy()
	c := CanvasOf(nodes, conns)
	at := map[string]CanvasNode{}
	for _, n := range c.Nodes {
		at[n.ID] = n
	}
	if at["t"].In || !at["if"].In || at["if"].Icon != "call_split" || len(at["if"].Outs) != 2 {
		t.Errorf("the steps: %+v", at)
	}
	if !(at["t"].Place.X < at["if"].Place.X && at["if"].Place.X < at["a"].Place.X && at["a"].Place.X < at["m"].Place.X) || at["a"].Place.Y >= at["b"].Place.Y {
		t.Errorf("the places: %+v", at)
	}
	for _, e := range c.Edges {
		if want := map[string]int{"c4": 1, "c5": 2}[e.ID]; e.Input != want {
			t.Errorf("%s is the Merge's branch %d, want %d", e.ID, e.Input, want)
		}
	}
	// one that is put somewhere stays, and nothing is drawn over it
	nodes[2] = rec("a", "name", "A", "action", StepSet, "placed", true, "x", at["b"].Place.X, "y", at["b"].Place.Y)
	c = CanvasOf(nodes, conns)
	for i, n := range c.Nodes {
		if n.ID == "a" && n.Place != at["b"].Place {
			t.Errorf("a moved to %+v", n.Place)
		}
		for _, o := range c.Nodes[:i] {
			if math.Abs(n.Place.X-o.Place.X) < 200 && math.Abs(n.Place.Y-o.Place.Y) < 100 {
				t.Errorf("%s is over %s", n.ID, o.ID)
			}
		}
	}
	// a line whose way out is gone keeps an end to be drawn from
	c = CanvasOf(nodes, append(conns, line("c6", "if", 7, "m")))
	for _, n := range c.Nodes {
		if n.ID == "if" && (len(n.Outs) != 3 || len(n.Problems) != 1) {
			t.Errorf("the lost way out: %+v", n)
		}
	}
}

func TestPlanEditTakesBack(t *testing.T) {
	withSwitch := func() ([]any, []any) {
		nodes, conns := branchy()
		nodes[1] = rec("if", "name", "Kind", "action", StepSwitch, "params", map[string]any{"value": "{{ $json.k }}", "cases": []any{"quote", "help"}})
		conns[1], conns[2] = line("c2", "if", 1, "a"), line("c3", "if", 2, "b")
		return nodes, conns
	}
	for name, x := range map[string]struct {
		of     func() ([]any, []any)
		change Change
		nodes  int
		conns  int
	}{
		"move":           {branchy, Change{Kind: "move", Moves: []Move{{ID: "a", Place: Place{X: 5, Y: 6}}}}, 5, 5},
		"a step":         {branchy, Change{Kind: "remove", Nodes: []string{"a"}}, 4, 4},
		"two in a row":   {branchy, Change{Kind: "remove", Nodes: []string{"if", "a"}, Edges: []string{"c1", "c2", "c3", "c4"}}, 3, 2},
		"the lines":      {branchy, Change{Kind: "remove", Edges: []string{"c4", "c5"}}, 5, 3},
		"one in a line":  {branchy, Change{Kind: "insert", From: "a", Before: "m", Action: StepFilter, Name: "A"}, 6, 6},
		"one beside":     {branchy, Change{Kind: "insert", From: "if", Beside: true, Action: StepNoop, Place: &Place{X: 1, Y: 2}}, 6, 6},
		"a loop":         {branchy, Change{Kind: "insert", From: "t", Action: StepLoop, Name: "Each"}, 6, 6},
		"a line":         {branchy, Change{Kind: "connect", From: "t", To: "b"}, 5, 6},
		"a case gone":    {withSwitch, Change{Kind: "case", Do: "remove", Node: "if", Out: 1}, 5, 4},
		"a case changed": {withSwitch, Change{Kind: "case", Do: "set", Node: "if", Out: 2, Is: "other"}, 5, 5},
		"a case more":    {withSwitch, Change{Kind: "case", Do: "add", Node: "if"}, 5, 5},
	} {
		t.Run(name, func(t *testing.T) {
			nodes, conns := x.of()
			before := shape(nodes, conns)
			x.change.ID = "new"
			e := PlanEdit("w", nodes, conns, x.change)
			if e.Problem != "" || e.Label == "" {
				t.Fatalf("%+v", e)
			}
			n2, c2 := apply(t, nodes, conns, e.Do)
			if len(n2) != x.nodes || len(c2) != x.conns {
				t.Fatalf("%d steps and %d connections after: %v", len(n2), len(c2), shape(n2, c2))
			}
			n3, c3 := apply(t, n2, c2, e.Undo)
			after := shape(n3, c3)
			if fmt.Sprint(after) != fmt.Sprint(before) {
				t.Errorf("taken back it is\n%v\nwas\n%v", after, before)
			}
			if len(c3) != len(conns) {
				t.Errorf("%d connections back, want %d", len(c3), len(conns))
			}
		})
	}
	nodes, conns := withSwitch()
	e := PlanEdit("w", nodes, conns, Change{Kind: "case", Do: "remove", Node: "if", Out: 1})
	n2, _ := apply(t, nodes, conns, e.Do)
	s, _ := DraftSnapshot(n2, nil)
	n, _ := s.Find("if")
	if got := CasesOf(n.Params); len(got) != 1 || got[0] != (Case{Out: 2, Is: "help"}) {
		t.Errorf("the case left: %+v", got)
	}
	nodes, conns = branchy()
	for want, c := range map[string]Change{
		"the trigger stays: every workflow has one. Choose another start in its settings instead": {Kind: "remove", Nodes: []string{"t"}},
		"that output already leads there": {Kind: "connect", From: "a", To: "m"},
		"nothing leads into the trigger":  {Kind: "connect", From: "m", To: "t"},
		"that is gone already":            {Kind: "remove", Nodes: []string{"zz"}},
	} {
		if e := PlanEdit("w", nodes, conns, c); e.Problem != want || !e.Do.None() {
			t.Errorf("%+v: %q", c, e.Problem)
		}
	}
	if e := PlanEdit("w", nodes, conns, Change{Kind: "arrange"}); e.Problem != "" || !e.Do.None() {
		t.Errorf("arranging what is in order: %+v", e)
	}
}

// What somebody else did since stands: a change is taken back only while
// the steps it was about are as it left them.
func TestTakeBackAfterOthers(t *testing.T) {
	nodes, conns := branchy()
	added := PlanEdit("w", nodes, conns, Change{Kind: "insert", ID: "n", From: "m", Action: StepNoop, Name: "Last"})
	n2, c2 := apply(t, nodes, conns, added.Do)
	drawn := PlanEdit("w", n2, c2, Change{Kind: "connect", ID: "l", From: "t", To: "n"})
	n3, c3 := apply(t, n2, c2, drawn.Do)
	if e := PlanEdit("w", n3, c3, Change{Kind: "back", Undo: added.Undo}); e.Problem == "" {
		t.Error("a step somebody has since led a line to was taken out from under it")
	}
	moved := PlanEdit("w", nodes, conns, Change{Kind: "move", Moves: []Move{{ID: "a"}}})
	n4, c4 := apply(t, n3, c3, moved.Do)
	e := PlanEdit("w", n4, c4, Change{Kind: "back", Undo: moved.Undo})
	if n5, c5 := apply(t, n4, c4, e.Do); e.Problem != "" || fmt.Sprint(shape(n5, c5)) != fmt.Sprint(shape(n3, c3)) {
		t.Errorf("moving it back: %+v", e)
	}
}
