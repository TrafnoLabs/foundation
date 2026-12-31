package workflows

import (
	"fmt"
	"slices"
	"sort"
)

// The simple view (forge 50b-1) draws a workflow as a chain: the trigger,
// then each step in the order its runs reach it, a branch's steps indented
// under the output they hang from. Chain works that order out of the
// workflow's wfNode and wfConnection records, and gives each row the
// variables a step there may insert ({{ $json.x }}, {{ $node["Find"].json.id }}),
// with sample values from the samples earlier steps keep.

// ChainRow is one row of the chain.
type ChainRow struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Kind      string         `json:"kind"`
	Action    string         `json:"action"`
	Params    map[string]any `json:"params"`
	Depth     int            `json:"depth"`
	After     string         `json:"after"`  // the step it follows, "" for the trigger and unreached steps
	Output    int            `json:"output"` // which output of After leads here
	Branch    string         `json:"branch"` // that output's name when After has several ("true", "false")
	Outputs   []string       `json:"outputs"`
	Unreached bool           `json:"unreached"`
	Number    int            `json:"number"` // 1 for the first step after the trigger
	Variables []Variable     `json:"variables"`
	Sample    any            `json:"sample"`
	// Outs are its ways out with their numbers and labels ("If true", "For
	// each"), Label the one it hangs from
	Outs  []Output `json:"outs"`
	Label string   `json:"label"`
	// Joins are the steps that lead here when more than one does
	Joins []string `json:"joins"`
}

// Variable is a value a step's field may insert.
type Variable struct {
	Path   string `json:"path"`
	Label  string `json:"label"`
	Group  string `json:"group"`
	Sample any    `json:"sample,omitempty"`
}

type chainNode struct {
	id, name, kind, action string
	params                 map[string]any
	sample                 any
}

// OutputsOf gives a step's outputs by name: a built-in's or a trigger's
// from the catalog, a tool's one main output.
func OutputsOf(n Node) []string {
	out := []string{}
	for _, o := range OutputsFor(n) {
		out = append(out, o.Name)
	}
	return out
}

// DraftSnapshot is a workflow's wfNode and wfConnection records as a
// snapshot, with the samples its steps keep.
func DraftSnapshot(nodes, connections []any) (Snapshot, map[string]any) {
	s, samples := Snapshot{}, map[string]any{}
	for _, v := range nodes {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		n := Node{ID: str(m["_id"]), Name: str(m["name"]), Kind: str(m["kind"]), Action: str(m["action"])}
		if n.ID == "" {
			n.ID = str(m["id"])
		}
		if n.ID == "" {
			continue
		}
		if n.Kind == "" {
			n.Kind = "step"
		}
		if n.Params, _ = m["params"].(map[string]any); n.Params == nil {
			n.Params = map[string]any{}
		}
		if f, ok := toFloat(m["retries"]); ok {
			n.Retries = &f
		}
		s.Nodes = append(s.Nodes, n)
		samples[n.ID] = m["sample"]
	}
	sort.SliceStable(s.Nodes, func(i, j int) bool { return s.Nodes[i].ID < s.Nodes[j].ID })
	for _, v := range connections {
		if m, ok := v.(map[string]any); ok {
			c := Connection{From: str(m["from"]), To: str(m["to"])}
			if f, ok := toFloat(m["output"]); ok {
				c.Output = int(f)
			}
			s.Connections = append(s.Connections, c)
		}
	}
	return s, samples
}

// Chain orders a workflow's steps for the simple view. nodes are wfNode
// records ({_id, name, kind, action, params, sample}), connections
// wfConnection records ({from, output, to}). A branch's steps come one
// level deeper, and a step several branches lead to comes after them, as
// deep as the step they part at.
func Chain(nodes, connections []any) []ChainRow {
	s, samples := DraftSnapshot(nodes, connections)
	g := graphOf(s)
	dom := g.dominators()
	rows, seen := []ChainRow{}, map[string]bool{}
	row := func(id string) ChainRow {
		n := g.at[id]
		r := ChainRow{ID: id, Name: n.Name, Kind: n.Kind, Action: n.Action, Params: n.Params, Outputs: OutputsOf(n), Outs: OutputsFor(n), Sample: samples[id], Joins: []string{}}
		var path []chainNode
		for _, b := range g.before(id) {
			m := g.at[b]
			path = append(path, chainNode{id: b, name: m.Name, kind: m.Kind, action: m.Action, params: m.Params, sample: samples[b]})
		}
		prev := any(nil)
		if in := g.in[id]; len(in) > 0 {
			r.After, r.Output = in[0].From, in[0].Output
			prev = sampleOf(samples, in, g)
			if len(in) > 1 {
				for _, c := range in {
					if name := nameOf(g.at[c.From]); !slices.Contains(r.Joins, name) {
						r.Joins = append(r.Joins, name)
					}
				}
			}
		}
		r.Variables = variablesFor(path, r.After, prev)
		return r
	}
	var walk func(id string, depth int)
	walk = func(id string, depth int) {
		if seen[id] {
			return
		}
		seen[id] = true
		r := row(id)
		r.Depth = depth
		if in := g.in[id]; len(in) == 1 {
			if outs := OutputsFor(g.at[in[0].From]); len(outs) > 1 {
				for _, o := range outs {
					if o.Output == in[0].Output {
						r.Branch, r.Label = o.Name, o.Label
					}
				}
			}
		}
		rows = append(rows, r)
		// what hangs from one output, then what its branches lead to together
		var together []string
		outs := r.Outs
		for _, o := range outs {
			for _, c := range g.from(id, o.Output) {
				if len(g.in[c.To]) > 1 {
					continue
				}
				d := depth
				if len(outs) > 1 && !(g.at[id].Action == StepLoop && o.Output == LoopDone) {
					d++
				}
				walk(c.To, d)
			}
		}
		for _, c := range g.out[id] { // an output its step no longer has
			if len(g.in[c.To]) == 1 {
				walk(c.To, depth)
			}
		}
		for _, n := range s.Nodes {
			if dom[n.ID] == id && len(g.in[n.ID]) > 1 {
				together = append(together, n.ID)
			}
		}
		sort.SliceStable(together, func(i, j int) bool {
			if g.reaches(together[i], together[j]) != g.reaches(together[j], together[i]) {
				return g.reaches(together[i], together[j])
			}
			return g.place(together[i]) < g.place(together[j])
		})
		for _, t := range together {
			walk(t, depth)
		}
	}
	for _, n := range s.Nodes {
		if n.Kind == "trigger" {
			walk(n.ID, 0)
		}
	}
	for _, n := range s.Nodes {
		if !seen[n.ID] {
			seen[n.ID] = true
			r := row(n.ID)
			r.After, r.Output, r.Unreached, r.Joins = "", 0, true, []string{}
			rows = append(rows, r)
		}
	}
	num := 0
	for i := range rows {
		if rows[i].Kind != "trigger" {
			num++
			rows[i].Number = num
		}
	}
	return rows
}

// sampleOf is a sample item of what a step gets: the first that a step
// leading to it last gave there.
func sampleOf(samples map[string]any, in []Connection, g *graph) any {
	for _, c := range in {
		if g.at[c.From].Kind == "trigger" {
			if v := firstItem(samples[c.From]); v != nil {
				return v
			}
			continue
		}
		if items, ok := given(samples, c, g); ok && len(items) > 0 {
			return items[0]
		}
	}
	if len(in) > 0 {
		return firstItem(samples[in[0].From])
	}
	return nil
}

// variablesFor lists what a step may insert that path, the steps that may
// run before it (the nearest first), leads to; prevID is the step it
// follows and item a sample of what it gets: the previous step's item fields as $json, each earlier step's as
// $node["Name"].json, the trigger's data as $trigger, then the clock.
func variablesFor(path []chainNode, prevID string, item any) []Variable {
	vars := []Variable{}
	if i := slices.IndexFunc(path, func(n chainNode) bool { return n.id == prevID }); i >= 0 {
		prev := path[i]
		group := "Previous step: " + nameOr(prev)
		vars = append(vars, Variable{Path: "$json", Label: "The whole item", Group: group, Sample: item})
		vars = append(vars, fieldsOf("$json", item, group)...)
		for _, n := range path {
			if n.kind == "trigger" {
				group := "Trigger"
				vars = append(vars, Variable{Path: "$trigger", Label: "The trigger's data", Group: group, Sample: firstItem(n.sample)})
				vars = append(vars, fieldsOf("$trigger", firstItem(n.sample), group)...)
				continue
			}
			if n.name == "" {
				continue
			}
			base := fmt.Sprintf("$node[%q].json", n.name)
			group := "Step: " + n.name
			vars = append(vars, Variable{Path: base, Label: "Its first item", Group: group, Sample: firstItem(n.sample)})
			vars = append(vars, fieldsOf(base, firstItem(n.sample), group)...)
		}
	}
	vars = append(vars,
		Variable{Path: "$now", Label: "Now (date and time, UTC)", Group: "Time"},
		Variable{Path: "$today", Label: "Today (date, UTC)", Group: "Time"})
	return vars
}

func nameOr(n chainNode) string {
	if n.name != "" {
		return n.name
	}
	if n.kind == "trigger" {
		return "Trigger"
	}
	return n.action
}

// firstItem is a sample's first item: samples are a step's last output,
// a list of items (or, for the trigger, its data).
func firstItem(sample any) any {
	switch s := sample.(type) {
	case []any:
		if len(s) == 0 {
			return nil
		}
		if inner, ok := s[0].([]any); ok { // items per output
			if len(inner) == 0 {
				return nil
			}
			return inner[0]
		}
		return s[0]
	default:
		return s
	}
}

// fieldsOf lists an object's fields as paths under base, two levels deep,
// in name order.
func fieldsOf(base string, v any, group string) []Variable {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []Variable
	for _, k := range keys {
		p := base + accessor(k)
		out = append(out, Variable{Path: p, Label: k, Group: group, Sample: m[k]})
		if inner, ok := m[k].(map[string]any); ok {
			ikeys := make([]string, 0, len(inner))
			for ik := range inner {
				ikeys = append(ikeys, ik)
			}
			sort.Strings(ikeys)
			for _, ik := range ikeys {
				out = append(out, Variable{Path: p + accessor(ik), Label: k + " › " + ik, Group: group, Sample: inner[ik]})
			}
		}
	}
	return out
}

// accessor is how a field is reached in an expression: .name for a plain
// name, ["the name"] for any other.
func accessor(k string) string {
	ok := k != ""
	for i, r := range k {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9') {
			ok = false
			break
		}
	}
	if ok {
		return "." + k
	}
	return fmt.Sprintf("[%q]", k)
}

func str(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case nil:
		return ""
	default:
		return fmt.Sprint(s)
	}
}
