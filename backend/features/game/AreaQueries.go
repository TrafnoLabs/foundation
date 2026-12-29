package game

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

func areaQueries(reg *extensions.Registry) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.areas", Source: source}, Title: "Game areas",
		Description: "Every game area that is not deleted (with deleted: true, the deleted ones too), by key gameArea.<id>: " + areaFields,
		Params:      json.RawMessage(`{"type":"object","properties":{"deleted":{"type":"boolean","description":"Also list the deleted areas, which game.restoreArea brings back"},"game":{"type":"string","description":"One game's areas alone"},"branch":{"type":"string","description":"With game: the areas as that branch of it has them (game.branches); left out, main"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Action:      "game.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p gameParams
			_ = json.Unmarshal(f.Params(), &p)
			if err := badBranch(p.Branch); err != nil {
				return err
			}
			if p.Branch != "" && p.Game == "" {
				return fmt.Errorf("a branch is a game's: name the game too")
			}
			return liveDefsOf(f, onBranch(f.Store(), p.Game, p.Branch), AreasProjector, AreaType, func(raw json.RawMessage) bool {
				return p.Game == "" || ownsPart(p.Game, live.Target{Type: AreaType}, raw)
			})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.area", Source: source}, Title: "A game area",
		Description: "One game area's definition with its placed pieces, or null when there is none: " + areaFields,
		Params:      json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The area's id"},"game":{"type":"string","description":"With branch: the game it is of"},"branch":{"type":"string","description":"One of the game's branches (game.branches); left out, main"}},"required":["id"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"id":"a123"}`)},
		Action:      "game.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p gameParams
			if err := json.Unmarshal(f.Params(), &p); err != nil || !live.ValidToken(p.ID) {
				return fmt.Errorf("game.area needs an area's id")
			}
			if err := badBranch(p.Branch); err != nil {
				return err
			}
			if p.Branch != "" && p.Game == "" {
				return fmt.Errorf("a branch is a game's: name the game too")
			}
			return live.ValueOf(AreasProjector, func(live.Feed) (string, error) { return AreaType + "." + p.ID, nil }, json.RawMessage(`null`))(
				branchFeed{f, onBranch(f.Store(), p.Game, p.Branch)})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.pieceSets", Source: source}, Title: "Piece sets",
		Description: "The piece sets areas are laid out from, by id: {id, title, description, cell, edgeTypes, meets, pieces: [{id, title, description, size: [width, depth] in cells, model, edges: {n, e, s, w}}]}. Built in for now; they do not change while the server runs.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Action:      "game.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			out := map[string]*PieceSet{}
			for _, id := range PieceSetIDs() {
				out[id], _ = PieceSetOf(id)
			}
			f.Snapshot(out, live.Position{})
			<-f.Context().Done()
			return nil
		},
	})
}

// branchFeed is a feed that reads a game's branch.
type branchFeed struct {
	live.Feed
	store live.Store
}

func (f branchFeed) Store() live.Store { return f.store }
