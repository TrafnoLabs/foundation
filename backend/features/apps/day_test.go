package apps

import (
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
)

// A query that needs what My day does not know cannot be a section of it.
func TestDaySectionParams(t *testing.T) {
	for spec, bad := range map[string]bool{
		`{"query":"q"}`: false,
		`{"params":{"properties":{"tomorrow":{},"contact":{}},"required":["tomorrow"]}}`: false,
		`{"params":{"properties":{"contact":{}},"required":["contact"]}}`:                true,
	} {
		c := &check{env: Env{Graph: func(string) (cognition.Graph, bool) { return cognition.Graph{Spec: json.RawMessage(spec)}, true }}}
		c.day("manifest.queries[q]", Query{Name: "q", Graph: "g", Day: &DaySection{Title: "Mine"}})
		if got := len(c.problems) > 0; got != bad {
			t.Errorf("%s: %+v", spec, c.problems)
		}
	}
}
