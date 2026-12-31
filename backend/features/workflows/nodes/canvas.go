package workflowsnodes

import (
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/workflows"
)

// contributeCanvas registers what the canvas is drawn from, and what works
// out a change made on it (forge 50c-2).
func contributeCanvas(reg *extensions.Registry) {
	records := []cognition.Pin{
		{ID: "nodes", Name: "Steps", Type: cognition.Any, Description: "The workflow's wfNode records"},
		{ID: "connections", Name: "Connections", Type: cognition.Any, Description: "The workflow's wfConnection records"},
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CanvasID, Source: "workflows", Order: 994}, Title: "Workflow canvas",
		Category:    "Workflows",
		Description: "What the canvas draws of a workflow: each step with its place (where somebody put it, or laid out from left to right in the order runs reach it), its icon, its ways out with their labels and what is wrong with it; and each connection, a Merge's numbered in the order it takes its branches.",
		Example:     "Workflow canvas over Query wfNode and Query wfConnection in qry-workflows-canvas",
		Tags:        []string{"workflows", "view", "canvas"},
		Kinds:       kinds,
		Pins: cognition.Pins{In: records, Out: []cognition.Pin{
			cognition.DataPin("canvas", "Canvas", "json", "{nodes: [{id, name, kind, action, icon, position: {x, y}, placed, in, outs: [{output, name, label}], problems, unreached}], edges: [{id, from, output, to, input}], problems: [{node, message}]}")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			nodes, _ := plain(in["nodes"]).([]any)
			conns, _ := plain(in["connections"]).([]any)
			return cognition.Values{"canvas": plain(workflows.CanvasOf(nodes, conns))}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: EditID, Source: "workflows", Order: 995}, Title: "Plan a workflow change",
		Category: "Workflows",
		Description: "Works out one change somebody makes to a workflow's draft: what it writes to its steps and connections, what takes it back, and what it did in a few words; or why it cannot be made. " +
			"change is {kind: move, moves: [{id, position}]}, {kind: arrange}, {kind: connect, id, from, output, to}, {kind: insert, id, from, output, action, name, before?, beside?, place?}, {kind: remove, nodes, edges}, {kind: case, node, do: add, set or remove, out, is} for a Switch's cases, or {kind: back, undo} with what an earlier change gave; id is a new id, for the step or connection it makes.",
		Example: "Plan a workflow change in workflows.draft.change, then make, change and delete the records it names",
		Tags:    []string{"workflows", "canvas", "undo"},
		Kinds:   kinds,
		Pins: cognition.Pins{
			In: append(append([]cognition.Pin{}, records...),
				cognition.DataPin("workflow", "Workflow", "string", "The workflow's id"),
				cognition.DataPin("change", "Change", "json", "What is changed")),
			Out: []cognition.Pin{
				cognition.DataPin("do", "Writes", "json", "What it writes: {newSteps, setSteps: [{id, values}], goneSteps: [id], newLines, setLines, goneLines}"),
				cognition.DataPin("undo", "Take back", "json", "What takes it back, for {kind: back, undo}"),
				cognition.DataPin("label", "Label", "string", "What it did, such as Removed Find the contact"),
				cognition.DataPin("problem", "Problem", "string", "Why it cannot be made; empty when it can"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			nodes, _ := plain(in["nodes"]).([]any)
			conns, _ := plain(in["connections"]).([]any)
			var change workflows.Change
			decode(in["change"], &change)
			id, _ := in["workflow"].(string)
			e := workflows.PlanEdit(id, nodes, conns, change)
			return cognition.Values{"do": plain(e.Do), "undo": plain(e.Undo), "label": e.Label, "problem": e.Problem}, "", nil
		},
	})
}
