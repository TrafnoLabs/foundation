// Package workflowsnodes is the workflows' Cognition nodes (forge 50a-1):
// Expand parameters fills a step's {{ expressions }} for one item, and
// Step catalog lists what a step may run. The engine is the workflows
// app's graphs; these are the parts a blueprint cannot do.
package workflowsnodes

import (
	"encoding/json"
	"slices"
	"sort"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/tools"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
	"github.com/SgtFlame/foundation/backend/features/workflows"
)

// The node types' ids.
const (
	ExpandID     = "workflows.expand"
	StepsID      = "workflows.steps"
	PrepareID    = "workflows.prepare"
	NextID       = "workflows.next"
	NextRunID    = "workflows.nextRun"
	ChainID      = "workflows.chain"
	TestInputID  = "workflows.testInput"
	ParamValueID = "workflows.paramValue"
	TemplatesID  = "workflows.templates"
	DraftID      = "workflows.draft"
	SettleID     = "workflows.settle"
	ReadsID      = "workflows.reads"
	CheckID      = "workflows.check"
	MayConnectID = "workflows.mayConnect"
	CanvasID     = "workflows.canvas"
	EditID       = "workflows.edit"
	RunCanvasID  = "workflows.runCanvas"
	AnswerID     = "workflows.answer"
)

var kinds = []string{livenodes.KindCommand, livenodes.KindAction, livenodes.KindTrigger, livenodes.KindQuery, cognition.KindFunction, cognition.KindAgent, uinodes.KindHandler}

// Contribute registers the nodes; registry is where the tools are, read
// when Step catalog runs.
func Contribute(reg *extensions.Registry) {
	contributeRun(reg)
	contributeSchedule(reg)
	contributeChain(reg)
	contributeTestInput(reg)
	contributeParamValue(reg)
	contributeTemplates(reg)
	contributeDraft(reg)
	contributeFlow(reg)
	contributeCanvas(reg)
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ExpandID, Source: "workflows", Order: 980}, Title: "Expand parameters", Category: "Workflows",
		Description: "Fills a workflow step's parameters for one item: every {{ expression }} in its strings is evaluated over $json (the item), $trigger (the run's trigger data), $node[\"Name\"].json (an earlier step's output), $now, $today and $vars, with the expression language's functions and addDays, addHours, formatDate, slug, firstName, pluck and default. A string that is one expression keeps the value's type (a number, a list). An expression that fails keeps its text and is listed in problems, so the step can fail with a reason rather than run with a guess.",
		Example:     "Expand parameters of a Create task step with the form submission as the item, into Call tool's args",
		Tags:        []string{"workflows", "expression", "template", "variables"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "params", Name: "Parameters", Type: cognition.Any, Description: "The step's parameters as the workflow holds them"},
				{ID: "item", Name: "Item", Type: cognition.Any, Optional: true, Description: "The item it runs on: $json"},
				{ID: "trigger", Name: "Trigger", Type: cognition.Any, Optional: true, Description: "The run's trigger data: $trigger"},
				{ID: "nodes", Name: "Steps", Type: "json", Optional: true, Description: "Earlier steps' outputs by name, each {json, items}: $node"},
				{ID: "vars", Name: "Variables", Type: "json", Optional: true, Description: "The workflow's variables: $vars"},
				{ID: "now", Name: "Now", Type: "string", Optional: true, Description: "The time it runs at, RFC 3339; the clock when empty"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("value", "Value", cognition.Any, "The parameters with every expression's value in place"),
				cognition.DataPin("problems", "Problems", "json", "The expressions that failed, each {path, message}"),
				cognition.DataPin("ok", "OK", "bool", "Whether every expression was evaluated"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			c := workflows.Context{JSON: in["item"], Trigger: in["trigger"], Nodes: object(in["nodes"]), Vars: object(in["vars"])}
			if s, _ := in["now"].(string); s != "" {
				if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
					c.Now = t
				}
			}
			v, problems := workflows.Expand(plain(in["params"]), c)
			list := make([]any, len(problems))
			for i, p := range problems {
				list[i] = map[string]any{"path": p.Path, "message": p.Message}
			}
			return cognition.Values{"value": v, "problems": list, "ok": len(problems) == 0}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: StepsID, Source: "workflows", Order: 981}, Title: "Step catalog", Category: "Workflows",
		Description: "What a workflow's steps may run, as the run's principal may: the built-in steps (Set fields, Filter, IF, Delay, Stop and fail, Do nothing), then each installed app's tools and the record writes, by app; the triggers a workflow may start from; and the installed apps' roles a workflow may be given. Each step has its id, title, description, app, effect, the input schema its parameters fill, its outputs (IF's true and false) and whether it runs per item.",
		Example:     "Step catalog into the step picker's list, grouped by app",
		Tags:        []string{"workflows", "tools", "catalog"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			Out: []cognition.Pin{
				cognition.DataPin("steps", "Steps", "json", "The steps, built-ins first"),
				cognition.DataPin("triggers", "Triggers", "json", "The triggers"),
				cognition.DataPin("functions", "Functions", "json", "The functions expressions may call beyond the language's own, each {name, signature, description, example}"),
				cognition.DataPin("roles", "Roles", "json", "The app roles a workflow may be given when it is published, each {id (<app>:<role>), title, description, warning}"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			return cognition.Values{
				"roles":     plain(rolesOf(x.Principal)),
				"steps":     plain(workflows.Catalog(tools.Available(reg, x.ServiceArgs))),
				"triggers":  plain(workflows.Triggers),
				"functions": plain(workflows.Functions),
			}, "", nil
		},
	})
}

func contributeRun(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PrepareID, Source: "workflows", Order: 982}, Title: "Prepare step",
		Category:    "Workflows",
		Description: "Gets one step of a run ready: finds the node in the workflow's published snapshot, fills its parameters once per item (Expand parameters over the item, the trigger, earlier steps' outputs by name, the variables and the clock), and, for a built-in step or the trigger, runs it at once and gives its items per output, how long to wait before the next steps and why the run fails when it does. A tool's step comes out as calls, one per item, for the graph to make.",
		Example:     "Prepare step in workflows-runStep, then Call graph per call when builtin is false",
		Tags:        []string{"workflows", "run", "expression"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "snapshot", Name: "Snapshot", Type: "json", Description: "The workflow's published version the run uses"},
				cognition.DataPin("node", "Node", "string", "The step's node id"),
				{ID: "items", Name: "Items", Type: cognition.Any, Optional: true, Description: "The items it runs on"},
				{ID: "inputs", Name: "Inputs", Type: cognition.Any, Optional: true, Description: "A Merge's items, a list per branch, in place of items"},
				{ID: "refs", Name: "Held items", Type: cognition.Any, Optional: true, Description: "Where its items are held when a loop or a merge gives them, as Settle step's next has them; in place of items"},
				{ID: "held", Name: "Held", Type: cognition.Any, Optional: true, Description: "The wfHold records refs name"},
				{ID: "steps", Name: "Steps so far", Type: cognition.Any, Optional: true, Description: "The run's wfStep records, for $node"},
				{ID: "trigger", Name: "Trigger", Type: cognition.Any, Optional: true, Description: "The run's trigger data"},
				{ID: "vars", Name: "Variables", Type: "json", Optional: true, Description: "The workflow's variables"},
				{ID: "now", Name: "Now", Type: "string", Optional: true, Description: "The time it runs at, RFC 3339"},
				{ID: "stepId", Name: "Step id", Type: "string", Optional: true, Description: "The step's id in its run, which the runs of Run another workflow take theirs from; left out in a test, which runs none"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("found", "Found", "bool", "Whether the snapshot has the node"),
				cognition.DataPin("items", "Items", "json", "The items it ran on, those held read"),
				cognition.DataPin("missing", "Not there yet", "bool", "Whether items it refers to are not held yet: try again"),
				cognition.DataPin("step", "Step", "json", "The node: {id, name, kind, action, params, retries}"),
				cognition.DataPin("builtin", "Built-in", "bool", "Whether it was run here (a built-in step or the trigger)"),
				cognition.DataPin("calls", "Calls", "json", "The calls a tool's step makes, each {index, item, args, problems}"),
				cognition.DataPin("problem", "Problem", "string", "The first expression that failed, when one did"),
				cognition.DataPin("outputs", "Outputs", "json", "A built-in step's items per output"),
				cognition.DataPin("delayMinutes", "Delay", "number", "Minutes to wait before the next steps"),
				cognition.DataPin("failed", "Failed", "string", "Why a built-in step failed the run; empty when it did not"),
				cognition.DataPin("runs", "Runs", "json", "The runs Run another workflow starts, each {id, workflow, trigger, item, no, of}; none for any other step"),
				cognition.DataPin("wait", "Wait", "bool", "Whether the step waits for those runs, which settle it when they end"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var snap workflows.Snapshot
			decode(in["snapshot"], &snap)
			id, _ := in["node"].(string)
			n, found := snap.Find(id)
			out := cognition.Values{"found": found, "step": plain(n), "builtin": false, "calls": []any{}, "problem": "", "outputs": []any{}, "delayMinutes": 0.0, "failed": "", "items": []any{}, "missing": false, "runs": []any{}, "wait": false}
			if !found {
				out["failed"] = "the workflow's version has no step " + id
				return out, "", nil
			}
			items, _ := plain(in["items"]).([]any)
			var inputs [][]any
			var refs []workflows.Ref
			decode(in["inputs"], &inputs)
			decode(in["refs"], &refs)
			out["missing"] = false
			if len(refs) > 0 {
				var held []workflows.Hold
				decode(in["held"], &held)
				var ok bool
				if inputs, ok = workflows.ReadHeld(refs, held); !ok {
					out["items"], out["missing"], out["failed"] = []any{}, true, "its items are not there yet"
					return out, "", nil
				}
			}
			if len(inputs) > 0 {
				items = slices.Concat(inputs...)
			} else {
				inputs = [][]any{items}
			}
			if items == nil {
				items = []any{}
			}
			out["items"] = items
			steps, _ := plain(in["steps"]).([]any)
			c := workflows.Context{Trigger: plain(in["trigger"]), Nodes: workflows.Outputs(steps), Vars: object(in["vars"])}
			if s, _ := in["now"].(string); s != "" {
				if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
					c.Now = t
				}
			}
			calls := workflows.Prepare(n, items, c)
			out["calls"] = plain(calls)
			for _, call := range calls {
				if len(call.Problems) > 0 {
					out["problem"] = call.Problems[0].Path + ": " + call.Problems[0].Message
					break
				}
			}
			if stepID, _ := in["stepId"].(string); stepID != "" && n.Action == workflows.StepCall {
				runs, wait, outputs, failed := workflows.CallsOf(stepID, calls)
				out["builtin"], out["failed"] = true, failed
				if failed == "" {
					out["runs"], out["wait"], out["outputs"] = plain(runs), wait, plain(outputs)
				}
				return out, "", nil
			}
			if workflows.IsBuiltin(n.Action) || n.Kind == "trigger" {
				o := workflows.RunStep(n, items, inputs, c)
				out["builtin"], out["outputs"], out["delayMinutes"], out["failed"] = true, plain(o.Outputs), o.DelayMinutes, o.Failed
				if out["outputs"] == nil {
					out["outputs"] = []any{}
				}
			}
			return out, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: NextID, Source: "workflows", Order: 983}, Title: "Next steps",
		Category:    "Workflows",
		Description: "The steps that follow a step of a run: for each connection from one of its outputs that holds items, the next node with those items and the id its job and record take, made from the step that leads to it, so a step run again enqueues nothing new.",
		Example:     "Next steps into workflows.execution.stepDone's next",
		Tags:        []string{"workflows", "run"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "snapshot", Name: "Snapshot", Type: "json", Description: "The workflow's published version the run uses"},
				cognition.DataPin("execution", "Execution", "string", "The run's id"),
				cognition.DataPin("step", "Step", "string", "This step's id"),
				cognition.DataPin("node", "Node", "string", "This step's node id"),
				{ID: "outputs", Name: "Outputs", Type: cognition.Any, Description: "Its items per output"},
			},
			Out: []cognition.Pin{cognition.DataPin("next", "Next", "json", "The steps to run, each {id, node, items}")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var snap workflows.Snapshot
			decode(in["snapshot"], &snap)
			var outputs [][]any
			decode(in["outputs"], &outputs)
			e, _ := in["execution"].(string)
			s, _ := in["step"].(string)
			n, _ := in["node"].(string)
			return cognition.Values{"next": plain(workflows.Following(snap, e, s, n, outputs))}, "", nil
		},
	})
}

func contributeSchedule(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: NextRunID, Source: "workflows", Order: 984}, Title: "Next run time",
		Category:    "Workflows",
		Description: "When a schedule trigger is next due after a time, to the minute, in UTC: every n minutes (aligned to the hour) or hours, or daily or weekly at a time of day in a time zone. A schedule that does not make sense gives no time and a problem saying why.",
		Example:     "Next run time from the trigger's parameters after now, kept as the workflow's nextRunAt",
		Tags:        []string{"workflows", "schedule", "time"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "params", Name: "Schedule", Type: "json", Description: "The schedule trigger's parameters: {every: minutes|hours|daily|weekly, n?, at?, weekday?, zone?}"},
				{ID: "after", Name: "After", Type: "string", Optional: true, Description: "The time it must be after, RFC 3339; the clock when empty"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("next", "Next", "string", "When it is next due, RFC 3339 in UTC; empty when the schedule does not make sense"),
				cognition.DataPin("problem", "Problem", "string", "What is wrong with the schedule; empty when nothing is"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var s workflows.Schedule
			decode(in["params"], &s)
			after := time.Now()
			if v, _ := in["after"].(string); v != "" {
				if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
					after = t
				}
			}
			next, err := workflows.NextRun(s, after)
			if err != nil {
				return cognition.Values{"next": "", "problem": err.Error()}, "", nil
			}
			return cognition.Values{"next": next.Format(time.RFC3339), "problem": ""}, "", nil
		},
	})
}

func decode(v any, into any) {
	raw, err := json.Marshal(v)
	if err == nil {
		_ = json.Unmarshal(raw, into)
	}
}

// plain is a value as JSON reads it back (maps, lists, float64), so the
// expression language and the graph's other nodes see one shape.
func plain(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if json.Unmarshal(raw, &out) != nil {
		return v
	}
	return out
}

func object(v any) map[string]any {
	m, _ := plain(v).(map[string]any)
	return m
}

func contributeChain(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ChainID, Source: "workflows", Order: 985}, Title: "Step chain",
		Category:    "Workflows",
		Description: "Orders a workflow's steps as the simple view draws them: the trigger, then each step in the order runs reach it, a branch's steps indented under the output they hang from, steps nothing leads to last; each row has the step it follows, its outputs and the variables a field there may insert ($json, $trigger, $node[\"Name\"].json and their fields, with sample values from the samples earlier steps keep).",
		Example:     "Step chain over Query wfNode and Query wfConnection in qry-workflows-chain",
		Tags:        []string{"workflows", "view", "variables"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "nodes", Name: "Steps", Type: cognition.Any, Description: "The workflow's wfNode records"},
				{ID: "connections", Name: "Connections", Type: cognition.Any, Description: "The workflow's wfConnection records"},
			},
			Out: []cognition.Pin{cognition.DataPin("rows", "Rows", "json", "The chain: each {id, name, kind, action, params, depth, after, output, branch, label, outputs, outs, joins, unreached, number, variables, sample}")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			nodes, _ := plain(in["nodes"]).([]any)
			conns, _ := plain(in["connections"]).([]any)
			return cognition.Values{"rows": plain(workflows.Chain(nodes, conns))}, "", nil
		},
	})
}

func contributeTestInput(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: TestInputID, Source: "workflows", Order: 986}, Title: "Test input",
		Category:    "Workflows",
		Description: "What Test step runs one step of a workflow's draft on: the draft as a snapshot, the items the step before it last gave on the output that leads here (the trigger's sample data after the trigger), the earlier steps' samples for $node, and the trigger's data for $trigger; or why it cannot run yet (the step before it is untested, or nothing leads to it).",
		Example:     "Test input into Prepare step in fn-workflows-testStep",
		Tags:        []string{"workflows", "test"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "nodes", Name: "Steps", Type: cognition.Any, Description: "The workflow's wfNode records"},
				{ID: "connections", Name: "Connections", Type: cognition.Any, Description: "The workflow's wfConnection records"},
				cognition.DataPin("node", "Node", "string", "The step to test"),
				{ID: "items", Name: "Items", Type: cognition.Any, Optional: true, Description: "Items to run it on in place of the step before it's sample"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("snapshot", "Snapshot", "json", "The draft, as a snapshot"),
				cognition.DataPin("items", "Items", "json", "The items it runs on"),
				cognition.DataPin("inputs", "Inputs", "json", "A Merge's items, a list per branch"),
				cognition.DataPin("steps", "Steps so far", "json", "The earlier steps' samples, for $node"),
				cognition.DataPin("trigger", "Trigger", "json", "The trigger's sample data, for $trigger"),
				cognition.DataPin("problem", "Problem", "string", "Why it cannot be tested yet; empty when it can"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			nodes, _ := plain(in["nodes"]).([]any)
			conns, _ := plain(in["connections"]).([]any)
			id, _ := in["node"].(string)
			tc := workflows.TestInput(nodes, conns, id)
			if items, ok := plain(in["items"]).([]any); ok && len(items) > 0 {
				tc.Items, tc.Inputs, tc.Problem = items, [][]any{items}, ""
			}
			return cognition.Values{"snapshot": plain(tc.Snapshot), "items": plain(tc.Items), "inputs": plain(tc.Inputs), "steps": plain(tc.Steps), "trigger": plain(tc.Trigger), "problem": tc.Problem}, "", nil
		},
	})
}

func contributeParamValue(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ParamValueID, Source: "workflows", Order: 987}, Title: "Parameter value",
		Category:    "Workflows",
		Description: "What a step's settings keep for a field a person typed in, by the field's JSON Schema type: a boolean as a boolean; text with a {{ expression }} as it is; for a number, list or object, the JSON value when the text is one, else the text as one {{ expression }} so it keeps its type when the step runs; empty text as nothing, which takes the field out.",
		Example:     "Parameter value before merging a field into a wfNode's params",
		Tags:        []string{"workflows", "settings"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "value", Name: "Value", Type: cognition.Any, Optional: true, Description: "What was typed or chosen"},
				cognition.DataPin("type", "Type", "string", "The field's JSON Schema type: string, number, integer, boolean, object or array"),
			},
			Out: []cognition.Pin{
				{ID: "value", Name: "Value", Type: cognition.Any, Description: "What to keep; nothing to take the field out"},
				cognition.DataPin("empty", "Empty", "bool", "Whether the field is taken out"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			typ, _ := in["type"].(string)
			v := workflows.ParamValue(plain(in["value"]), typ)
			return cognition.Values{"value": v, "empty": v == nil}, "", nil
		},
	})
}

func contributeTemplates(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: TemplatesID, Source: "workflows", Order: 988}, Title: "Workflow templates",
		Category:    "Workflows",
		Description: "The built-in workflow templates, each {id, title, description, apps, trigger, steps, fill}: the trigger and steps as {name, action, output, params, sample}, steps in order each following the one before by its output, and fill the settings a person must fill in (\"<step>: <field>\"). Given an id, also that one template, or nothing for an unknown id.",
		Example:     "Workflow templates listing the templates for the app's New from a template menu",
		Tags:        []string{"workflows", "templates"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "id", Name: "Id", Type: "string", Optional: true, Description: "A template's id, for template"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("templates", "Templates", "json", "Every template, in the order to list them"),
				{ID: "template", Name: "Template", Type: "json", Description: "The template with that id; nothing when there is none"},
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			id, _ := in["id"].(string)
			list := workflows.TemplateList()
			var one any
			for _, t := range list {
				if m, ok := t.(map[string]any); ok && id != "" && m["id"] == id {
					one = m
				}
			}
			return cognition.Values{"templates": list, "template": one}, "", nil
		},
	})
}

// rolesOf are the roles of the apps installed in p's tenant that a person
// may give an agent: not those an app holds or grants itself.
func rolesOf(p features.Principal) []workflows.Role {
	out := []workflows.Role{}
	pol := authz.Installed()
	if pol == nil {
		return out
	}
	all, err := pol.Roles()
	if err != nil {
		return out
	}
	for _, r := range all {
		if r.App == "" || r.TenantID != p.TenantID || r.ByApp {
			continue
		}
		out = append(out, workflows.Role{ID: r.App + ":" + r.AppRole, Title: r.Name, Description: r.Description, Warning: r.AgentWarning})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func contributeDraft(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: DraftID, Source: "workflows", Order: 989}, Title: "Plan workflow draft",
		Category:    "Workflows",
		Description: "Checks a whole workflow described at once and gives the commands that make it, for Send commands together. It holds each step to what the run's principal may run and to its settings (names, choices, expressions that can be read, steps read by name that come before), the order of the steps, and the roles. Problems names everything wrong, and then there are no commands; Fill names the required settings left empty, which a person fills in. It makes nothing itself.",
		Example:     "Plan workflow draft of {name: \"Welcome\", trigger: {action: \"trigger.form\"}, steps: [{name: \"Make the task\", action: \"tasks.create\"}]}, then Send commands together",
		Tags:        []string{"workflows", "check", "automation"},
		Kinds:       kinds,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.DataPin("id", "Id", "string", "The new workflow's id (New id)"),
				{ID: "draft", Name: "Draft", Type: "json", Description: "{name, description?, trigger: {action, name?, params?}, steps: [{name, action, params?, after?, output?}], roles?}"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("ok", "OK", "bool", "Whether it can be made"),
				cognition.DataPin("problems", "Problems", "json", "Everything wrong with it, each a sentence"),
				cognition.DataPin("fill", "Fill", "json", "The required settings left empty, each \"<step>: <field>\""),
				cognition.DataPin("commands", "Commands", "json", "What makes it, in order: [{command, target, args}]; none when it has problems"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			id, _ := in["id"].(string)
			var d workflows.Draft
			raw, err := json.Marshal(in["draft"])
			if err == nil {
				err = json.Unmarshal(raw, &d)
			}
			var p workflows.DraftPlan
			if err != nil {
				p = workflows.DraftPlan{Problems: []string{"the workflow cannot be read: " + err.Error()}, Fill: []string{}, Commands: []workflows.DraftCommand{}}
			} else {
				p = workflows.PlanDraft(d, id, workflows.Catalog(tools.Available(reg, x.ServiceArgs)), rolesOf(x.Principal))
			}
			return cognition.Values{"ok": len(p.Problems) == 0, "problems": plain(p.Problems), "fill": plain(p.Fill), "commands": plain(p.Commands)}, "", nil
		},
	})
}
