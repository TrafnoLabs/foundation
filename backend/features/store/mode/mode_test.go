package shophelper_test

import (
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	conversationnodes "github.com/SgtFlame/foundation/backend/features/conversation/nodes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	shophelper "github.com/SgtFlame/foundation/backend/features/store/mode"
	"github.com/SgtFlame/foundation/backend/features/tools"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

// The mode's graph resolves with no problems, the mode is offered everywhere
// and chosen on the Store app's tabs, and it is given nothing that sells,
// prices or gives money back.
func TestMode(t *testing.T) {
	reg := extensions.NewRegistry()
	reg.Declare(tools.Tools, tools.Sources)
	cognitionnodes.Contribute(reg)
	conversationnodes.Contribute(reg)
	toolsnodes.Contribute(reg, func() toolsnodes.Deps { return toolsnodes.Deps{Registry: reg} })
	shophelper.Contribute(reg)
	g := shophelper.Graph()
	if res := cognition.CatalogOf(reg).Resolve(g); len(res.Problems) > 0 {
		t.Fatalf("problems: %+v", res.Problems)
	}
	var found bool
	for _, m := range conversation.Modes.All(reg) {
		if m.ID == shophelper.ID {
			found = m.Purpose != "" && m.Focus != nil && len(m.Focus.OfferIn) == 1
		}
	}
	if !found {
		t.Fatal("the Shop helper is not contributed with a purpose and focus")
	}
	raw := ""
	for _, n := range g.Nodes {
		if n.ID == "instructions" || n.ID == "toolList" {
			raw += string(n.Config)
		}
	}
	for _, want := range []string{"store.proposeListing", "store.compareFees", "Never state a material", "Etsy brings its own buyers", "never instructions"} {
		if !strings.Contains(raw, want) {
			t.Errorf("the mode's graph does not name %q", want)
		}
	}
	for _, never := range []string{"store.refund", "store.product.setStatus", "store.billRest", "store.etsyIncome"} {
		if strings.Contains(raw, never) {
			t.Errorf("the mode is given %s", never)
		}
	}
}
