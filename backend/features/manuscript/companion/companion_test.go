package companion_test

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	conversationnodes "github.com/SgtFlame/foundation/backend/features/conversation/nodes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/manuscript/companion"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

// The companion's graph resolves without problems, and it is chosen in the
// writing app.
func TestMode(t *testing.T) {
	reg := extensions.NewRegistry()
	cognitionnodes.Contribute(reg)
	conversationnodes.Contribute(reg)
	toolsnodes.Contribute(reg, func() toolsnodes.Deps { return toolsnodes.Deps{Registry: reg} })
	companion.Contribute(reg, func() companion.Deps { return companion.Deps{} })
	g := companion.Graph()
	if g.ID != companion.ID || g.Kind != "mode" {
		t.Fatalf("graph %s of kind %s", g.ID, g.Kind)
	}
	for _, p := range cognition.CatalogOf(reg).Resolve(g).Problems {
		t.Errorf("problem: %+v", p)
	}
	for _, m := range conversation.Modes.All(reg) {
		if m.ID == companion.ID && m.Purpose != "" && m.Focus.Matches("app:manuscriptapp:book", "msBook") && !m.Focus.Matches("app:taskboard:main", "") {
			return
		}
	}
	t.Error("the companion is not chosen in the writing app alone")
}
