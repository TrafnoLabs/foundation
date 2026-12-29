package game

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Wildlife: fish caught from the shore of the planet's sea
// and a herd hunted on its land. game.forage (cmd-game-forage) emits
// foraged on the world's terrain target with the food it gives as a pack
// change; game.wildlife keeps, per world, when each animal was last taken
// and how many fish and animals were. How big the herd is, what one gives
// and when it comes back are the game's (story.Herd, story.Fish); the engine
// places it from the world's seed (wildlife/Wildlife.ts herdOf).

const (
	// WildlifeProjector keeps each world's wildlife taken, keyed terrain.<worldId>.
	WildlifeProjector = "game.wildlife"
	// EventForaged is a fish caught or an animal hunted: {kind, animal, pack: {food}}.
	EventForaged = "foraged"
)

// Wildlife is what a world's players took from its planet.
type Wildlife struct {
	Taken  map[string]int64 `json:"taken"` // animal → when, Unix ms
	Fish   int              `json:"fish"`
	Hunted int              `json:"hunted"`
}

func foldWildlife(f live.Fold) (json.RawMessage, error) {
	w := Wildlife{}
	if f.State != nil {
		if err := json.Unmarshal(f.State, &w); err != nil {
			return nil, err
		}
	}
	if w.Taken == nil {
		w.Taken = map[string]int64{}
	}
	if f.Event.Type != EventForaged {
		// stored with every event on the target, so a command's expected sequence is the target's
		return json.Marshal(w)
	}
	var d struct {
		Kind   string `json:"kind"`
		Animal string `json:"animal"`
	}
	if err := json.Unmarshal(f.Event.Data, &d); err != nil {
		return nil, err
	}
	switch d.Kind {
	case "fish":
		w.Fish++
	case "hunt":
		w.Hunted++
		w.Taken[d.Animal] = f.Event.Time.UnixMilli()
	}
	return json.Marshal(w)
}

func contributeWildlife(reg *extensions.Registry) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: WildlifeProjector, Source: source}, Title: "Wildlife taken",
		Description: "What each world's players took from the planet with air, keyed terrain.<worldId>: {taken: {<animal>: when, Unix ms}, fish, hunted}",
		Area:        Area, Types: []string{TerrainType},
		Fold: foldWildlife,
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.wildlife", Source: source}, Title: "Wildlife",
		Description: "A world's wildlife taken: {taken: {<animal>: when, Unix ms}, fish, hunted}, then each change. An animal taken comes back after the game's world.herd.back seconds (game.package); fish and hunt with game.forage.",
		Params:      json.RawMessage(`{"type":"object","properties":{"world":{"type":"string","description":"The world's id"}},"required":["world"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"world":"w123"}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return Resource(p) },
		Model:       live.ModelMay,
		Run: live.ValueOf(WildlifeProjector, func(f live.Feed) (string, error) {
			var p struct {
				World string `json:"world"`
			}
			if err := json.Unmarshal(f.Params(), &p); err != nil || !live.ValidToken(p.World) {
				return "", fmt.Errorf("game.wildlife needs a world's id")
			}
			return TerrainType + "." + p.World, nil
		}, json.RawMessage(`{"taken":{},"fish":0,"hunted":0}`)),
	})
}
