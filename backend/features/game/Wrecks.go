package game

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Wrecks: what lies half buried in the moon, k0, k1 and so
// on, as the game's world.json says (story.Wrecks), placed by the engine
// from the world's seed (wreck/Wreck.ts wreckSites). game.salvage
// (cmd-game-salvage) tears one block off for what the game says it gives; it
// is then gone for everyone. game.wrecks keeps, per world, which are gone.

const (
	// WrecksProjector keeps each world's salvaged wreck blocks, keyed terrain.<worldId>.
	WrecksProjector = "game.wrecks"
	// EventSalvaged is a wreck's block torn off: {wreck, index, pack, manual}.
	EventSalvaged = "salvaged"
)

// Wrecks is what a world's players salvaged.
type Wrecks struct {
	Salvaged map[string]bool `json:"salvaged"` // <wreck>.<block index>
	Count    int             `json:"count"`
}

func foldWrecks(f live.Fold) (json.RawMessage, error) {
	w := Wrecks{}
	if f.State != nil {
		if err := json.Unmarshal(f.State, &w); err != nil {
			return nil, err
		}
	}
	if w.Salvaged == nil {
		w.Salvaged = map[string]bool{}
	}
	if f.Event.Type != EventSalvaged {
		// stored with every event on the target, so a command's expected sequence is the target's
		return json.Marshal(w)
	}
	var d struct {
		Wreck string `json:"wreck"`
		Index int    `json:"index"`
	}
	if err := json.Unmarshal(f.Event.Data, &d); err != nil {
		return nil, err
	}
	k := fmt.Sprintf("%s.%d", d.Wreck, d.Index)
	if !w.Salvaged[k] {
		w.Salvaged[k] = true
		w.Count++
	}
	return json.Marshal(w)
}

func contributeWrecks(reg *extensions.Registry) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: WrecksProjector, Source: source}, Title: "Wrecks salvaged",
		Description: "Which blocks of each world's moon wrecks (k0, k1 and so on) were salvaged, keyed terrain.<worldId>: {salvaged: {<wreck>.<index>: true}, count}",
		Area:        Area, Types: []string{TerrainType},
		Fold: foldWrecks,
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.wrecks", Source: source}, Title: "Wrecks",
		Description: "A world's wrecks salvaged: {salvaged: {<wreck>.<index>: true}, count}, then each change. Each block salvaged with game.salvage is gone for everyone; what one gives is the game's (game.package, world.wrecks).",
		Params:      json.RawMessage(`{"type":"object","properties":{"world":{"type":"string","description":"The world's id"}},"required":["world"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"world":"w123"}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return Resource(p) },
		Model:       live.ModelMay,
		Run: live.ValueOf(WrecksProjector, func(f live.Feed) (string, error) {
			var p struct {
				World string `json:"world"`
			}
			if err := json.Unmarshal(f.Params(), &p); err != nil || !live.ValidToken(p.World) {
				return "", fmt.Errorf("game.wrecks needs a world's id")
			}
			return TerrainType + "." + p.World, nil
		}, json.RawMessage(`{"salvaged":{},"count":0}`)),
	})
}
