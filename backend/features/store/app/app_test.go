package storeapp_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	storeapp "github.com/SgtFlame/foundation/backend/features/store/app"
)

// The manifest names only parts the app holds, every part is used, and what
// the shop sells is written by the app's own commands alone. (What they do
// is tested with Billing beside them, in forge's starter/crm TestStore….)
func TestDocument(t *testing.T) {
	d, err := storeapp.Document()
	if err != nil {
		t.Fatal(err)
	}
	var graphs, need, types, own []string
	for _, g := range d.Parts.Graphs {
		graphs = append(graphs, g.ID)
		if g.Graph.Owner != "app:"+storeapp.AppID {
			t.Errorf("graph %s is owned by %q", g.ID, g.Graph.Owner)
		}
		for _, n := range g.Graph.Nodes {
			var c struct{ Graph string }
			if (n.Type == "jobs.enqueue" || n.Type == "flow.callGraph") && json.Unmarshal(n.Config, &c) == nil && !strings.HasPrefix(c.Graph, "fn-billing-") { // Billing's own, which it requires
				need = append(need, c.Graph)
			}
		}
	}
	m := d.Manifest
	var commands []string
	for _, c := range m.Commands {
		commands = append(commands, storeapp.AppID+"."+c.Type)
		need = append(need, c.Graph)
	}
	for _, c := range m.Queries {
		need = append(need, c.Graph)
	}
	for _, c := range m.Tools {
		need = append(need, c.Graph)
	}
	for _, c := range m.Triggers {
		need = append(need, c.Graph)
	}
	need = append(need, "fn-store-connectSandbox", "fn-store-stripeMode", "fn-store-papers") // called by the Store app's pages, never a model's tools
	slices.Sort(graphs)
	slices.Sort(need)
	if need = slices.Compact(need); !slices.Equal(graphs, need) {
		t.Errorf("the graphs are %v, the manifest names %v", graphs, need)
	}
	for _, e := range d.Parts.Entities {
		types = append(types, e.ID)
		for _, c := range e.Entity.Access.Commands {
			if !slices.Contains(commands, c) {
				t.Errorf("%s is written by %s, which is no command", e.ID, c)
			}
		}
		if len(e.Entity.Access.Commands) == 0 {
			t.Errorf("any command writes %s", e.ID)
		}
	}
	for _, e := range m.Entities {
		if strings.HasPrefix(e, "store") {
			own = append(own, e)
		}
	}
	slices.Sort(types)
	slices.Sort(own)
	if !slices.Equal(types, own) {
		t.Errorf("the types are %v, the manifest names %v", types, own)
	}
}
