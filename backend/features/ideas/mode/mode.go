// Package ideamode contributes the 🌱 Idea companion chat mode (forge 73c-1):
// an editable built-in mode graph over the Ideas app's tools. Its prompt and
// tool list live in the graph, never here. The graph is private: a run's
// trace says which nodes ran, and nothing of the ideas.
package ideamode

import (
	_ "embed"
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// ID is the companion's id in chat.modes and its graph's.
const ID = "ideaCompanion"

// Kinds are the editors the companion is chosen in: the Ideas app's tabs; it
// is offered everywhere.
var Kinds = []string{"app:ideasapp:*"}

//go:embed ideaCompanion.json
var graphJSON []byte

const source = "ideas"

// Graph is the mode's built-in graph.
func Graph() cognition.Graph {
	var g cognition.Graph
	if err := json.Unmarshal(graphJSON, &g); err != nil {
		panic("ideamode: ideaCompanion.json: " + err.Error()) // embedded, so a test catches it
	}
	return g
}

// Contribute registers the mode and its graph.
func Contribute(reg *extensions.Registry) {
	cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: ID, Order: 730, Source: source}, Graph: Graph(), Editable: true})
	conversation.Modes.Register(reg, conversation.ModeEntry{Descriptor: extensions.Descriptor{ID: ID, Order: 730, Source: source},
		Label: "Idea companion", Icon: "🌱", GraphRef: ID, Focus: &conversation.Focus{Kinds: Kinds, OfferIn: []string{"*"}},
		Purpose: "Works with my ideas: talks one through, finds the ideas I already have on something, compares several, sorts loose ideas onto shelves, a small next step."})
}
