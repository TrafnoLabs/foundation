package game

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// The areas of a game (forge 393c-2): a gameArea names the game it belongs
// to and which of its area parts it is, so its story is that game's and
// the story knows the area by that alone. Areas without a game play the
// built-in story, known by what stands in them.

// GameAreaID is the id of the area game.layOutAreas makes for a game's
// area part, so two people asking at once make one.
func GameAreaID(game, part string) string { return game + "_" + part }

// checkInGame says what is wrong with an area being one of a game's.
func checkInGame(d live.Decision, game, part string) []live.Problem {
	if game == "" {
		if part != "" {
			return problem("", "args.part", "a part is one of a game's areas: name the game too", "")
		}
		return nil
	}
	if !gameID.MatchString(game) {
		return noGame(game, "args.game")
	}
	raw, err := d.Read(GamesProjector, gameTarget(game))
	if err != nil {
		return problem("", "", "the game cannot be read: "+err.Error(), "")
	}
	var g Game
	if raw == nil || json.Unmarshal(raw, &g) != nil || g.Deleted {
		return noGame(game, "args.game")
	}
	if part == "" {
		return nil
	}
	return hasPart(d, game, "area", part, "args.part")
}

// hasPart refuses a part the game does not have.
func hasPart(d live.Decision, game, kind, id, path string) []live.Problem {
	gone := problem("part_not_found", path, fmt.Sprintf("the game %q has no %s %q", game, kind, id), "use one it has (game.describe lists them), or put it there with game.putPart")
	if !live.ValidToken(id) {
		return gone
	}
	raw, err := d.Read(PartsProjector, partTarget(game, kind, id))
	if err != nil {
		return problem("", "", "the game's parts cannot be read: "+err.Error(), "")
	}
	var p Part
	if raw == nil || json.Unmarshal(raw, &p) != nil || p.Deleted {
		return gone
	}
	return nil
}

// AreasOf are a game's areas as they are now, by the part each is.
func AreasOf(ctx context.Context, store live.Store, tenant uint64, game string) (map[string]GameArea, error) {
	stand, err := standing(ctx, store, tenant, game)
	return byPart(stand), err
}

// standing are a game's areas as they are now by their own ids, those of no
// part too.
func standing(ctx context.Context, store live.Store, tenant uint64, game string) (map[string]GameArea, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	entries, err := store.Watch(ctx, tenant, AreasProjector, AreaType+".*")
	if err != nil {
		return nil, err
	}
	stand := map[string]GameArea{}
	for e := range entries {
		if e == nil {
			return stand, nil
		}
		if a, ok := areaOf(game, e); ok {
			stand[a.ID] = a
		}
	}
	return nil, ctx.Err()
}

// laidOut is an area as its layout has it, or why it cannot be made.
func laidOut(game, id string, part *story.Area) (*GameArea, string) {
	l := part.Layout
	set, ok := PieceSetOf(l.PieceSet)
	if !ok {
		return nil, fmt.Sprintf("there is no piece set %q", l.PieceSet)
	}
	if l.Width < 1 || l.Depth < 1 || l.Width > MaxAreaCells || l.Depth > MaxAreaCells {
		return nil, fmt.Sprintf("an area is 1 to %d cells across", MaxAreaCells)
	}
	if why := l.Land.Check(); why != "" {
		return nil, why
	}
	if l.Land != nil && set.Interior {
		return nil, flatInside
	}
	if why := airWrong(l.Air, set); why != "" {
		return nil, why
	}
	name := strings.TrimSpace(part.Title)
	if name == "" {
		name = part.ID
	}
	a := &GameArea{ID: id, Name: name, PieceSet: l.PieceSet, Width: l.Width, Depth: l.Depth, Game: game, Part: part.ID, Pieces: map[string]Placement{}, Air: l.Air}
	if l.Land != nil {
		a.Land = landOrNone(l.Land.Fitted(a.Width, a.Depth))
	}
	// Pieces, people and things without an id are numbered, so an area is laid out
	// the same each time
	settled := l.Settled()
	for _, p := range settled.Pieces {
		pl := Placement{ID: p.ID, Piece: p.Piece, X: p.X, Z: p.Z, Rot: p.Rot}
		if _, taken := a.Pieces[pl.ID]; taken || !live.ValidToken(pl.ID) {
			return nil, fmt.Sprintf("two pieces have the id %q, or it is not an id", pl.ID)
		}
		if why := Fit(set, a.Width, a.Depth, a.Pieces, pl); why != "" {
			return nil, why
		}
		a.Pieces[pl.ID] = pl
	}
	w, dp := float64(a.Width)*set.Cell, float64(a.Depth)*set.Cell
	for _, n := range settled.People {
		if strings.TrimSpace(n.Name) == "" || n.X < 0 || n.Z < 0 || n.X > w || n.Z > dp {
			return nil, fmt.Sprintf("%q at %g, %g m is not in the %g × %g m area", n.Name, n.X, n.Z, w, dp)
		}
		if a.Npcs == nil {
			a.Npcs = map[string]Npc{}
		}
		if _, taken := a.Npcs[n.ID]; taken || !live.ValidToken(n.ID) {
			return nil, fmt.Sprintf("two people have the id %q, or it is not an id", n.ID)
		}
		a.Npcs[n.ID] = Npc{ID: n.ID, Name: n.Name, Kind: n.Kind, X: n.X, Z: n.Z, Facing: n.Facing, Dialogue: n.Dialogue}
	}
	for _, t := range settled.Things {
		if _, piece := a.Pieces[t.ID]; piece || !live.ValidToken(t.ID) || a.Things[t.ID].ID != "" {
			return nil, fmt.Sprintf("two pieces or things have the id %q, or it is not an id", t.ID)
		}
		if a.Things == nil {
			a.Things = map[string]Thing{}
		}
		th := thingOf(t)
		if why := th.wrong(w, dp); why != "" {
			return nil, why
		}
		a.Things[t.ID] = th
	}
	if len(a.Things) > MaxThings {
		return nil, tooManyThings
	}
	return a, ""
}

// doorOf is the piece of an area that is its layout's p: the one with its
// id, else the only one of its kind.
func doorOf(a GameArea, p story.LaidPiece) (Placement, bool) {
	if pl, ok := a.Pieces[p.ID]; ok && pl.Piece == p.Piece {
		return pl, true
	}
	var found []Placement
	for _, pl := range a.Pieces {
		if pl.Piece == p.Piece {
			found = append(found, pl)
		}
	}
	if len(found) != 1 {
		return Placement{}, false
	}
	return found[0], true
}

// laidDoor is a door of a layout that leads somewhere.
type laidDoor struct {
	leads string
	// find gives the piece or thing of an area it is, and where that leads
	find func(a GameArea) (id, link string, ok bool)
}

func doorsOf(l *story.Layout) []laidDoor {
	var out []laidDoor
	for _, p := range l.Pieces {
		if p.Leads != "" {
			out = append(out, laidDoor{p.Leads, func(a GameArea) (string, string, bool) {
				pl, ok := doorOf(a, p)
				return pl.ID, pl.Link, ok
			}})
		}
	}
	for _, x := range l.Settled().Things {
		if x.Leads != "" {
			out = append(out, laidDoor{x.Leads, func(a GameArea) (string, string, bool) {
				t := a.Things[x.ID]
				return t.ID, t.Link, t.ID != "" && t.Model == x.Model
			}})
		}
	}
	return out
}

func contributeGameAreas(reg *extensions.Registry, deps func() Deps) {
	c := live.Command{
		Descriptor: extensions.Descriptor{ID: "game.layOutAreas", Source: source}, Title: "Lay out a game's areas",
		Description: "Makes the areas of a game that are not made yet, each as its area part's layout says, with its pieces, its people and its doors leading to each other. Areas there already stay as they are, but for a door of theirs that leads nowhere yet; one that was deleted is brought back. An area part without a layout is made by hand, with game.createArea and its part.",
		Area:        live.AreaDefinitions, TargetType: GameType, Projection: GamesProjector,
		Args:     json.RawMessage(`{"type":"object","properties":{}}`),
		Examples: []json.RawMessage{json.RawMessage(`{}`)},
		Events:   []string{EventCreated, EventRestored, EventLinked},
		Action:   "game.write",
		Resource: func(p features.Principal, _ live.Target) string { return Resource(p) },
	}
	c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
		if d.State == nil || deps().Store == nil {
			return nil, noGame(d.Target.ID, "target")
		}
		ctx, tenant := d.Context(), d.Principal.TenantID
		w, err := ReadGame(ctx, live.StoreFor(ctx, deps().Store), tenant, d.Target.ID)
		if err != nil {
			return nil, problem("", "", "the game cannot be read: "+err.Error(), "")
		}
		if w == nil {
			return nil, noGame(d.Target.ID, "target")
		}
		made, err := AreasOf(ctx, live.StoreFor(ctx, deps().Store), tenant, w.Game.ID)
		if err != nil {
			return nil, problem("", "", "the areas cannot be read: "+err.Error(), "")
		}
		parts := map[string]*story.Area{}
		var ids []string
		for id, a := range w.assemble().Areas {
			if a.Layout != nil {
				parts[id] = a
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		if len(ids) == 0 {
			return nil, problem("no_layouts", "target", "no area of the game has a layout to make it from", "give one of its area parts a layout, or make the areas by hand with game.createArea")
		}

		var events []live.NewEvent
		var undo []live.Op
		fresh := map[string]*GameArea{}
		for _, id := range ids {
			if _, ok := made[id]; ok {
				continue
			}
			t := live.Target{Area: live.AreaDefinitions, Type: AreaType, ID: GameAreaID(w.Game.ID, id)}
			raw, err := d.Read(AreasProjector, t)
			if err != nil {
				return nil, problem("", "", "the areas cannot be read: "+err.Error(), "")
			}
			var was GameArea
			if raw != nil {
				if err := json.Unmarshal(raw, &was); err != nil {
					return nil, problem("", "", "the area cannot be read: "+err.Error(), "")
				}
				if !was.Deleted || was.Game != w.Game.ID || was.Part != id {
					// made meanwhile, or somebody's who took it out of the game
					return nil, problem("area_exists", "target", fmt.Sprintf("the area %q (%s) is there already but is not this game's %q", was.Name, t.ID, id), "say with game.setArea that it is, or delete it")
				}
				events = append(events, live.NewEvent{Type: EventRestored, Target: &t, Data: areaChange{}})
				made[id] = was
			} else {
				a, why := laidOut(w.Game.ID, t.ID, parts[id])
				if why != "" {
					return nil, problem("layout_wrong", "target", fmt.Sprintf("the layout of the area %q: %s", id, why), "change the area part's layout with game.changePart")
				}
				fresh[id] = a
			}
			undo = append(undo, live.OpOf("game.deleteArea", t.ID, map[string]any{}))
		}
		// Where a door leads, now that each area has an id
		at := func(part string) string {
			if a, ok := made[part]; ok {
				return a.ID
			}
			if a, ok := fresh[part]; ok {
				return a.ID
			}
			return ""
		}
		for _, id := range ids {
			for _, door := range doorsOf(parts[id].Layout) {
				to := at(door.leads)
				if to == "" {
					continue
				}
				if a := fresh[id]; a != nil {
					if in, _, ok := door.find(*a); ok {
						a.link(in, to)
					}
					continue
				}
				// as the command sees it, which the commit then expects
				a := made[id]
				t := live.Target{Area: live.AreaDefinitions, Type: AreaType, ID: a.ID}
				raw, err := d.Read(AreasProjector, t)
				if err != nil || json.Unmarshal(raw, &a) != nil {
					return nil, problem("", "", "the areas cannot be read", "try again")
				}
				in, link, ok := door.find(a)
				if !ok || link != "" {
					continue
				}
				events = append(events, live.NewEvent{Type: EventLinked, Target: &t, Data: areaChange{ID: in, Link: to}})
				undo = append([]live.Op{live.OpOf("game.linkDoor", a.ID, map[string]any{"id": in, "area": ""})}, undo...)
			}
		}
		for _, id := range ids {
			if a := fresh[id]; a != nil {
				t := live.Target{Area: live.AreaDefinitions, Type: AreaType, ID: a.ID}
				events = append(events, live.NewEvent{Type: EventCreated, Target: &t, Data: areaChange{Area: a}})
			}
		}
		d.Undo("", undo...)
		return events, nil
	}
	live.Commands.Register(reg, c)
}
