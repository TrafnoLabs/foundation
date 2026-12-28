package records

import (
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
)

// principal.hasRole compiles and runs in a row rule (forge 07j).
func TestRuleHasRole(t *testing.T) {
	prog, err := CompileRule("principal.hasRole('mailSender', record.account) || principal.kind == 'agent' && principal.agent == '9'")
	if err != nil {
		t.Fatal(err)
	}
	rec := map[string]json.RawMessage{"account": json.RawMessage(`"7"`)}
	if Allows(prog, rec, features.AgentPrincipal(1, 8, 2)) {
		t.Error("allowed with no policy grant")
	}
	if !Allows(prog, rec, features.AgentPrincipal(1, 9, 2)) {
		t.Error("principal.agent")
	}
}

// Forge 099-097: an older release refuses an app whose rule has a top-level
// name it does not know, so a new name goes under record or principal.
func TestRuleNames(t *testing.T) {
	env := RuleEnv(nil, features.LocalPrincipal(), "title")
	if len(ruleEnv) != 2 || len(env) != 2 || env["record"] == nil || env["principal"] == nil {
		t.Errorf("rules may name only record and principal at the top: %v, %v", ruleEnv, env)
	}
}
