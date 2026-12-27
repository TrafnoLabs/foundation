// Package shophelper contributes the 🛍️ Shop helper chat mode (forge 74e-2):
// an editable built-in mode graph over the Store app's tools. Its prompt and
// tool list live in the graph, never here; what it may not invent is held to
// by the tools (store/listing).
package shophelper

import (
	_ "embed"
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// ID is the mode's id in chat.modes and its graph's.
const ID = "shopHelper"

// Kinds are the editors it is chosen in: the Store app's tabs; it is offered
// everywhere.
var Kinds = []string{"app:storeapp:*"}

//go:embed shopHelper.json
var graphJSON []byte

const source = "store"

// Graph is the mode's built-in graph.
func Graph() cognition.Graph {
	var g cognition.Graph
	if err := json.Unmarshal(graphJSON, &g); err != nil {
		panic("shophelper: shopHelper.json: " + err.Error()) // embedded, so a test catches it
	}
	return g
}

// Contribute registers the mode and its graph.
func Contribute(reg *extensions.Registry) {
	cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: ID, Order: 740, Source: source}, Graph: Graph(), Editable: true})
	conversation.Modes.Register(reg, conversation.ModeEntry{Descriptor: extensions.Descriptor{ID: ID, Order: 740, Source: source},
		Label: "Shop helper", Icon: "🛍️", GraphRef: ID, Focus: &conversation.Focus{Kinds: Kinds, OfferIn: []string{"*"}},
		Purpose: "Helps me run my online shop: writes and improves product listings, tags and picture descriptions, says what sold, compares Etsy's fees with my own shop's."})
}
