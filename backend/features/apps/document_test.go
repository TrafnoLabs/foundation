package apps

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
)

// An app that reads a query of an app it requires carries that query's
// graph, which may name types the app itself does not: only a graph of the
// app's own must find every type in the document (forge 099-135).
func TestDocumentOfARequiredAppsQuery(t *testing.T) {
	reads := func(id, owner string) GraphPart {
		return GraphPart{ID: id, Graph: cognition.Graph{ID: id, Owner: owner, Nodes: []cognition.Node{{ID: "read", Type: "records.query", Config: json.RawMessage(`{"entity":"plan"}`)}}}}
	}
	d := Document{Format: DocumentFormat, App: "shop", Manifest: Manifest{ID: "shop", Name: "Shop", Requires: Requires{Apps: []string{"plans"}}},
		AppParts: Parts{Graphs: []GraphPart{reads("qry-plans-on", "app:plans")}}, Primitives: Primitives{Nodes: []string{"records.query"}}}
	missing := func() (at []string) {
		for _, p := range CheckDocument(d, DocumentEnv{}) {
			if strings.Contains(p.Message, "is not in the document") {
				at = append(at, p.Path)
			}
		}
		return at
	}
	if at := missing(); len(at) != 0 {
		t.Fatalf("the required app's graph is held to this document: %v", at)
	}
	d.Parts.Graphs = []GraphPart{reads("qry-shop-on", "app:shop")}
	if at := missing(); len(at) != 1 || at[0] != "parts.graph[qry-shop-on].graph.nodes.0.config.entity" {
		t.Fatalf("the app's own graph names a type that is not there: %v", at)
	}
}
