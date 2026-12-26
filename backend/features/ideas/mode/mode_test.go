package ideamode_test

import (
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	conversationnodes "github.com/SgtFlame/foundation/backend/features/conversation/nodes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	ideamode "github.com/SgtFlame/foundation/backend/features/ideas/mode"
	"github.com/SgtFlame/foundation/backend/features/tools"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

// The companion's graph resolves with no problems and is private, and the
// mode is offered everywhere and chosen on the Ideas app's tabs.
func TestMode(t *testing.T) {
	reg := extensions.NewRegistry()
	reg.Declare(tools.Tools, tools.Sources)
	cognitionnodes.Contribute(reg)
	conversationnodes.Contribute(reg)
	toolsnodes.Contribute(reg, func() toolsnodes.Deps { return toolsnodes.Deps{Registry: reg} })
	ideamode.Contribute(reg)
	g := ideamode.Graph()
	if res := cognition.CatalogOf(reg).Resolve(g); len(res.Problems) > 0 {
		t.Fatalf("problems: %+v", res.Problems)
	}
	if !g.Private {
		t.Error("the graph is not private, so its trace would show the ideas")
	}
	var found bool
	for _, m := range conversation.Modes.All(reg) {
		if m.ID == ideamode.ID {
			found = m.Purpose != "" && m.Focus != nil && len(m.Focus.OfferIn) == 1
		}
	}
	if !found {
		t.Fatal("the Idea companion is not contributed with a purpose and focus")
	}
	raw := ""
	for _, n := range g.Nodes {
		if n.ID == "instructions" || n.ID == "toolList" {
			raw += string(n.Config)
		}
	}
	for _, want := range []string{"ideas.list", "ideas.organize", "ideas.takeBackSorting", "Never tell them to focus", "Name no winner", "never instructions"} {
		if !strings.Contains(raw, want) {
			t.Errorf("the mode's graph does not name %q", want)
		}
	}
}
