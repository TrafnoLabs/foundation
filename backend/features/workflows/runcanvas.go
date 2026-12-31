package workflows

import (
	"encoding/json"
	"fmt"
)

// A run on the canvas (forge 50c-3): the steps of the version it runs, where
// they stand on the workflow's canvas now, coloured by how they went, with
// how many items took each line. It is all read from the run's own record,
// whose Flow counts as it goes, so a loop of a thousand rounds costs no more
// than one step.

// RunNode is a step on a run's canvas.
type RunNode struct {
	CanvasNode
	// Status is running, waiting, succeeded, failed or stopped (the run
	// ended while it was under way); "" when the run did not come to it
	Status string `json:"status"`
	Ran    int    `json:"ran"`
	// Says is how it stands in a few words, such as "Round 2 of 5"
	Says string `json:"says"`
	// Step is the id of its last step in the run
	Step string `json:"step"`
}

// RunEdge is a connection on a run's canvas, with how many items took it.
type RunEdge struct {
	CanvasEdge
	Items int `json:"items"`
}

// RunCanvas is what a run's canvas draws.
type RunCanvas struct {
	// Known is whether the run counted; one of before it did has no canvas
	Known bool      `json:"known"`
	Nodes []RunNode `json:"nodes"`
	Edges []RunEdge `json:"edges"`
}

// RunCanvasOf draws a wfExecution record; nodes are the workflow's wfNode
// records as they are now, for the places of the steps still there.
func RunCanvasOf(run map[string]any, nodes []any) RunCanvas {
	c := RunCanvas{Nodes: []RunNode{}, Edges: []RunEdge{}}
	var s Snapshot
	var f Flow
	if !into(run["snapshot"], &s) || !into(run["flow"], &f) {
		return c
	}
	// Older runs have a flow without a count: only their first step tells
	c.Known = f.Tally != nil || len(f.Last) == 0
	put := placesOf(nodes)
	for id := range put {
		if _, ok := s.Find(id); !ok {
			delete(put, id)
		}
	}
	base, g := drawn(s, put)
	for _, l := range s.Connections {
		base.line(g, CanvasEdge{ID: fmt.Sprintf("%s-%d-%s", l.From, l.Output, l.To), From: l.From, Output: l.Output, To: l.To})
	}
	going := str(run["status"]) == "running"
	live, later := map[string]int{}, map[string]string{}
	for _, t := range f.Live {
		live[t.Node]++
		if t.Until > later[t.Node] {
			later[t.Node] = t.Until
		}
	}
	waits, loops := map[string]bool{}, map[string]Loop{}
	for _, w := range f.Waits {
		waits[w.Node] = true
	}
	for _, l := range f.Loops {
		loops[l.Node] = l
	}
	for _, n := range base.Nodes {
		t := f.Tally[n.ID]
		n.Problems, n.Unreached = []string{}, false
		v := RunNode{CanvasNode: n, Ran: t.Ran, Step: t.Step}
		loop, looping := loops[n.ID]
		under := live[n.ID] > 0 || waits[n.ID] || looping
		switch {
		case t.Failed > 0:
			v.Status, v.Says = "failed", "Failed"
		case under && !going:
			v.Status, v.Says = "stopped", "Stopped"
		case looping:
			v.Status, v.Says = "running", "Running"
			if rounds := (loop.Count + loop.Size - 1) / max(1, loop.Size); rounds > 0 {
				v.Says = fmt.Sprintf("Round %d of %d", min(loop.At+1, rounds), rounds)
			}
		case waits[n.ID]:
			v.Status, v.Says = "waiting", "Waiting for the other branches"
		case live[n.ID] > 0 && later[n.ID] != "":
			v.Status, v.Says = "waiting", "Waiting for its time"
		case live[n.ID] > 0 && n.Action == StepCall:
			v.Status, v.Says = "running", "Running the other workflow"
		case live[n.ID] > 0:
			v.Status, v.Says = "running", "Running"
		case t.Ran > 0:
			v.Status, v.Says = "succeeded", "Done"
		}
		if t.Ran > 1 && !looping {
			v.Says += fmt.Sprintf(", ran %d times", t.Ran)
		}
		c.Nodes = append(c.Nodes, v)
	}
	for _, e := range base.Edges {
		c.Edges = append(c.Edges, RunEdge{e, f.Tally[e.From].Gave[e.Output]})
	}
	return c
}

func into(v, to any) bool {
	if v == nil {
		return false
	}
	b, err := json.Marshal(v)
	return err == nil && json.Unmarshal(b, to) == nil
}
