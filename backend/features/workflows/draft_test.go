package workflows

import (
	"encoding/json"
	"strings"
	"testing"
)

// A drafted workflow becomes its commands, or every problem at once and no
// command (forge 099-131).
func TestPlanDraft(t *testing.T) {
	catalog := append(append([]Step{}, Builtins...), Step{ID: "tasks.create", App: "tasks", Outputs: []string{"main"},
		Input: json.RawMessage(`{"type":"object","properties":{"project":{"type":"string"},"title":{"type":"string"},"priority":{"type":"string","enum":["low","high"]}},"required":["project","title"]}`)})
	roles := []Role{{ID: "tasks:member"}}
	good := Draft{Name: "Big deals", Trigger: DraftStep{Name: "Deal changed", Action: TriggerCRM, Params: map[string]any{"entity": "crmDeal"}},
		Steps: []DraftStep{
			{Name: "Big?", Action: StepIf, Params: map[string]any{"condition": `{{ $json.record.amount > 500 }}`}},
			{Name: "Look at it", Action: "tasks.create", Params: map[string]any{"title": `{{ $node["Deal changed"].json.record.name }}`, "priority": "high"}},
			{Name: "Note it", Action: "tasks.create", After: "Big?", Output: 1, Params: map[string]any{"project": "p", "title": "Small"}},
		}, Roles: []string{"tasks:member", "tasks:member"}}
	p := PlanDraft(good, "42", catalog, roles)
	if len(p.Problems) != 0 || strings.Join(p.Fill, ",") != "Look at it: project" || len(p.Commands) != 6 {
		t.Fatalf("plan = %+v", p)
	}
	if c := p.Commands[4]; c.Target != "42-3" || c.Args["after"] != "42-1" || c.Args["output"] != 1 {
		t.Errorf("the false branch is %+v", c)
	}
	if c := p.Commands[5]; c.Target != "42" || len(c.Args["set"].(map[string]any)["roles"].([]string)) != 1 {
		t.Errorf("the roles are %+v", c)
	}

	bad := Draft{Trigger: DraftStep{Action: "trigger.mail"}, Roles: []string{"tasks:boss"}, Steps: []DraftStep{
		{Name: "A", Action: "llm.agent"},
		{Name: "B", Action: "tasks.create", Params: map[string]any{"title": "{{ $json. }}", "colour": "red", "priority": "urgent", "project": `{{ $node["Later"].json.x }}`}},
		{Name: "C", Action: StepNoop, After: "A"},
		{Name: "C", Action: StepNoop},
		{Name: "D", Action: StepNoop, After: "Nowhere"},
		{Name: "E", Action: StepNoop, After: "B", Output: 1},
	}}
	p = PlanDraft(bad, "43", catalog, roles)
	all := strings.Join(p.Problems, "\n")
	for _, want := range []string{"name the workflow", `"trigger.mail" is not a trigger`, `A runs "llm.agent"`, "$json.", `no setting "colour"`, "priority is one of", `reads the step "Later"`,
		"both follow the same output of A", "two steps are called C", `D follows "Nowhere"`, "output 1 of B", `no role "tasks:boss"`} {
		if !strings.Contains(all, want) {
			t.Errorf("no problem says %q:\n%s", want, all)
		}
	}
	if len(p.Commands) != 0 {
		t.Errorf("a draft with problems has %d commands", len(p.Commands))
	}
	if p := PlanDraft(Draft{Name: "S", Trigger: DraftStep{Action: TriggerSequence}}, "44", catalog, roles); !strings.Contains(strings.Join(p.Problems, "\n"), "Go to market") {
		t.Errorf("a sequence's workflow: %v", p.Problems)
	}
}
