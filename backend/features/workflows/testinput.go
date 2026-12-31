package workflows

// Test step (forge 50b-2) runs one step of a workflow's draft on what the
// step before it last gave (its sample), so a person sees its output
// before publishing. TestInput gathers what Prepare step needs for that
// from the draft's records; the test graph runs the step and keeps its
// output as the step's sample, for the steps after it.

// TestCase is what one step's test runs on.
type TestCase struct {
	Snapshot Snapshot `json:"snapshot"` // the draft, as a snapshot
	Items    []any    `json:"items"`    // the items it runs on
	Inputs   [][]any  `json:"inputs"`   // a Merge's, a list per branch
	Steps    []any    `json:"steps"`    // the earlier steps' samples as wfStep-like records, for $node
	Trigger  any      `json:"trigger"`  // the trigger's sample data, for $trigger
	Problem  string   `json:"problem"`  // why it cannot be tested yet
}

// TestInput makes the test case of node from a workflow's wfNode and
// wfConnection records. The trigger runs on its sample data: what it last
// gave, else its sample setting (Run by hand), else an empty item. Any
// other step runs on the items its step before it last gave on the output
// that leads here, and needs that step tested first (but the trigger).
func TestInput(nodes, connections []any, node string) TestCase {
	tc := TestCase{Items: []any{}, Inputs: [][]any{}, Steps: []any{}}
	var samples map[string]any
	tc.Snapshot, samples = DraftSnapshot(nodes, connections)
	g := graphOf(tc.Snapshot)
	trigger, _ := tc.Snapshot.Trigger()
	tc.Trigger = triggerData(trigger, samples[trigger.ID])

	n, ok := g.at[node]
	if !ok {
		tc.Problem = "there is no step " + node
		return tc
	}
	if n.Kind == "trigger" {
		tc.Items = []any{tc.Trigger}
		return tc
	}
	if len(g.in[node]) == 0 {
		tc.Problem = "nothing leads to this step yet, so it has nothing to run on"
		return tc
	}
	// a Merge runs on what every branch last gave, any other step on what
	// the first of them that was tested did
	untested := ""
	for _, c := range g.in[node] {
		prev := g.at[c.From]
		items, tested := []any{tc.Trigger}, true
		if prev.Kind != "trigger" {
			items, tested = given(samples, c, g)
		}
		if !tested {
			if untested == "" {
				untested = nameOf(prev)
			}
			continue
		}
		if prev.Action == StepLoop && c.Output == LoopEach {
			size, _ := toFloat(prev.Params["size"])
			items = items[:min(len(items), max(1, int(size)))]
		}
		if len(tc.Inputs) == 0 || n.Action == StepMerge {
			tc.Items, tc.Inputs = append(tc.Items, items...), append(tc.Inputs, items)
		}
	}
	if len(tc.Inputs) == 0 || n.Action == StepMerge && untested != "" {
		tc.Items = []any{}
		tc.Problem = "test " + untested + " first: this step runs on what it gives"
		return tc
	}
	// $node: every step that may run before this one, with what it last gave
	for _, id := range g.before(node) {
		b := g.at[id]
		if b.Kind == "trigger" || b.Name == "" || samples[id] == nil {
			continue
		}
		tc.Steps = append(tc.Steps, map[string]any{"name": b.Name, "output": samples[id], "finishedAt": "0"})
	}
	return tc
}

// given is what a connection last carried in a test, and whether its step
// was tested: for a loop's end, what the last steps of its rounds gave.
func given(samples map[string]any, c Connection, g *graph) ([]any, bool) {
	from := g.at[c.From]
	if from.Action != StepLoop || c.Output != LoopDone {
		return outputOf(samples[c.From], c.Output)
	}
	items, tested := []any{}, false
	for _, id := range sortedKeys(g.follow(g.from(from.ID, LoopEach))) {
		if len(g.out[id]) > 0 {
			continue
		}
		lists, ok := samples[id].([]any)
		tested = tested || ok
		for _, l := range lists {
			if xs, ok := l.([]any); ok {
				items = append(items, xs...)
			}
		}
	}
	return items, tested
}

// triggerData is the trigger's sample data: its last test's first item,
// else its sample setting, else an empty item.
func triggerData(trigger Node, sample any) any {
	if first := firstItem(sample); first != nil {
		return first
	}
	if s, ok := trigger.Params["sample"].(map[string]any); ok {
		return s
	}
	return map[string]any{}
}

// outputOf gives the items a step's sample holds on one output, and
// whether it was tested at all. A sample is a list per output.
func outputOf(sample any, output int) ([]any, bool) {
	lists, ok := sample.([]any)
	if !ok {
		return nil, false
	}
	if output < len(lists) {
		if items, ok := lists[output].([]any); ok {
			return items, true
		}
	}
	return []any{}, true
}
