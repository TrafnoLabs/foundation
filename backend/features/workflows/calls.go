package workflows

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// Workflows that run others (forge 50c-4). The step Run another workflow
// starts a run of it for each item and, unless told not to, waits: the
// step stays under way in its run's Flow until the last of those runs
// ends, and Answer then settles it with what they gave. Nothing holds a
// job or a process open while they go on.

// StepCall is Run another workflow.
const StepCall = "wf.call"

// MaxCalls is how many runs one step starts at once.
const MaxCalls = 200

// HeldResult is the key a run holds what it gives under, for the step that
// waits for it.
const HeldResult = "result"

// RunCall is a run a step starts.
type RunCall struct {
	ID       string `json:"id"`
	Workflow string `json:"workflow"`
	Trigger  any    `json:"trigger"` // what it starts with
	Item     any    `json:"item"`    // the item it is for
	No       int    `json:"no"`      // its place among the step's runs
	Of       int    `json:"of"`      // how many the step starts
}

// CallsOf gives the runs a Run another workflow step starts, whether it
// waits for them, and what it gives when it does not: its items, each with
// the id of its run.
func CallsOf(step string, calls []Call) (runs []RunCall, wait bool, outputs [][]any, failed string) {
	if len(calls) > MaxCalls {
		return nil, false, nil, fmt.Sprintf("it would start %d runs, and one step starts at most %d: put a Loop over items before it", len(calls), MaxCalls)
	}
	if len(calls) == 0 {
		return nil, false, [][]any{{}}, ""
	}
	noWait, _ := arg(calls[0].Args, "noWait").(bool)
	items := []any{}
	for i, c := range calls {
		if len(c.Problems) > 0 {
			return nil, false, nil, fmt.Sprintf("%s: %s", c.Problems[0].Path, c.Problems[0].Message)
		}
		data := arg(c.Args, "data")
		switch v := data.(type) {
		case nil:
			data = c.Item
		case string:
			if strings.TrimSpace(v) == "" {
				data = c.Item
			}
		case map[string]any:
			if len(v) == 0 {
				data = c.Item
			}
		}
		if _, ok := data.(map[string]any); !ok {
			data = map[string]any{"value": data}
		}
		r := RunCall{ID: callID(step, i), Workflow: str(arg(c.Args, "workflow")), Trigger: data, Item: c.Item, No: i, Of: len(calls)}
		runs = append(runs, r)
		item := map[string]any{}
		if m, ok := c.Item.(map[string]any); ok {
			for k, v := range m {
				item[k] = v
			}
		}
		item["run"] = r.ID
		items = append(items, item)
	}
	return runs, !noWait, [][]any{items}, ""
}

// callID is a run's id made from the step that starts it, the same each
// time and short however deep workflows run each other.
func callID(step string, no int) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s/%d", step, no)))
	return "c" + hex.EncodeToString(h[:12])
}

// Answered is what a waiting step comes to once its runs have ended.
type Answered struct {
	// Ready is whether they all have, and the step still waits
	Ready bool `json:"ready"`
	// Step is workflows.execution.stepDone's step
	Step map[string]any `json:"step"`
}

// Answer settles the step of run that waited for runs (wfExecution
// records, each with its callerNo and callerOf): it gives what they gave
// (held, their wfHold records of HeldResult) in the order of its items, or
// fails with the first that did not succeed.
func Answer(run map[string]any, step string, runs, held []any) Answered {
	var f Flow
	var s Snapshot
	if str(run["status"]) != "running" || !into(run["flow"], &f) || !into(run["snapshot"], &s) {
		return Answered{}
	}
	at, waits := f.Live[step]
	if !waits || len(runs) == 0 {
		return Answered{}
	}
	called := []map[string]any{}
	for _, v := range runs {
		m, ok := v.(map[string]any)
		if !ok || str(m["status"]) == "running" {
			return Answered{}
		}
		called = append(called, m)
	}
	if of, _ := toFloat(called[0]["callerOf"]); len(called) < int(of) {
		return Answered{}
	}
	sort.SliceStable(called, func(i, j int) bool {
		a, _ := toFloat(called[i]["callerNo"])
		b, _ := toFloat(called[j]["callerNo"])
		return a < b
	})
	n, _ := s.Find(at.Node)
	out := map[string]any{"id": step, "node": at.Node, "name": nameOf(n), "action": n.Action, "attempt": 1.0, "status": "succeeded"}
	input, given := []any{}, []any{}
	started := ""
	for _, c := range called {
		input = append(input, c["callerItem"])
		if t := str(c["startedAt"]); started == "" || t < started {
			started = t
		}
		if st := str(c["status"]); st != "succeeded" && out["error"] == nil {
			name, _, _ := strings.Cut(str(c["label"]), " · ")
			out["status"] = "failed"
			out["error"] = fmt.Sprintf("%s: %s was cancelled", nameOf(n), name)
			if st != "cancelled" {
				out["error"] = fmt.Sprintf("%s: %s failed: %s", nameOf(n), name, str(c["error"]))
			}
		}
		given = append(given, resultOf(recordID(c), held)...)
	}
	out["input"], out["startedAt"], out["output"] = input, started, []any{given}
	if out["status"] == "failed" {
		out["output"] = []any{}
	}
	return Answered{Ready: true, Step: out}
}

// resultOf are the items a run held as what it gives.
func resultOf(run string, held []any) []any {
	type lot struct {
		order float64
		items []any
	}
	lots := []lot{}
	for _, v := range held {
		m, _ := v.(map[string]any)
		if str(m["execution"]) != run || str(m["key"]) != HeldResult {
			continue
		}
		o, _ := toFloat(m["order"])
		items, _ := m["items"].([]any)
		lots = append(lots, lot{o, items})
	}
	sort.SliceStable(lots, func(i, j int) bool { return lots[i].order < lots[j].order })
	out := []any{}
	for _, l := range lots {
		out = append(out, l.items...)
	}
	return out
}
