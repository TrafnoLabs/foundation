package workflows

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"
)

// flowOf writes a workflow as "from[.output]>to" edges over steps named by
// their id, whose action and parameters are given; the trigger is t.
func flowOf(steps map[string]Node, edges string) Snapshot {
	s := Snapshot{Nodes: []Node{{ID: "t", Name: "t", Kind: "trigger", Action: TriggerManual}}}
	for _, id := range sortedKeys(steps) {
		n := steps[id]
		n.ID, n.Name, n.Kind = id, id, "step"
		if n.Action == "" {
			n.Action = StepNoop
		}
		s.Nodes = append(s.Nodes, n)
	}
	for _, e := range strings.Fields(edges) {
		from, to, _ := strings.Cut(e, ">")
		c := Connection{From: from, To: to}
		if f, o, ok := strings.Cut(from, "."); ok {
			c.From = f
			fmt.Sscan(o, &c.Output)
		}
		s.Connections = append(s.Connections, c)
	}
	return s
}

type ran struct {
	node  string
	items []any
	delay float64
}

// play runs a workflow to its end, its open steps settling in an order
// that changes with seed, and gives each step as it ran.
func play(t *testing.T, s Snapshot, items []any, seed int64) []ran {
	t.Helper()
	r := rand.New(rand.NewSource(seed))
	f := StartFlow("r-start", "t")
	todo, held, out := []Next{{ID: "r-start", Node: "t", Items: items}}, []Hold{}, []ran{}
	seen := map[string]bool{}
	for len(todo) > 0 {
		if len(out) > 5000 {
			t.Fatal("the run does not end")
		}
		i := r.Intn(len(todo))
		n := todo[i]
		todo = slices.Delete(todo, i, i+1)
		if seen[n.ID] {
			t.Fatalf("%s runs twice as %s", n.Node, n.ID)
		}
		seen[n.ID] = true
		node, _ := s.Find(n.Node)
		inputs := [][]any{n.Items}
		if len(n.Refs) > 0 {
			var ok bool
			if inputs, ok = ReadHeld(n.Refs, held); !ok {
				t.Fatalf("%s: not all it refers to is held: %+v", n.Node, n.Refs)
			}
		}
		got := slices.Concat(inputs...)
		o := RunStep(node, got, inputs, Context{})
		if o.Failed != "" {
			t.Fatalf("%s failed: %s", n.Node, o.Failed)
		}
		out = append(out, ran{n.Node, got, n.DelayMinutes})
		// the flow is a record's field: it goes through JSON each time
		raw, _ := json.Marshal(f)
		f = Flow{}
		_ = json.Unmarshal(raw, &f)
		res := SettleStep(s, "r", f, n.ID, n.Node, o.Outputs, o.DelayMinutes, time.Unix(0, 0))
		f, todo, held = res.Flow, append(todo, res.Next...), append(held, res.Holds...)
		if res.Open != len(todo) {
			t.Fatalf("open is %d with %d to do", res.Open, len(todo))
		}
	}
	if len(f.Waits)+len(f.Loops)+len(f.Live) > 0 {
		t.Fatalf("the run ended with %+v", f)
	}
	return out
}

func times(rs []ran, node string) (out []ran) {
	for _, r := range rs {
		if r.node == node {
			out = append(out, r)
		}
	}
	return out
}

func nums(items []any) string {
	out := []string{}
	for _, i := range items {
		out = append(out, text(i.(map[string]any)["n"]))
	}
	return strings.Join(out, " ")
}

func numbered(n int) []any {
	out := []any{}
	for i := range n {
		out = append(out, map[string]any{"n": float64(i + 1)})
	}
	return out
}

func p(kv ...any) map[string]any {
	m := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func each(t *testing.T, f func(t *testing.T, seed int64)) {
	for seed := range int64(40) {
		f(t, seed)
	}
}

func TestMergeWaitsForItsBranches(t *testing.T) {
	big := Node{Action: StepIf, Params: p("condition", "{{ $json.n > 2 }}")}
	s := flowOf(map[string]Node{"if": big, "a": {}, "b": {}, "b2": {}, "m": {Action: StepMerge}, "z": {}},
		"t>if if.0>a if.1>b b>b2 a>m b2>m m>z")
	each(t, func(t *testing.T, seed int64) {
		m := times(play(t, s, numbered(4), seed), "m")
		if len(m) != 1 || nums(m[0].items) != "3 4 1 2" {
			t.Fatalf("seed %d: the merge ran %+v", seed, m)
		}
		// a branch nothing went along is not waited for
		if m = times(play(t, s, numbered(1), seed), "z"); len(m) != 1 || nums(m[0].items) != "1" {
			t.Fatalf("seed %d: one branch: %+v", seed, m)
		}
	})
	// an item beside the branch that skips a step, and a merge after a merge
	s = flowOf(map[string]Node{"look": {Action: StepSet, Params: p("fields", p("seen", true))}, "m": {Action: StepMerge, Params: p("mode", "position")}, "side": {}, "m2": {Action: StepMerge}},
		"t>look t>m look>m t>side side>m2 m>m2")
	each(t, func(t *testing.T, seed int64) {
		rs := play(t, s, numbered(2), seed)
		if m := times(rs, "m2"); len(m) != 1 || len(m[0].items) != 4 {
			t.Fatalf("seed %d: the second merge: %+v", seed, m)
		}
	})
}

func TestLoopGoesRound(t *testing.T) {
	s := flowOf(map[string]Node{"loop": {Action: StepLoop, Params: p("size", 2.0)}, "a": {Action: StepSet, Params: p("fields", p("n", "{{ $json.n * 10 }}"))}, "z": {}},
		"t>loop loop.0>a loop.1>z")
	each(t, func(t *testing.T, seed int64) {
		rs := play(t, s, numbered(5), seed)
		a, z := times(rs, "a"), times(rs, "z")
		if len(a) != 3 || nums(a[0].items) != "1 2" || nums(a[1].items) != "3 4" || nums(a[2].items) != "5" {
			t.Fatalf("the rounds: %+v", a)
		}
		if len(z) != 1 || nums(z[0].items) != "10 20 30 40 50" {
			t.Fatalf("afterwards: %+v", z)
		}
	})
	// branches that meet within a round, a filter that ends some, a loop in the loop
	inner := map[string]Node{"loop": {Action: StepLoop}, "if": {Action: StepIf, Params: p("condition", "{{ int($json.n) % 2 == 0 }}")},
		"a": {}, "b": {Action: StepFilter, Params: p("keep", "{{ $json.n > 1 }}")}, "m": {Action: StepMerge},
		"split": {Action: StepSplit, Params: p("list", "{{ [$json.n, $json.n + 0.5] }}", "as", "n")}, "in": {Action: StepLoop}, "c": {}, "z": {}}
	s = flowOf(inner, "t>loop loop.0>if if.0>a if.1>b a>m b>m m>split split>in in.0>c loop.1>z")
	each(t, func(t *testing.T, seed int64) {
		rs := play(t, s, numbered(4), seed)
		if m := times(rs, "m"); len(m) != 3 || nums(m[0].items) != "2" || nums(m[2].items) != "4" {
			t.Fatalf("the merges: %+v", m)
		}
		if z := times(rs, "z"); len(z) != 1 || nums(z[0].items) != "2 2.5 3 3.5 4 4.5" {
			t.Fatalf("afterwards: %+v", z)
		}
	})
	// a loop whose rounds give nothing still ends, and into a merge
	s = flowOf(map[string]Node{"loop": {Action: StepLoop}, "f": {Action: StepFilter, Params: p("keep", false)}, "side": {}, "m": {Action: StepMerge}, "z": {}},
		"t>loop loop.0>f t>side side>m loop.1>m m>z")
	each(t, func(t *testing.T, seed int64) {
		if z := times(play(t, s, numbered(3), seed), "z"); len(z) != 1 || len(z[0].items) != 3 {
			t.Fatalf("afterwards: %+v", z)
		}
	})
}

func TestDelayHoldsWhatFollows(t *testing.T) {
	s := flowOf(map[string]Node{"wait": {Action: StepDelay, Params: p("minutes", 10.0)}, "side": {}, "m": {Action: StepMerge}}, "t>wait wait>m t>side side>m")
	each(t, func(t *testing.T, seed int64) {
		if m := times(play(t, s, numbered(1), seed), "m"); len(m) != 1 || m[0].delay != 10 {
			t.Fatalf("seed %d: the merge waits %+v", seed, m)
		}
	})
	s = flowOf(map[string]Node{"loop": {Action: StepLoop}, "a": {}, "wait": {Action: StepDelay, Params: p("minutes", 1.0)}}, "t>loop loop.0>a a>wait")
	if a := times(play(t, s, numbered(3), 1), "a"); len(a) != 3 || a[0].delay != 0 || a[1].delay != 1 || a[2].delay != 1 {
		t.Fatalf("each round waits for the one before it: %+v", a)
	}
}

func TestSwitchAndLists(t *testing.T) {
	run := func(action string, items []any, params map[string]any) Outcome {
		t.Helper()
		n := Node{ID: "s", Kind: "step", Action: action, Params: params}
		return RunStep(n, items, [][]any{items}, Context{})
	}
	kinds := []any{p("n", 1.0, "kind", "Quote"), p("n", 2.0, "kind", "help"), p("n", 3.0, "kind", "spam", "big", true), p("n", 4.0)}
	o := run(StepSwitch, kinds, p("value", "{{ $json.kind }}", "cases", []any{p("out", 3.0, "is", "quote"), p("out", 1.0, "is", "help"), p("out", 2.0, "is", "{{ $json.big == true }}")}))
	if len(o.Outputs) != 4 || nums(o.Outputs[3]) != "1" || nums(o.Outputs[1]) != "2" || nums(o.Outputs[2]) != "3" || nums(o.Outputs[0]) != "4" {
		t.Fatalf("switch: %+v", o)
	}
	if outs := OutputsFor(Node{Action: StepSwitch, Params: p("cases", []any{"quote", "{{ $json.big }}"})}); len(outs) != 3 || outs[1] != (Output{2, "$json.big", "When $json.big"}) || outs[2].Output != 0 {
		t.Errorf("a switch's outputs: %+v", outs)
	}
	list := []any{p("n", 10.0, "who", "bo"), p("n", 9.0, "who", "Al"), p("who", "al"), p("n", 100.0, "who", "bo")}
	if o = run(StepSort, list, p("by", "{{ $json.n }}")); nums(o.Outputs[0]) != "9 10 100 " {
		t.Errorf("sort: %q", nums(o.Outputs[0]))
	}
	if o = run(StepSort, list, p("by", "{{ $json.n }}", "descending", true)); nums(o.Outputs[0]) != "100 10 9 " {
		t.Errorf("sort down: %q", nums(o.Outputs[0]))
	}
	if o = run(StepLimit, list, p("count", 2.0, "keep", "last")); nums(o.Outputs[0]) != " 100" {
		t.Errorf("limit: %q", nums(o.Outputs[0]))
	}
	if o = run(StepLimit, list, p("count", 0.0)); o.Failed == "" {
		t.Error("a limit of 0 is refused")
	}
	if o = run(StepUnique, list, p("by", "{{ lower($json.who) }}")); nums(o.Outputs[0]) != "10 9" {
		t.Errorf("unique: %q", nums(o.Outputs[0]))
	}
	order := []any{p("id", "o1", "lines", []any{p("n", 1.0), p("n", 2.0)}), p("id", "o2")}
	if o = run(StepSplit, order, p("list", "{{ $json.lines }}", "keep", true)); nums(o.Outputs[0]) != "1 2" || o.Outputs[0][0].(map[string]any)["id"] != "o1" {
		t.Errorf("split: %+v", o)
	}
	if o = run(StepSplit, order, p("list", "{{ $json.id }}")); o.Failed == "" {
		t.Error("splitting text is refused")
	}
	o = run(StepCombine, numbered(3), p("collect", "{{ $json.n }}", "add", "{{ $json.n }}", "as", "all"))
	if raw, _ := json.Marshal(o.Outputs); string(raw) != `[[{"all":[1,2,3],"average":2,"count":3,"highest":3,"lowest":1,"total":6}]]` {
		t.Errorf("combine: %s", raw)
	}
	a, b := []any{p("email", "a@x", "n", 1.0), p("email", "b@x", "n", 2.0)}, []any{p("email", "B@x", "name", "Bo"), p("email", "c@x")}
	if o = RunMerge(p("mode", "match", "match", "email"), [][]any{a, b}); len(o.Outputs[0]) != 3 || o.Outputs[0][1].(map[string]any)["name"] != "Bo" {
		t.Errorf("match: %+v", o)
	}
	if o = RunMerge(p("mode", "match", "match", "email", "onlyMatched", true), [][]any{a, b}); len(o.Outputs[0]) != 1 {
		t.Errorf("only matched: %+v", o)
	}
	if o = RunMerge(p("mode", "position"), [][]any{a, b[:1]}); len(o.Outputs[0]) != 2 || o.Outputs[0][0].(map[string]any)["name"] != "Bo" {
		t.Errorf("position: %+v", o)
	}
}

func TestCheckAndConnect(t *testing.T) {
	loop := map[string]Node{"loop": {Action: StepLoop}, "a": {}, "b": {}, "z": {}}
	for _, c := range []struct{ edges, want string }{
		{"t>loop loop.0>a loop.1>z", ""},
		{"t>loop loop.0>a a>z loop.1>z", "also follows its end"},
		{"t>loop t>b b>a loop.0>a", "leads into it from outside"},
		{"t>loop loop.1>z", "repeats nothing"},
		{"t>loop loop.0>a a>b b>loop", "a run would never end"},
		{"t>loop loop.0>a loop.4>z", "no longer has"},
	} {
		got := []string{}
		for _, q := range Check(flowOf(loop, c.edges)) {
			got = append(got, q.Message)
		}
		if all := strings.Join(got, "\n"); c.want == "" && all != "" || !strings.Contains(all, c.want) {
			t.Errorf("%s: %q lacks %q", c.edges, all, c.want)
		}
	}
	s := flowOf(loop, "t>loop loop.0>a a>b")
	for _, c := range []struct {
		from   string
		output int
		to     string
		ok     bool
	}{{"loop", 1, "z", true}, {"b", 0, "loop", false}, {"a", 0, "b", false}, {"a", 1, "z", false}, {"a", 0, "t", false}, {"a", 0, "a", false}, {"a", 0, "nope", false}} {
		if why := MayConnect(s, c.from, c.output, c.to); (why == "") != c.ok {
			t.Errorf("%s.%d to %s: %q", c.from, c.output, c.to, why)
		}
	}
}

func TestStepsRead(t *testing.T) {
	last := map[string]string{"Find": "r-1", "Other": "r-2"}
	n := Node{Params: p("a", `Hi {{ $node["Find"].json.name }} {{ $node["Gone"].json }}`)}
	if got := StepsRead(n, last); !slices.Equal(got, []string{"r-1"}) {
		t.Errorf("by name: %v", got)
	}
	n.Params["b"] = []any{`{{ $node[$json.which].json }}`}
	if got := StepsRead(n, last); len(got) != 2 {
		t.Errorf("a name worked out: %v", got)
	}
}

func TestLayoutAndMergeInTheChain(t *testing.T) {
	s := flowOf(map[string]Node{"if": {Action: StepIf}, "a": {}, "b": {}, "b2": {}, "m": {Action: StepMerge}, "z": {}}, "t>if if.0>a if.1>b b>b2 a>m b2>m m>z")
	l := Layout(s, nil)
	if l["a"].Y >= l["b"].Y || l["m"].Y != l["if"].Y || l["m"].X <= l["b2"].X || l["z"].X <= l["m"].X {
		t.Errorf("the layout: %+v", l)
	}
	at := map[Place]string{}
	for id, q := range l {
		if o := at[q]; o != "" {
			t.Errorf("%s and %s are in one place", id, o)
		}
		at[q] = id
	}
	moved := Layout(s, map[string]Place{"b": {X: 900, Y: 900}})
	if moved["b"] != (Place{900, 900}) || moved["b2"].X != 900+columnWidth || moved["a"] != l["a"] {
		t.Errorf("after a move: %+v", moved)
	}
	var nodes, conns []any
	for _, n := range s.Nodes {
		nodes = append(nodes, p("_id", n.ID, "name", n.Name, "kind", n.Kind, "action", n.Action))
	}
	for _, c := range s.Connections {
		conns = append(conns, p("from", c.From, "output", float64(c.Output), "to", c.To))
	}
	got := []string{}
	for _, r := range Chain(nodes, conns) {
		got = append(got, fmt.Sprintf("%s%d", r.ID, r.Depth))
		if r.ID == "m" && (r.Branch != "" || !slices.Equal(r.Joins, []string{"a", "b2"})) {
			t.Errorf("the merge's row: %+v", r)
		}
	}
	if strings.Join(got, " ") != "t0 if0 a1 b1 b21 m0 z0" {
		t.Errorf("the chain: %v", got)
	}
}
