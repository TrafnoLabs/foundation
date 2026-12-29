package game

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// WholeGame is a game with its parts.
type WholeGame struct {
	Game  Game
	Parts map[string]Part // by the kind and id, step/arrive
	// Areas are its areas as they stand, by the part each is; read only by
	// what asks for them.
	Areas map[string]GameArea
}

// Check is whether a game is whole.
type Check struct {
	OK bool `json:"ok"`
	// File and Message are the first thing wrong: the part it is in, by
	// the path of its file, and what is.
	File    string `json:"file,omitempty"`
	Message string `json:"message,omitempty"`
}

func partKey(p Part) string { return strings.TrimSuffix(p.Kind+"/"+p.ID, "/") }

// List is the game's parts in the order of the kinds and then of their ids.
func (w *WholeGame) List() []Part {
	order := map[string]int{}
	for i, k := range story.Kinds {
		order[k.ID] = i
	}
	out := make([]Part, 0, len(w.Parts))
	for _, p := range w.Parts {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Part) int {
		return cmp.Or(cmp.Compare(order[a.Kind], order[b.Kind]), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// Build puts the game's package together, or says what is wrong with it.
func (w *WholeGame) Build() (*story.Package, error) {
	return story.Build(w.files())
}

// assemble puts together what there is of the game, whole or not.
func (w *WholeGame) assemble() *story.Package {
	return story.Assemble(w.files())
}

func (w *WholeGame) files() (story.Game, []story.File) {
	list := w.List()
	files := make([]story.File, len(list))
	for i, p := range list {
		files[i] = story.File{Kind: p.Kind, ID: p.ID, Value: p.Value}
	}
	return story.Game{ID: w.Game.ID, Title: w.Game.Title, Description: w.Game.Description, Format: w.Game.Format}, files
}

// Check says whether the game is whole.
func (w *WholeGame) Check() Check {
	_, err := w.Build()
	return checkOf(err)
}

func checkOf(err error) Check {
	if err == nil {
		return Check{OK: true}
	}
	if file, message, ok := strings.Cut(err.Error(), ": "); ok {
		return Check{File: file, Message: message}
	}
	return Check{Message: err.Error()}
}

// take is one entry of the games' or the parts' projection taken into the
// game id; it says whether it was the game's.
func (w *WholeGame) take(id string, e *live.Entry, parts bool) bool {
	if !parts {
		var g Game
		if e.Deleted || json.Unmarshal(e.Value.Value, &g) != nil || g.Deleted {
			g = Game{}
		}
		w.Game = g
		return true
	}
	if !strings.HasPrefix(e.Key, PartType+"."+id+"_") {
		return false
	}
	var p Part
	if json.Unmarshal(e.Value.Value, &p) != nil {
		return false
	}
	if e.Deleted || p.Deleted {
		delete(w.Parts, partKey(p))
	} else {
		w.Parts[partKey(p)] = p
	}
	return true
}

// ReadGame reads a game with its parts as they are now, nil when there is
// none.
func ReadGame(ctx context.Context, store live.Store, tenant uint64, id string) (*WholeGame, error) {
	if !gameID.MatchString(id) {
		return nil, nil
	}
	w := &WholeGame{Parts: map[string]Part{}}
	v, ok, err := store.Get(ctx, tenant, GamesProjector, GameType+"."+id)
	if err != nil || !ok {
		return nil, err
	}
	w.take(id, &live.Entry{Value: v}, false)
	if w.Game.ID == "" {
		return nil, nil
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	entries, err := store.Watch(ctx, tenant, PartsProjector, PartType+".*")
	if err != nil {
		return nil, err
	}
	for e := range entries {
		if e == nil {
			return w, nil
		}
		w.take(id, e, true)
	}
	return nil, ctx.Err()
}

// followGame runs show on a game as it is, and again after each change once
// it is still for a moment. The game's ID is "" while there is none.
// With areas, its areas are followed too.
func followGame(f live.Feed, p gameParams, areas bool, show func(w *WholeGame, pos live.Position, first bool)) error {
	id := p.Game
	if !gameID.MatchString(id) {
		return fmt.Errorf("%q is not a game's id", id)
	}
	if err := badBranch(p.Branch); err != nil {
		return err
	}
	store := onBranch(f.Store(), id, p.Branch)
	tenant := f.Args().Principal.TenantID
	games, err := store.Watch(f.Context(), tenant, GamesProjector, GameType+"."+id)
	if err != nil {
		return err
	}
	parts, err := store.Watch(f.Context(), tenant, PartsProjector, PartType+".*")
	if err != nil {
		return err
	}
	w := &WholeGame{Parts: map[string]Part{}}
	pos := live.Position{}
	waiting := 2
	var laid <-chan *live.Entry
	stand := map[string]GameArea{} // the game's areas by their own ids
	if areas {
		if laid, err = store.Watch(f.Context(), tenant, AreasProjector, AreaType+".*"); err != nil {
			return err
		}
		waiting++
	}
	var still <-chan time.Time
	for games != nil && parts != nil {
		var e *live.Entry
		var ok, ofParts, ofAreas bool
		select {
		case e, ok = <-games:
			if !ok {
				games = nil
				continue
			}
		case e, ok = <-parts:
			if ofParts = true; !ok {
				parts = nil
				continue
			}
		case e, ok = <-laid:
			if ofAreas = true; !ok {
				return nil
			}
		case <-still:
			still = nil
			show(w, pos, false)
			continue
		}
		if e == nil {
			if waiting--; waiting == 0 {
				show(w, pos, true)
			}
			continue
		}
		pos = pos.Merge(e.Value.Position())
		took := false
		if ofAreas {
			took = takeArea(id, e, stand)
			w.Areas = byPart(stand)
		} else {
			took = w.take(id, e, ofParts)
		}
		if took && waiting == 0 && still == nil {
			still = time.After(partsSettle)
		}
	}
	return nil
}

// Follow runs show on a game as a branch of it has it, now and after each
// change once it is still for a moment (forge 394b-1); its Game.ID is ""
// while there is none. What show is given changes afterwards: it keeps
// nothing of it.
func Follow(f live.Feed, id, branch string, show func(w *WholeGame, pos live.Position)) error {
	return followGame(f, gameParams{Game: id, Branch: branch}, false, func(w *WholeGame, pos live.Position, _ bool) { show(w, pos) })
}

// takeArea takes one entry of the areas' projection into those of the game
// id; it says whether it was the game's.
func takeArea(id string, e *live.Entry, stand map[string]GameArea) bool {
	key := strings.TrimPrefix(e.Key, AreaType+".")
	_, was := stand[key]
	delete(stand, key)
	a, ok := areaOf(id, e)
	if !ok || a.Part == "" {
		return was
	}
	stand[key] = a
	return true
}

// areaOf is an entry of the areas' projection as an area of the game id.
func areaOf(id string, e *live.Entry) (a GameArea, ok bool) {
	ok = !e.Deleted && json.Unmarshal(e.Value.Value, &a) == nil && !a.Deleted && a.Game == id
	return a, ok
}

// byPart are areas by the part each is; of two for one part, the first by id.
func byPart(stand map[string]GameArea) map[string]GameArea {
	out := map[string]GameArea{}
	for _, a := range stand {
		if a.Part == "" {
			continue
		}
		if had, ok := out[a.Part]; !ok || a.ID < had.ID {
			out[a.Part] = a
		}
	}
	return out
}

// valueOfGame is a query's Run over what is made of a game: sent again when
// it is another. made gives nil to keep what was sent last.
func valueOfGame(f live.Feed, p gameParams, areas bool, made func(w *WholeGame) any) error {
	var sent json.RawMessage
	return followGame(f, p, areas, func(w *WholeGame, pos live.Position, first bool) {
		value := json.RawMessage(`null`)
		if w.Game.ID != "" {
			v := made(w)
			if v == nil && !first {
				f.Change(live.Reached, pos)
				return
			}
			value, _ = json.Marshal(v)
		}
		switch {
		case first:
			f.Snapshot(value, pos)
		case bytes.Equal(value, sent):
			f.Change(live.Reached, pos)
		default:
			f.Change(live.Delta{Op: "replace", Value: value}, pos)
		}
		sent = value
	})
}

type gameParams struct {
	Game string `json:"game"`
	Kind string `json:"kind"`
	ID   string `json:"id"`
	// Branch is the game's branch read, main when left out (393c-4)
	Branch string `json:"branch"`
}

func idOf(raw json.RawMessage) string {
	var d struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &d)
	return d.ID
}

func gameQueries(reg *extensions.Registry) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.games", Source: source}, Title: "Games",
		Description: "Every game made here that is not deleted (with deleted: true, the deleted ones too), by key game.<id>: " + gameFields,
		Params:      json.RawMessage(`{"type":"object","properties":{"deleted":{"type":"boolean","description":"Also list the deleted games, which game.restore brings back"},"game":{"type":"string","description":"One game alone"},"branch":{"type":"string","description":"With game: the game as that branch of it has it (game.branches); left out, main"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Action:      "game.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p gameParams
			_ = json.Unmarshal(f.Params(), &p)
			if err := badBranch(p.Branch); err != nil {
				return err
			}
			if p.Game == "" {
				if p.Branch != "" {
					return fmt.Errorf("a branch is a game's: name the game too")
				}
				return liveDefs(f, GamesProjector, GameType)
			}
			return liveDefsOf(f, onBranch(f.Store(), p.Game, p.Branch), GamesProjector, GameType, func(raw json.RawMessage) bool {
				return ownsPart(p.Game, live.Target{Type: GameType, ID: idOf(raw)}, raw)
			})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.parts", Source: source}, Title: "A game's parts",
		Description: "What a game is made of, by <kind>/<id> (step/arrive; rules and play by the kind alone), of one kind when it is given: " + partFields,
		Params:      json.RawMessage(`{"type":"object","properties":{"game":{"type":"string","description":"The game's id"},"kind":{"type":"string","description":"One kind of part alone, e.g. dialogue"},` + branchParam + `},"required":["game"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"game":"the-mill","kind":"step"}`)},
		Action:      "game.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p gameParams
			_ = json.Unmarshal(f.Params(), &p)
			// A merge or a discard may give a part an earlier version again
			type mark struct {
				version uint64
				at      time.Time
			}
			sent := map[string]mark{}
			return followGame(f, p, false, func(w *WholeGame, pos live.Position, first bool) {
				now := map[string]Part{}
				if shown, err := forReader(f, w); err == nil && w.Game.ID != "" {
					for key, part := range shown.Parts {
						if p.Kind == "" || part.Kind == p.Kind {
							now[key] = part
						}
					}
				}
				if first {
					f.Snapshot(now, pos)
				} else {
					changed := false
					for key := range sent {
						if _, ok := now[key]; !ok {
							changed = true
							f.Change(live.Delta{Op: "remove", Key: key}, pos)
						}
					}
					for key, part := range now {
						if was, ok := sent[key]; !ok || was.version != part.Version || !was.at.Equal(part.UpdatedAt) {
							changed = true
							raw, _ := json.Marshal(part)
							f.Change(live.Delta{Op: "upsert", Key: key, Value: raw}, pos)
						}
					}
					if !changed {
						f.Change(live.Reached, pos)
					}
				}
				clear(sent)
				for key, part := range now {
					sent[key] = mark{part.Version, part.UpdatedAt}
				}
			})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.partKinds", Source: source}, Title: "The kinds of part of a game",
		Description: "The kinds of thing a game is made of, in the order they are read, for a form over any of them: [{kind, title, description, folder, one (a game has one, with no id), schema: {type, properties, order, required, items, values (what each entry of a map holds), of (the kind of part it names, or condition), in (the only values it may have), same (another of what is around it)}, example}]. They do not change while the server runs.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Action:      "game.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			kinds := PartKinds()
			for i := range kinds {
				kinds[i].Fields = "" // the schema says the same
			}
			f.Snapshot(kinds, nil)
			<-f.Context().Done()
			return nil
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.check", Source: source}, Title: "Is a game whole",
		Description: "Whether everything a game's parts name is there and the story can be played: {ok, file, message}, the first thing wrong by the path its file would have (story/steps/arrive.json); null when there is no such game.",
		Params:      json.RawMessage(`{"type":"object","properties":{"game":{"type":"string","description":"The game's id"},` + branchParam + `},"required":["game"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"game":"the-mill"}`)},
		Action:      "game.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p gameParams
			_ = json.Unmarshal(f.Params(), &p)
			return valueOfGame(f, p, false, func(w *WholeGame) any { return w.Check() })
		},
	})
}

// followPackage sends a game's package, and again when it changed and is
// whole. While it is not, players keep the one they have.
func followPackage(f live.Feed, p gameParams) error {
	return valueOfGame(f, p, false, func(w *WholeGame) any {
		p, err := w.Build()
		if err != nil {
			return nil
		}
		shown, err := forReader(f, w)
		if err != nil {
			return nil
		}
		if shown != w {
			maps.DeleteFunc(p.Lore, func(id string, _ *story.Lore) bool { return shown.Parts["lore/"+id].ID == "" })
			maps.DeleteFunc(p.Maps, func(id string, _ *story.Map) bool { return shown.Parts["map/"+id].ID == "" })
		}
		return p.Played()
	})
}
