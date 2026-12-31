package workflows

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// Run is the part of a run (forge 50a-2) that blueprints cannot do well:
// filling a step's parameters for each of its items, running the built-in
// steps, and working out which steps follow and with which items. The
// runStep job graph calls these through the workflows nodes; everything
// with an effect (the tool calls, the step's record, the next jobs) stays
// in the graphs.

// Node is a step as a workflow's published snapshot holds it.
type Node struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Kind    string         `json:"kind"`
	Action  string         `json:"action"`
	Params  map[string]any `json:"params"`
	Retries *float64       `json:"retries"`
}

// Connection is one edge of a published snapshot: what Output of From
// gives goes to To.
type Connection struct {
	From   string `json:"from"`
	Output int    `json:"output"`
	To     string `json:"to"`
}

// Snapshot is a workflow's published version.
type Snapshot struct {
	Version     int          `json:"version"`
	Nodes       []Node       `json:"nodes"`
	Connections []Connection `json:"connections"`
}

// Find gives the node with id.
func (s Snapshot) Find(id string) (Node, bool) {
	for _, n := range s.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return Node{}, false
}

// Trigger gives the snapshot's trigger node.
func (s Snapshot) Trigger() (Node, bool) {
	for _, n := range s.Nodes {
		if n.Kind == "trigger" {
			return n, true
		}
	}
	return Node{}, false
}

// Call is one call a step makes: its parameters filled for one item.
type Call struct {
	Index    int       `json:"index"`
	Item     any       `json:"item"`
	Args     any       `json:"args"`
	Problems []Problem `json:"problems"`
}

// Prepare fills a step's parameters once per item (a step that is not per
// item, such as Delay, reads the first item's). With no items a step still
// runs once, on an empty item.
func Prepare(n Node, items []any, c Context) []Call {
	if len(items) == 0 {
		items = []any{map[string]any{}}
	}
	calls := make([]Call, len(items))
	for i, item := range items {
		c.JSON = item
		var params any = n.Params
		if params == nil {
			params = map[string]any{}
		}
		args, problems := Expand(params, c)
		calls[i] = Call{Index: i, Item: item, Args: args, Problems: problems}
	}
	return calls
}

// Outcome is what a built-in step gives: items per output (by index),
// how long to wait before the next steps, and why the run fails when it
// does.
type Outcome struct {
	Outputs      [][]any `json:"outputs"`
	DelayMinutes float64 `json:"delayMinutes"`
	Failed       string  `json:"failed"`
}

// IsBuiltin is whether action is run by RunBuiltin rather than as a tool:
// a built-in step or a trigger (whose items pass on as they are).
func IsBuiltin(action string) bool {
	if _, ok := Builtin(action); ok {
		return true
	}
	return strings.HasPrefix(action, "trigger.")
}

// RunBuiltin runs a built-in step or a trigger over its calls.
func RunBuiltin(action string, calls []Call) Outcome {
	for _, c := range calls {
		if len(c.Problems) > 0 {
			return Outcome{Failed: fmt.Sprintf("%s: %s", c.Problems[0].Path, c.Problems[0].Message)}
		}
	}
	items := func() []any {
		out := make([]any, len(calls))
		for i, c := range calls {
			out[i] = c.Item
		}
		return out
	}
	switch action {
	case StepSet:
		out := make([]any, len(calls))
		for i, c := range calls {
			args, _ := c.Args.(map[string]any)
			fields, _ := args["fields"].(map[string]any)
			item := map[string]any{}
			if keep, _ := args["keepOnly"].(bool); !keep {
				if m, ok := c.Item.(map[string]any); ok {
					for k, v := range m {
						item[k] = v
					}
				}
			}
			for k, v := range fields {
				item[k] = v
			}
			out[i] = item
		}
		return Outcome{Outputs: [][]any{out}}
	case StepFilter:
		kept := []any{}
		for _, c := range calls {
			if truthy(arg(c.Args, "keep")) {
				kept = append(kept, c.Item)
			}
		}
		return Outcome{Outputs: [][]any{kept}}
	case StepIf:
		yes, no := []any{}, []any{}
		for _, c := range calls {
			if truthy(arg(c.Args, "condition")) {
				yes = append(yes, c.Item)
			} else {
				no = append(no, c.Item)
			}
		}
		return Outcome{Outputs: [][]any{yes, no}}
	case StepDelay:
		m, _ := toFloat(arg(calls[0].Args, "minutes"))
		if m < 1 || m > 43200 {
			return Outcome{Failed: fmt.Sprintf("Delay waits 1 to 43200 minutes, not %v", arg(calls[0].Args, "minutes"))}
		}
		return Outcome{Outputs: [][]any{items()}, DelayMinutes: m}
	case StepStop:
		msg, _ := arg(calls[0].Args, "message").(string)
		if strings.TrimSpace(msg) == "" {
			msg = "the workflow stopped"
		}
		return Outcome{Failed: msg}
	case StepCall:
		return Outcome{Failed: "a test does not run another workflow. Run this one once, open the run and press Use as sample under what this step gave"}
	case StepNoop:
		return Outcome{Outputs: [][]any{items()}}
	}
	if strings.HasPrefix(action, "trigger.") {
		return Outcome{Outputs: [][]any{items()}}
	}
	if o, ok := runLists(action, calls); ok {
		return o
	}
	return Outcome{Failed: fmt.Sprintf("%s is not a built-in step", action)}
}

// Next is a step to run next: its job's id (made from the step that leads
// to it, so running a step again enqueues nothing new), its node and the
// items it gets.
type Next struct {
	ID    string `json:"id"`
	Node  string `json:"node"`
	Items []any  `json:"items"`
	// Refs are the items when they are held (a loop's round, a merge)
	Refs []Ref `json:"refs,omitempty"`
	// DelayMinutes is how long this step waits before it runs
	DelayMinutes float64 `json:"delayMinutes,omitempty"`
}

// Following gives the steps that follow node's outputs that hold items;
// an output with no items ends that branch.
func Following(s Snapshot, execution, step, node string, outputs [][]any) []Next {
	next := []Next{}
	for _, c := range s.Connections {
		if c.From != node || c.Output < 0 || c.Output >= len(outputs) || len(outputs[c.Output]) == 0 {
			continue
		}
		next = append(next, Next{ID: StepID(execution, step+"/"+c.To+"/"+fmt.Sprint(c.Output)), Node: c.To, Items: outputs[c.Output]})
	}
	return next
}

// StepID is a step's (and its job's) id within a run: the execution's id
// and a short hash of what leads to it, so it is a record id and a job id
// at once and the same each time it is worked out.
func StepID(execution, from string) string {
	h := sha256.Sum256([]byte(from))
	return fmt.Sprintf("%s-%s", execution, hex.EncodeToString(h[:6]))
}

// Outputs gives the $node map for expressions from a run's steps so far:
// each step's last output by its name, {json: its first item, items}.
// Steps are wfStep records (name, output: a list of lists, finishedAt).
func Outputs(steps []any) map[string]any {
	out := map[string]any{}
	at := map[string]string{}
	for _, s := range steps {
		m, ok := s.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		when, _ := m["finishedAt"].(string)
		if name == "" || when < at[name] {
			continue
		}
		items := []any{}
		if lists, ok := m["output"].([]any); ok {
			for _, l := range lists {
				if xs, ok := l.([]any); ok {
					items = append(items, xs...)
				}
			}
		}
		var first any = map[string]any{}
		if len(items) > 0 {
			first = items[0]
		}
		out[name] = map[string]any{"json": first, "items": items}
		at[name] = when
	}
	return out
}

func arg(args any, k string) any {
	m, _ := args.(map[string]any)
	return m[k]
}

func truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return t != "" && t != "false" && t != "0"
	case float64:
		return t != 0
	case int:
		return t != 0
	case nil:
		return false
	}
	return true
}

// asNumber is toFloat for text that is a number and nothing else.
func asNumber(v any) (float64, bool) {
	if t, ok := v.(string); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	}
	return toFloat(v)
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case string:
		var f float64
		_, err := fmt.Sscan(t, &f)
		return f, err == nil
	}
	return 0, false
}

// RunStep runs a built-in step or the trigger on its items; inputs are a
// Merge's, a list per branch.
func RunStep(n Node, items []any, inputs [][]any, c Context) Outcome {
	action := n.Action
	if n.Kind == "trigger" {
		action = TriggerManual
	}
	calls := Prepare(n, items, c)
	o := RunBuiltin(action, calls)
	if action == StepMerge && o.Failed == "" {
		args, _ := calls[0].Args.(map[string]any)
		return RunMerge(args, inputs)
	}
	return o
}
