package personal_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/personal"
)

// TestFollowUpTemplates: a template goes with its owner only when nobody else
// could use it.
func TestFollowUpTemplates(t *testing.T) {
	reg := extensions.NewRegistry()
	personal.ContributeShipped(reg)
	all := personal.Kinds.All(reg)
	at := slices.IndexFunc(all, func(k personal.Kind) bool { return k.ID == "fuTemplate" })
	if at < 0 {
		t.Fatal("fuTemplate does not say whether it goes")
	}
	for _, c := range []struct {
		owner, shared string
		goes          bool
	}{{`"7"`, "false", true}, {`"7"`, "true", false}, {`"7"`, "", false}, {`"8"`, "false", false}} {
		v := data.Record{"owner": json.RawMessage(c.owner)}
		if c.shared != "" {
			v["shared"] = json.RawMessage(c.shared)
		}
		if got := all[at].Goes(personal.Record{Values: v, Person: removal.Person{ID: 7}}); got != c.goes {
			t.Errorf("owner %s, shared %q: goes %v, want %v", c.owner, c.shared, got, c.goes)
		}
	}
}
