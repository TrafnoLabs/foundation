package manifests_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

// The check of an app warns of its model nodes that do not say why logic
// cannot do it (forge 099-131), more sharply where the reply is only a
// choice or a number; a mode's graph, and a node that says why, are fine.
func TestAModelNodeSaysWhy(t *testing.T) {
	reg := extensions.NewRegistry()
	toolsnodes.Contribute(reg, func() toolsnodes.Deps { return toolsnodes.Deps{} })
	graph := func(id, kind string, config map[string]any) apps.GraphPart {
		raw, _ := json.Marshal(config)
		return apps.GraphPart{ID: id, Graph: cognition.Graph{ID: id, Kind: kind, Nodes: []cognition.Node{{ID: "ask", Type: toolsnodes.CompleteID, Config: raw}, {ID: "x", Type: "data.expression"}}}}
	}
	choice := `{"type":"object","properties":{"urgent":{"type":"boolean"},"team":{"type":"string","enum":["a","b"]}}}`
	doc := apps.Document{Parts: apps.Parts{Graphs: []apps.GraphPart{
		graph("bare", "function", nil),
		graph("choice", "server.action", map[string]any{"jsonSchema": choice}),
		graph("words", "function", map[string]any{"why": "  ", "jsonSchema": `{"type":"object","properties":{"text":{"type":"string"}}}`}),
		graph("says", "agent", map[string]any{"why": "Reads what a customer wrote"}),
		graph("mode", "mode", nil),
	}}, TenantParts: apps.Parts{Graphs: []apps.GraphPart{graph("theirs", "function", nil)}}}
	got := manifests.ModelWarnings(doc, reg)
	if len(got) != 3 || got[0].Path != "parts.graph[bare].nodes[ask]" || got[0].Code != "warning" {
		t.Fatalf("warnings %+v", got)
	}
	for i, sharp := range []bool{false, true, false} {
		if strings.Contains(got[i].Message, "a choice or a number") != sharp || !strings.Contains(got[i].Fix, "Expression") {
			t.Errorf("warning %d: %+v", i, got[i])
		}
	}
}

// Every graph Axiom ships that asks a model, other than a chat mode's, says
// why, so the apps people start from show the rule their own are held to.
func TestShippedModelNodesSayWhy(t *testing.T) {
	asked := 0
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".json" || strings.Contains(path, "testdata") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var g cognition.Graph
		if json.Unmarshal(raw, &g) != nil || g.Kind == "mode" || g.Kind == "chat.premode" {
			return nil
		}
		for _, n := range g.Nodes {
			if n.Type != toolsnodes.AgentID && n.Type != toolsnodes.CompleteID {
				continue
			}
			asked++
			var c toolsnodes.AgentConfig
			_ = json.Unmarshal(n.Config, &c)
			if strings.TrimSpace(c.Why) == "" {
				t.Errorf("%s: the node %s asks a model and its config has no why: say what logic cannot work out, or use logic", path, n.ID)
			}
		}
		return nil
	})
	if err != nil || asked == 0 {
		t.Fatalf("looked at %d model nodes: %v", asked, err)
	}
}
