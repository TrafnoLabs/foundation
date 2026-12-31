package workflowsnodes

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/workflows"
)

// contributeFlow registers what runs with branches that meet and loops
// need, and what checks a workflow's shape (forge 50c-1).
func contributeFlow(reg *extensions.Registry) {
	records := []cognition.Pin{
		{ID: "nodes", Name: "Steps", Type: cognition.Any, Description: "The workflow's wfNode records"},
		{ID: "connections", Name: "Connections", Type: cognition.Any, Description: "The workflow's wfConnection records"},
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SettleID, Source: "workflows", Order: 990}, Title: "Settle step",
		Category:    "Workflows",
		Description: "Moves a run on from a step that succeeded: the steps to run next, each with its items or where they are held and how long it waits; the items to hold for a merge or a loop, a wfHold record each; and the run's flow after it (the steps under way, the merges waiting for branches, the loops going round, and how often each step ran and how many items it gave). A merge goes on once nothing under way can still reach it, and a loop's next round starts once nothing of the round before is left. Used inside workflows.execution.stepDone, so two steps that settle at once are decided one after the other.",
		Example:     "Settle step on the run's flow in workflows.execution.stepDone, then enqueue each of next",
		Tags:        []string{"workflows", "run", "merge", "loop"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "snapshot", Name: "Snapshot", Type: "json", Optional: true, Description: "The workflow's published version the run uses"},
				cognition.DataPin("execution", "Execution", "string", "The run's id"),
				{ID: "flow", Name: "Flow", Type: "json", Optional: true, Description: "The run's flow so far"},
				cognition.DataPin("step", "Step", "string", "The id of the step that settles"),
				cognition.DataPin("node", "Node", "string", "Its node id"),
				{ID: "outputs", Name: "Outputs", Type: cognition.Any, Optional: true, Description: "Its items per output"},
				{ID: "delayMinutes", Name: "Delay", Type: "number", Optional: true, Description: "Minutes it asked to wait before what follows"},
				{ID: "now", Name: "Now", Type: "string", Optional: true, Description: "The time, RFC 3339"},
				{ID: "failed", Name: "Failed", Type: "bool", Optional: true, Description: "The step failed, which ends the run: nothing follows, and the flow only notes it"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("next", "Next", "json", "The steps to run, each {id, node, items, refs?, delayMinutes?}"),
				cognition.DataPin("holds", "Holds", "json", "The items to hold, each {id, key, order, items}"),
				cognition.DataPin("flow", "Flow", "json", "The run's flow after it"),
				cognition.DataPin("open", "Open", "number", "How many steps are under way; the run is over at 0"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var snap workflows.Snapshot
			var flow workflows.Flow
			var outputs [][]any
			decode(in["snapshot"], &snap)
			decode(in["flow"], &flow)
			decode(in["outputs"], &outputs)
			run, _ := in["execution"].(string)
			step, _ := in["step"].(string)
			node, _ := in["node"].(string)
			if failed, _ := in["failed"].(bool); failed {
				f := workflows.FailStep(flow, step, node)
				return cognition.Values{"next": []any{}, "holds": []any{}, "flow": plain(f), "open": float64(len(f.Live))}, "", nil
			}
			delay, _ := plain(in["delayMinutes"]).(float64)
			now := time.Now()
			if s, _ := in["now"].(string); s != "" {
				if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
					now = t
				}
			}
			r := workflows.SettleStep(snap, run, flow, step, node, outputs, delay, now)
			return cognition.Values{"next": plain(r.Next), "holds": plain(r.Holds), "flow": plain(r.Flow), "open": float64(r.Open)}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ReadsID, Source: "workflows", Order: 991}, Title: "What a step reads",
		Category:    "Workflows",
		Description: "The records a step of a run needs before it runs: the ids of the earlier steps its parameters read by name ($node), each as it last ran, and the keys of the items held for it.",
		Example:     "What a step reads into the two queries before Prepare step",
		Tags:        []string{"workflows", "run"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "snapshot", Name: "Snapshot", Type: "json", Optional: true, Description: "The workflow's published version the run uses"},
				cognition.DataPin("node", "Node", "string", "The step's node id"),
				{ID: "flow", Name: "Flow", Type: "json", Optional: true, Description: "The run's flow"},
				{ID: "refs", Name: "Held items", Type: cognition.Any, Optional: true, Description: "Where its items are held, when they are"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("steps", "Steps", "json", "The wfStep ids to read"),
				cognition.DataPin("keys", "Keys", "json", "The keys of the wfHold records to read"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var snap workflows.Snapshot
			var flow workflows.Flow
			var refs []workflows.Ref
			decode(in["snapshot"], &snap)
			decode(in["flow"], &flow)
			decode(in["refs"], &refs)
			id, _ := in["node"].(string)
			n, _ := snap.Find(id)
			return cognition.Values{"steps": plain(workflows.StepsRead(n, flow.Last)), "keys": plain(workflows.HeldKeys(refs))}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: AnswerID, Source: "workflows", Order: 997}, Title: "Answer a waiting step",
		Category:    "Workflows",
		Description: "What a Run another workflow step comes to once every run it waits for has ended: the items they gave, in the order of the step's items, or the failure of the first that did not succeed. ready is false while one still goes on, and when the step no longer waits.",
		Example:     "Answer a waiting step in workflows-runEnded, then workflows.execution.stepDone on its run",
		Tags:        []string{"workflows", "run"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "run", Name: "Run", Type: cognition.Any, Optional: true, Description: "The run that waits, a wfExecution record"},
				cognition.DataPin("step", "Step", "string", "The id of its step that waits"),
				{ID: "runs", Name: "Runs", Type: cognition.Any, Optional: true, Description: "The runs that step started, wfExecution records"},
				{ID: "held", Name: "Held", Type: cognition.Any, Optional: true, Description: "What they gave, their wfHold records of the key result"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("ready", "Ready", "bool", "Whether the step can be settled now"),
				cognition.DataPin("settle", "Settle", "json", "workflows.execution.stepDone's args, {step}"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			run, _ := plain(in["run"]).(map[string]any)
			step, _ := in["step"].(string)
			runs, _ := plain(in["runs"]).([]any)
			held, _ := plain(in["held"]).([]any)
			a := workflows.Answer(run, step, runs, held)
			return cognition.Values{"ready": a.Ready, "settle": plain(map[string]any{"step": a.Step})}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CheckID, Source: "workflows", Order: 992}, Title: "Check workflow",
		Category:    "Workflows",
		Description: "Everything wrong with how a workflow's steps are connected, each with the step it is about: steps that lead round in a ring, a connection from an output its step no longer has, a Switch without cases, and a loop that repeats nothing or whose steps lead out of it or are led into from outside.",
		Example:     "Check workflow before publishing, its messages with the other problems",
		Tags:        []string{"workflows", "check"},
		Kinds:       kinds,
		Pins:        cognition.Pins{In: records, Out: []cognition.Pin{cognition.DataPin("problems", "Problems", "json", "Each {node, message}; none when all is well")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			return cognition.Values{"problems": plain(workflows.Check(draftOf(in)))}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: MayConnectID, Source: "workflows", Order: 993}, Title: "May connect steps",
		Category:    "Workflows",
		Description: "Why an output of one step may not lead to another, or nothing when it may: a step that is gone, the trigger, the step itself, a connection that is there already, an output it does not have, or a way that would lead round in a ring.",
		Example:     "May connect steps in workflows.connect",
		Tags:        []string{"workflows", "check"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: append(append([]cognition.Pin{}, records...),
				cognition.DataPin("from", "From", "string", "The step it leaves"),
				cognition.Pin{ID: "output", Name: "Output", Type: "number", Optional: true, Description: "Which of its outputs, 0 when left out"},
				cognition.DataPin("to", "To", "string", "The step it leads to")),
			Out: []cognition.Pin{cognition.DataPin("problem", "Problem", "string", "Why not; empty when it may")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			from, _ := in["from"].(string)
			to, _ := in["to"].(string)
			o, _ := plain(in["output"]).(float64)
			return cognition.Values{"problem": workflows.MayConnect(draftOf(in), from, int(o), to)}, "", nil
		},
	})
}

func draftOf(in cognition.Values) workflows.Snapshot {
	nodes, _ := plain(in["nodes"]).([]any)
	conns, _ := plain(in["connections"]).([]any)
	s, _ := workflows.DraftSnapshot(nodes, conns)
	return s
}
