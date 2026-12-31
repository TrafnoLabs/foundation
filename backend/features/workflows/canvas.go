package workflows

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// The canvas (forge 50c-2) draws a workflow's draft: its steps where they
// were put or laid out, the ways out of each, the lines between them and
// what is wrong with them.

// CanvasNode is one step on the canvas.
type CanvasNode struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Action string `json:"action"`
	Icon   string `json:"icon"` // a built-in's or a trigger's, "" for a tool
	Place  Place  `json:"position"`
	Placed bool   `json:"placed"`
	// In is whether steps may lead into it
	In   bool     `json:"in"`
	Outs []Output `json:"outs"`
	// Problems are what keeps it from running, as publishing would say
	Problems []string `json:"problems"`
	// Unreached is whether nothing leads to it
	Unreached bool `json:"unreached"`
}

// CanvasEdge is one connection on the canvas.
type CanvasEdge struct {
	ID     string `json:"id"`
	From   string `json:"from"`
	Output int    `json:"output"`
	To     string `json:"to"`
	// Input is which of a Merge's branches it is, from 1; 0 for other steps
	Input int `json:"input"`
}

// Canvas is what the canvas draws.
type Canvas struct {
	Nodes    []CanvasNode  `json:"nodes"`
	Edges    []CanvasEdge  `json:"edges"`
	Problems []StepProblem `json:"problems"`
}

// CanvasOf draws a workflow's wfNode and wfConnection records.
func CanvasOf(nodes, connections []any) Canvas {
	s, _ := DraftSnapshot(nodes, connections)
	c, g := drawn(s, placesOf(nodes))
	for _, v := range connections {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		e := CanvasEdge{ID: recordID(m), From: str(m["from"]), To: str(m["to"])}
		if f, ok := toFloat(m["output"]); ok {
			e.Output = int(f)
		}
		c.line(g, e)
	}
	return c
}

// drawn is a snapshot's steps on the canvas, each where it was put or laid
// out, with no lines yet.
func drawn(s Snapshot, put map[string]Place) (Canvas, *graph) {
	g := graphOf(s)
	at := Layout(s, put)
	c := Canvas{Nodes: []CanvasNode{}, Edges: []CanvasEdge{}, Problems: Check(s)}
	for _, n := range s.Nodes {
		_, placed := put[n.ID]
		_, reached := g.order[n.ID]
		icon := ""
		if b, ok := Builtin(n.Action); ok {
			icon = b.Icon
		}
		v := CanvasNode{ID: n.ID, Name: nameOf(n), Kind: n.Kind, Action: n.Action, Icon: icon, Place: at[n.ID], Placed: placed,
			In: n.Kind != "trigger", Outs: OutputsFor(n), Problems: []string{}, Unreached: !reached}
		for _, p := range c.Problems {
			if p.Node == n.ID {
				v.Problems = append(v.Problems, p.Message)
			}
		}
		// a line from an output that is gone still shows where it left
		for _, x := range g.out[n.ID] {
			if !hasOutput(v.Outs, x.Output) {
				v.Outs = append(v.Outs, Output{Output: x.Output, Name: "gone", Label: "No longer there"})
			}
		}
		c.Nodes = append(c.Nodes, v)
	}
	return c, g
}

// line draws a connection, unless a step it joins is gone.
func (c *Canvas) line(g *graph, e CanvasEdge) {
	to, okTo := g.at[e.To]
	if _, okFrom := g.at[e.From]; !okFrom || !okTo {
		return
	}
	if to.Action == StepMerge && len(g.in[e.To]) > 1 {
		e.Input = g.inputOf(Connection{From: e.From, Output: e.Output, To: e.To}) + 1
	}
	c.Edges = append(c.Edges, e)
}

func hasOutput(outs []Output, output int) bool {
	for _, o := range outs {
		if o.Output == output {
			return true
		}
	}
	return false
}

func recordID(m map[string]any) string {
	if id := str(m["_id"]); id != "" {
		return id
	}
	return str(m["id"])
}

// placesOf are where people put steps.
func placesOf(nodes []any) map[string]Place {
	put := map[string]Place{}
	for _, v := range nodes {
		m, ok := v.(map[string]any)
		if !ok || m["placed"] != true {
			continue
		}
		x, okX := toFloat(m["x"])
		y, okY := toFloat(m["y"])
		if okX && okY {
			put[recordID(m)] = Place{X: x, Y: y}
		}
	}
	return put
}

// Write is a record as a change leaves it: a new one's values, or the
// values that change, nil for one it is to lose.
type Write struct {
	ID     string         `json:"id"`
	Values map[string]any `json:"values"`
}

// Writes are what a change does to a workflow's records.
type Writes struct {
	NewSteps  []Write  `json:"newSteps"`
	SetSteps  []Write  `json:"setSteps"`
	GoneSteps []string `json:"goneSteps"`
	NewLines  []Write  `json:"newLines"`
	SetLines  []Write  `json:"setLines"`
	GoneLines []string `json:"goneLines"`
}

// None is whether nothing changes.
func (w Writes) None() bool {
	return len(w.NewSteps)+len(w.SetSteps)+len(w.GoneSteps)+len(w.NewLines)+len(w.SetLines)+len(w.GoneLines) == 0
}

// Change is what somebody does to a workflow's draft in one gesture.
type Change struct {
	// Kind is move, arrange, connect, insert, remove, case, sample or back
	Kind string `json:"kind"`
	// ID is a new id, for the step or connection it makes
	ID string `json:"id"`
	// move: the steps and where they were put
	Moves []Move `json:"moves"`
	// connect: From's Output to To; insert: after From's Output
	From   string `json:"from"`
	Output int    `json:"output"`
	To     string `json:"to"`
	// insert: the step, and whether what followed From stays with it
	// (Beside), or only the way to Before goes through the new step
	Action string `json:"action"`
	Name   string `json:"name"`
	Beside bool   `json:"beside"`
	Before string `json:"before"`
	Place  *Place `json:"place"`
	// remove: steps and connections, by id
	Nodes []string `json:"nodes"`
	Edges []string `json:"edges"`
	// case: a Switch's case added, changed or taken out
	Node string `json:"node"`
	Do   string `json:"do"` // add, set or remove
	Out  int    `json:"out"`
	Is   string `json:"is"`
	// sample: what a step gave in a run, a list per output, for Node
	Items []any `json:"items"`
	// back: what an earlier change said takes it back
	Undo Writes `json:"undo"`
}

// Move is where a step was put.
type Move struct {
	ID    string `json:"id"`
	Place `json:"position"`
}

// Edit is what a change comes to: what it writes, what takes it back, and
// what it did in a few words.
type Edit struct {
	Do      Writes `json:"do"`
	Undo    Writes `json:"undo"`
	Label   string `json:"label"`
	Problem string `json:"problem"` // why it cannot be made, "" when it can
}

// PlanEdit works out a change to a workflow's draft: it is made on a copy
// of the records, and the difference is what to write, and the other way
// round what takes it back.
func PlanEdit(workflow string, nodes, connections []any, change Change) Edit {
	was := newDraft(workflow, nodes, connections)
	d := newDraft(workflow, nodes, connections)
	label, problem := d.make(change)
	if problem != "" {
		return Edit{Do: noWrites(), Undo: noWrites(), Problem: problem}
	}
	return Edit{Do: difference(was, d), Undo: difference(d, was), Label: label}
}

func (d *draft) make(c Change) (label, problem string) {
	switch c.Kind {
	case "move":
		moved := []string{}
		for _, m := range c.Moves {
			if n := d.steps[m.ID]; n != nil {
				n["x"], n["y"], n["placed"] = m.X, m.Y, true
				moved = append(moved, m.ID)
			}
		}
		if len(moved) == 0 {
			return "", "that step is gone"
		}
		return "Moved " + d.names(moved), ""
	case "arrange":
		for _, n := range d.steps {
			if n["placed"] == true {
				n["placed"] = false
			}
		}
		return "Arranged the steps", ""
	case "connect":
		if p := MayConnect(d.snapshot(), c.From, c.Output, c.To); p != "" {
			return "", p
		}
		d.join(c.ID, c.From, c.Output, c.To)
		return "Connected " + d.name(c.From) + " to " + d.name(c.To), ""
	case "insert":
		return d.insert(c)
	case "remove":
		return d.remove(c.Nodes, c.Edges)
	case "case":
		return d.setCase(c)
	case "sample":
		n := d.steps[c.Node]
		if n == nil {
			return "", "that step is no longer in the workflow"
		}
		if len(c.Items) == 0 {
			return "", "that run kept no items of the step"
		}
		n["sample"] = c.Items
		return "Kept as the sample of " + d.name(c.Node), ""
	case "back":
		return "Taken back", d.write(c.Undo)
	}
	return "", fmt.Sprintf("there is no change called %q", c.Kind)
}

// draft is a copy of a workflow's records, by id.
type draft struct {
	workflow string
	steps    map[string]map[string]any
	lines    map[string]map[string]any
	order    []string // the connections' ids, as they came and were made
}

func newDraft(workflow string, nodes, connections []any) *draft {
	d := &draft{workflow: workflow, steps: map[string]map[string]any{}, lines: map[string]map[string]any{}}
	for _, v := range nodes {
		if m, ok := v.(map[string]any); ok {
			d.steps[recordID(m)] = valuesOf(m)
		}
	}
	for _, v := range connections {
		if m, ok := v.(map[string]any); ok {
			d.lines[recordID(m)] = valuesOf(m)
			d.order = append(d.order, recordID(m))
		}
	}
	return d
}

// valuesOf are a record's own values, without what the store keeps of it.
func valuesOf(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		if !strings.HasPrefix(k, "_") && k != "id" && v != nil {
			out[k] = v
		}
	}
	return out
}

func (d *draft) snapshot() Snapshot {
	nodes, conns := []any{}, []any{}
	for _, id := range sortedKeys(d.steps) {
		m := map[string]any{"_id": id}
		maps.Copy(m, d.steps[id])
		nodes = append(nodes, m)
	}
	for _, id := range d.order {
		if c := d.lines[id]; c != nil {
			conns = append(conns, c)
		}
	}
	s, _ := DraftSnapshot(nodes, conns)
	return s
}

func (d *draft) name(id string) string {
	if n, ok := d.snapshot().Find(id); ok {
		return nameOf(n)
	}
	return "a step"
}

func (d *draft) names(ids []string) string {
	if len(ids) == 1 {
		return d.name(ids[0])
	}
	return fmt.Sprintf("%d steps", len(ids))
}

func outputNo(m map[string]any) int {
	f, _ := toFloat(m["output"])
	return int(f)
}

// join makes a connection.
func (d *draft) join(id, from string, output int, to string) {
	d.lines[id] = map[string]any{"workflow": d.workflow, "from": from, "output": float64(output), "to": to, "label": d.name(from) + " → " + d.name(to)}
	d.order = append(d.order, id)
}

// insert puts a new step after an output of another, as
// workflows.step.insert does.
func (d *draft) insert(c Change) (label, problem string) {
	after, action := d.steps[c.From], strings.TrimSpace(c.Action)
	switch {
	case after == nil:
		return "", "the step it was to follow is gone"
	case c.ID == "" || d.steps[c.ID] != nil:
		return "", "it is there already"
	case action == "" || strings.HasPrefix(action, "trigger."):
		return "", "say what the step runs"
	}
	base := strings.TrimSpace(c.Name)
	if base == "" {
		base = action
	}
	name := base
	taken := map[string]bool{}
	for _, n := range d.steps {
		taken[str(n["name"])] = true
	}
	for i := 2; taken[name]; i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	n := map[string]any{"workflow": d.workflow, "name": name, "kind": "step", "action": action, "params": map[string]any{}, "placed": false}
	if c.Place != nil {
		n["x"], n["y"], n["placed"] = c.Place.X, c.Place.Y, true
	}
	d.steps[c.ID] = n
	main := 0
	if action == StepLoop {
		main = LoopDone
	}
	if !c.Beside {
		for _, id := range d.order {
			l := d.lines[id]
			if l != nil && str(l["from"]) == c.From && outputNo(l) == c.Output && (c.Before == "" || str(l["to"]) == c.Before) {
				l["from"], l["output"], l["label"] = c.ID, float64(main), name+" → "+d.name(str(l["to"]))
			}
		}
	}
	d.join(fmt.Sprintf("%s-%d-%s", c.From, c.Output, c.ID), c.From, c.Output, c.ID)
	return "Added " + name, ""
}

// remove takes out steps and connections. What led into a step is joined
// to what followed its main output, as workflows.node.remove does.
func (d *draft) remove(nodes, edges []string) (label, problem string) {
	gone := map[string]bool{}
	for _, id := range nodes {
		n := d.steps[id]
		if n == nil {
			continue
		}
		if str(n["kind"]) == "trigger" {
			return "", "the trigger stays: every workflow has one. Choose another start in its settings instead"
		}
		gone[id] = true
	}
	lines := 0
	for _, id := range edges {
		c := d.lines[id]
		if c == nil || gone[str(c["from"])] || gone[str(c["to"])] {
			continue // it goes with its step, whose neighbours are joined
		}
		delete(d.lines, id)
		lines++
	}
	steps := sortedKeys(gone)
	what := d.names(steps)
	for _, id := range steps {
		main := 0
		if str(d.steps[id]["action"]) == StepLoop {
			main = LoopDone
		}
		var ins, outs []map[string]any
		for _, cid := range d.order {
			c := d.lines[cid]
			if c == nil || str(c["to"]) != id && str(c["from"]) != id {
				continue
			}
			if str(c["to"]) == id {
				ins = append(ins, c)
			} else if outputNo(c) == main {
				outs = append(outs, c)
			}
			delete(d.lines, cid)
		}
		delete(d.steps, id)
		for _, in := range ins {
			for _, out := range outs {
				from, to := str(in["from"]), str(out["to"])
				if !d.leads(from, outputNo(in), to) {
					d.join(d.free(fmt.Sprintf("%s-%d-%s", from, outputNo(in), to)), from, outputNo(in), to)
				}
			}
		}
	}
	switch {
	case len(steps) > 0:
		return "Removed " + what, ""
	case lines == 1:
		return "Removed a connection", ""
	case lines > 1:
		return fmt.Sprintf("Removed %d connections", lines), ""
	}
	return "", "that is gone already"
}

func (d *draft) leads(from string, output int, to string) bool {
	for _, c := range d.lines {
		if str(c["from"]) == from && outputNo(c) == output && str(c["to"]) == to {
			return true
		}
	}
	return false
}

// free is an id no connection has or had here: a line that went from one
// step to another may still carry the id of the way it once was.
func (d *draft) free(id string) string {
	for try, i := id, 2; ; i++ {
		if !slices.Contains(d.order, try) {
			return try
		}
		try = fmt.Sprintf("%s-%d", id, i)
	}
}

// setCase changes a Switch's cases, each keeping its output's number, so
// the lines of the others stay; what followed a case that goes is let go.
func (d *draft) setCase(c Change) (label, problem string) {
	n, ok := d.snapshot().Find(c.Node)
	if !ok || n.Action != StepSwitch {
		return "", "that Switch is gone"
	}
	cases, found, top := CasesOf(n.Params), -1, 0
	for i, x := range cases {
		top = max(top, x.Out)
		if x.Out == c.Out {
			found = i
		}
	}
	for _, l := range d.lines {
		if str(l["from"]) == n.ID {
			top = max(top, outputNo(l))
		}
	}
	if c.Do != "add" && found < 0 {
		return "", "that case is gone"
	}
	switch c.Do {
	case "add":
		cases = append(cases, Case{Out: top + 1, Is: c.Is})
		label = "Added a case to "
	case "set":
		cases[found].Is = c.Is
		label = "Changed a case of "
	case "remove":
		cases = slices.Delete(cases, found, found+1)
		for id, l := range d.lines {
			if str(l["from"]) == n.ID && outputNo(l) == c.Out {
				delete(d.lines, id)
			}
		}
		label = "Removed a case of "
	default:
		return "", fmt.Sprintf("a case is added, set or removed, not %q", c.Do)
	}
	list := []any{}
	for _, x := range cases {
		list = append(list, map[string]any{"out": float64(x.Out), "is": x.Is})
	}
	params := maps.Clone(n.Params)
	params["cases"] = list
	d.steps[n.ID]["params"] = params
	return label + nameOf(n), ""
}

// write makes writes worked out earlier, unless what they are about has
// come or gone since.
func (d *draft) write(w Writes) (problem string) {
	const since = "somebody changed those steps after it"
	if w.None() {
		return "there is nothing to take back"
	}
	for _, x := range []struct {
		at   map[string]map[string]any
		make []Write
		set  []Write
		gone []string
	}{{d.steps, w.NewSteps, w.SetSteps, w.GoneSteps}, {d.lines, w.NewLines, w.SetLines, w.GoneLines}} {
		for _, id := range x.gone {
			if x.at[id] == nil {
				return since
			}
			delete(x.at, id)
		}
		for _, v := range x.make {
			if x.at[v.ID] != nil {
				return since
			}
			x.at[v.ID] = valuesOf(v.Values)
			x.at[v.ID]["workflow"] = d.workflow
		}
		for _, v := range x.set {
			r := x.at[v.ID]
			if r == nil {
				return since
			}
			for k, to := range v.Values {
				if to == nil {
					delete(r, k)
				} else if k != "workflow" {
					r[k] = to
				}
			}
		}
	}
	for _, l := range d.lines { // a line somebody drew since may lead to a step that goes
		if d.steps[str(l["from"])] == nil || d.steps[str(l["to"])] == nil {
			return since
		}
	}
	return ""
}

func noWrites() Writes {
	return Writes{NewSteps: []Write{}, SetSteps: []Write{}, GoneSteps: []string{}, NewLines: []Write{}, SetLines: []Write{}, GoneLines: []string{}}
}

// difference is what to write to come from one draft to another.
func difference(from, to *draft) Writes {
	w := noWrites()
	w.NewSteps, w.SetSteps, w.GoneSteps = between(from.steps, to.steps)
	w.NewLines, w.SetLines, w.GoneLines = between(from.lines, to.lines)
	return w
}

func between(from, to map[string]map[string]any) (made, set []Write, gone []string) {
	made, set, gone = []Write{}, []Write{}, []string{}
	for _, id := range sortedKeys(from) {
		if to[id] == nil {
			gone = append(gone, id)
		}
	}
	for _, id := range sortedKeys(to) {
		was := from[id]
		if was == nil {
			made = append(made, Write{id, to[id]})
			continue
		}
		v := map[string]any{}
		for k, x := range to[id] {
			if !reflect.DeepEqual(was[k], x) {
				v[k] = x
			}
		}
		for k := range was {
			if _, still := to[id][k]; !still {
				v[k] = nil
			}
		}
		if len(v) > 0 {
			set = append(set, Write{id, v})
		}
	}
	return made, set, gone
}
