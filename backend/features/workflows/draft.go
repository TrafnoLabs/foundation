package workflows

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Draft is a whole workflow as somebody describes it at once (forge
// 099-131): a chat that automates something with fixed steps, which need
// no model when they run. PlanDraft checks it and says which commands
// make it, all in one commit.
type Draft struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Trigger     DraftStep   `json:"trigger"`
	Steps       []DraftStep `json:"steps"`
	// Roles are the app roles its steps need, each <app>:<role>, given to
	// its agent when a person publishes it
	Roles []string `json:"roles"`
}

// DraftStep is the trigger or a step of a Draft. A step follows After, a
// step's name before it in the list, by Output (0, the first: IF's true;
// 1: IF's false); left out, it follows the one before it.
type DraftStep struct {
	Name   string         `json:"name"`
	Action string         `json:"action"`
	After  string         `json:"after"`
	Output int            `json:"output"`
	Params map[string]any `json:"params"`
}

// Role is an app role a workflow may be given at publishing.
type Role struct {
	ID          string `json:"id"` // <app>:<role>
	Title       string `json:"title"`
	Description string `json:"description"`
	// Warning is what the person giving it to an agent is told
	Warning string `json:"warning,omitempty"`
}

// DraftCommand is one command that makes a part of a drafted workflow.
type DraftCommand struct {
	Command string         `json:"command"`
	Target  string         `json:"target"`
	Args    map[string]any `json:"args"`
}

// DraftPlan is what PlanDraft makes of a Draft: every problem it has, or
// the commands that make it and what a person must still fill in.
type DraftPlan struct {
	Problems []string       `json:"problems"`
	Fill     []string       `json:"fill"` // "<step>: <field>"
	Commands []DraftCommand `json:"commands"`
}

// maxDraftSteps keeps a drafted workflow one that a person can look over.
const maxDraftSteps = 50

var nodeRef = regexp.MustCompile(`\$node\[\s*["']([^"']+)["']\s*\]`)

// PlanDraft checks d against what its steps may run (the catalog, as the
// caller may) and the roles there are, and gives the commands that make it
// as the workflow id. It names every problem at once, so whoever wrote the
// draft can put them all right.
func PlanDraft(d Draft, id string, catalog []Step, roles []Role) DraftPlan {
	p := DraftPlan{Problems: []string{}, Fill: []string{}, Commands: []DraftCommand{}}
	bad := func(format string, args ...any) { p.Problems = append(p.Problems, fmt.Sprintf(format, args...)) }

	name := strings.TrimSpace(d.Name)
	if name == "" {
		bad("name the workflow")
	}
	if len(d.Steps) == 0 {
		bad("give it at least one step")
	}
	if len(d.Steps) > maxDraftSteps {
		bad("it has %d steps; keep it to %d", len(d.Steps), maxDraftSteps)
	}
	trig := d.Trigger
	if strings.TrimSpace(trig.Name) == "" {
		trig.Name = "Trigger"
	}
	if trig.Params == nil {
		trig.Params = map[string]any{}
	}
	i := slices.IndexFunc(Triggers, func(s Step) bool { return s.ID == trig.Action })
	switch {
	case trig.Action == TriggerSequence:
		bad("a sales sequence's workflow is made with its sequence, in Go to market")
	case i < 0:
		bad("%q is not a trigger; use one of %s", trig.Action, strings.Join(idsOf(Triggers), ", "))
	}

	type placed struct {
		id   string
		step Step
	}
	at := map[string]placed{trig.Name: {id: id + "-t"}}
	if i >= 0 {
		at[trig.Name] = placed{id: id + "-t", step: Triggers[i]}
		checkParams(&p, trig, Triggers[i], nil)
	}
	set := map[string]any{"name": trig.Name, "params": trig.Params}
	p.Commands = append(p.Commands,
		DraftCommand{"workflows.workflow.create", id, map[string]any{"name": name, "description": strings.TrimSpace(d.Description), "trigger": trig.Action}},
		DraftCommand{"record.update", id + "-t", map[string]any{"entity": "wfNode", "set": set}})

	before, names, taken := trig.Name, []string{trig.Name}, map[string]string{}
	for n, s := range d.Steps {
		s.Name = strings.TrimSpace(s.Name)
		if s.Name == "" {
			bad("step %d has no name", n+1)
			continue
		}
		if _, twice := at[s.Name]; twice {
			bad("two steps are called %s: names must differ, since later steps read outputs by name", s.Name)
			continue
		}
		if s.Params == nil {
			s.Params = map[string]any{}
		}
		k := slices.IndexFunc(catalog, func(c Step) bool { return c.ID == s.Action })
		if k < 0 {
			bad("%s runs %q, which is no step you may use; workflows.steps lists them", s.Name, s.Action)
		} else {
			checkParams(&p, s, catalog[k], names)
		}
		after := strings.TrimSpace(s.After)
		if after == "" {
			after = before
		}
		prev, ok := at[after]
		if !ok {
			bad("%s follows %q, which is no step before it", s.Name, after)
		} else {
			if prev.step.ID != "" && (s.Output < 0 || s.Output >= len(prev.step.Outputs)) {
				bad("%s follows output %d of %s, which has %d", s.Name, s.Output, after, len(prev.step.Outputs))
			}
			key := fmt.Sprintf("%s|%d", after, s.Output)
			if other := taken[key]; other != "" {
				bad("%s and %s both follow the same output of %s: put one after the other", other, s.Name, after)
			}
			taken[key] = s.Name
		}
		sid := fmt.Sprintf("%s-%d", id, n+1)
		this := placed{id: sid}
		if k >= 0 {
			this.step = catalog[k]
		}
		at[s.Name] = this
		p.Commands = append(p.Commands, DraftCommand{"workflows.step.insert", sid,
			map[string]any{"after": prev.id, "output": s.Output, "action": s.Action, "name": s.Name, "params": s.Params}})
		before, names = s.Name, append(names, s.Name)
	}

	want := []string{}
	for _, r := range d.Roles {
		if r = strings.TrimSpace(r); r == "" || slices.Contains(want, r) {
			continue
		}
		if !slices.ContainsFunc(roles, func(have Role) bool { return have.ID == r }) {
			bad("there is no role %q; workflows.steps lists the roles as <app>:<role>", r)
		}
		want = append(want, r)
	}
	if len(want) > 0 {
		p.Commands = append(p.Commands, DraftCommand{"record.update", id, map[string]any{"entity": "wfWorkflow", "set": map[string]any{"roles": want}}})
	}
	if len(p.Problems) > 0 {
		p.Commands = []DraftCommand{}
	}
	return p
}

func idsOf(steps []Step) []string {
	out := []string{}
	for _, s := range steps {
		if s.ID != TriggerSequence {
			out = append(out, s.ID)
		}
	}
	return out
}

// checkParams holds a step's settings to its input schema: a name the
// schema lacks, a choice it does not offer and an expression that cannot
// be read are problems; a required setting left empty is one a person
// fills in. earlier are the steps an expression may read by name.
func checkParams(p *DraftPlan, s DraftStep, step Step, earlier []string) {
	var schema struct {
		Properties map[string]struct {
			Enum []any `json:"enum"`
		} `json:"properties"`
		Required   []string `json:"required"`
		Additional any      `json:"additionalProperties"`
	}
	_ = json.Unmarshal(step.Input, &schema)
	keys := make([]string, 0, len(s.Params))
	for k := range s.Params {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		prop, known := schema.Properties[k]
		if !known && len(schema.Properties) > 0 && (schema.Additional == nil || schema.Additional == false) {
			p.Problems = append(p.Problems, fmt.Sprintf("%s has no setting %q in %s", s.Name, k, step.ID))
			continue
		}
		text, isText := s.Params[k].(string)
		empty := s.Params[k] == nil || isText && text == ""
		if len(prop.Enum) > 0 && !empty && !strings.Contains(text, "{{") && !slices.Contains(prop.Enum, s.Params[k]) {
			p.Problems = append(p.Problems, fmt.Sprintf("%s: %s is one of %v, not %v", s.Name, k, prop.Enum, s.Params[k]))
		}
		for _, src := range expressionsIn(s.Params[k]) {
			if _, err := compiled(src); err != nil {
				p.Problems = append(p.Problems, fmt.Sprintf("%s: %s: %s", s.Name, k, err))
				continue
			}
			for _, m := range nodeRef.FindAllStringSubmatch(src, -1) {
				if !slices.Contains(earlier, m[1]) {
					p.Problems = append(p.Problems, fmt.Sprintf("%s: %s reads the step %q, which is not before it", s.Name, k, m[1]))
				}
			}
		}
	}
	for _, r := range schema.Required {
		if v, ok := s.Params[r]; !ok || v == nil || v == "" {
			p.Fill = append(p.Fill, s.Name+": "+r)
		}
	}
}

// expressionsIn are the sources of every {{ expression }} in v.
func expressionsIn(v any) []string {
	var out []string
	switch t := v.(type) {
	case string:
		for _, m := range tmpl.FindAllStringSubmatch(t, -1) {
			out = append(out, m[1])
		}
	case map[string]any:
		for _, x := range t {
			out = append(out, expressionsIn(x)...)
		}
	case []any:
		for _, x := range t {
			out = append(out, expressionsIn(x)...)
		}
	}
	return out
}
