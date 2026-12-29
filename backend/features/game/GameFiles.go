package game

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/ground"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// A game as files, both ways (forge 393c-3): the game.files query gives
// them by their paths, game.putFiles changes several in one commit, and
// game.create makes a game of them. An area's file holds its layout as the
// area stands in the Area editor, so putting one there lays the area out.

const (
	// MaxFiles bounds what one command takes of files, in bytes.
	MaxFiles = 4 << 20
	// EventLaid is an area laid out anew, whole.
	EventLaid = "laid" // {area: {pieceSet, width, depth, pieces, npcs, things, land}}
)

// LayoutOf is an area as a layout; leads gives the area part a door's link
// is ("" for an area outside the game). Nil when nothing is placed in it and
// it is flat.
func LayoutOf(a GameArea, leads func(area string) string) *story.Layout {
	if len(a.Pieces)+len(a.Things)+len(a.Air) == 0 && a.Land == nil {
		return nil
	}
	l := &story.Layout{PieceSet: a.PieceSet, Width: a.Width, Depth: a.Depth, Land: a.landWhole(), Air: a.Air}
	for _, p := range a.Pieces {
		l.Pieces = append(l.Pieces, story.LaidPiece{ID: p.ID, Piece: p.Piece, X: p.X, Z: p.Z, Rot: p.Rot, Leads: leads(p.Link)})
	}
	for _, n := range a.Npcs {
		l.People = append(l.People, story.LaidPerson{ID: n.ID, Name: n.Name, Kind: n.Kind, X: n.X, Z: n.Z, Facing: n.Facing, Dialogue: n.Dialogue})
	}
	for _, t := range a.Things {
		l.Things = append(l.Things, laidOf(t, leads(t.Link)))
	}
	return l.Settled()
}

// Paths are the game's files by their paths, its areas as they stand.
func (w *WholeGame) Paths() map[string]json.RawMessage {
	out := story.Paths(w.files())
	parts := map[string]string{}
	for part, a := range w.Areas {
		parts[a.ID] = part
	}
	kind, _ := story.KindOf("area")
	for part, a := range w.Areas {
		raw, ok := out[kind.Path(part)]
		if !ok {
			continue // its part was taken out of the game
		}
		var v story.Area
		if json.Unmarshal(raw, &v) != nil {
			continue
		}
		v.Layout = LayoutOf(a, func(id string) string { return parts[id] })
		laid, _ := json.Marshal(v)
		if value, err := kind.Read(part, laid); err == nil {
			out[kind.Path(part)] = value
		}
	}
	return out
}

// GameFiles is what the game.files query gives.
type GameFiles struct {
	Game  string                     `json:"game"`
	Files map[string]json.RawMessage `json:"files"`
}

const filesArg = `"description":"Files by their paths in the game's folder, each what its file holds: {\"story/steps/arrive.json\": {\"id\": \"arrive\", …}} (game.partKinds gives each kind's folder and fields)`

// layArgs is an area whole, as game.layArea takes it.
type layArgs struct {
	PieceSet string       `json:"pieceSet"`
	Width    int          `json:"width"`
	Depth    int          `json:"depth"`
	Pieces   []Placement  `json:"pieces"`
	Npcs     []Npc        `json:"npcs,omitempty"`
	Things   []Thing      `json:"things,omitempty"`
	Land     *ground.Land `json:"land,omitempty"`
	Air      []story.Air  `json:"air,omitempty"`
}

func layOf(a GameArea) layArgs {
	out := layArgs{PieceSet: a.PieceSet, Width: a.Width, Depth: a.Depth, Pieces: []Placement{}, Land: a.landWhole(), Air: a.Air}
	for _, id := range slices.Sorted(maps.Keys(a.Pieces)) {
		out.Pieces = append(out.Pieces, a.Pieces[id])
	}
	for _, id := range slices.Sorted(maps.Keys(a.Npcs)) {
		out.Npcs = append(out.Npcs, a.Npcs[id])
	}
	for _, id := range slices.Sorted(maps.Keys(a.Things)) {
		out.Things = append(out.Things, a.Things[id])
	}
	return out
}

func sameLay(a, b GameArea) bool {
	x, _ := json.Marshal(layOf(a))
	y, _ := json.Marshal(layOf(b))
	return bytes.Equal(x, y)
}

func contributeGameFiles(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.files", Source: source}, Title: "A game as files",
		Description: "A game as the files of its folder: {game, files: {<path>: what the file holds}}, whole or not, each of its areas laid out as it stands in the Area editor; null when there is no such game. game.putFiles changes them.",
		Params:      json.RawMessage(`{"type":"object","properties":{"game":{"type":"string","description":"The game's id"},` + branchParam + `},"required":["game"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"game":"the-mill"}`)},
		Action:      "game.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p gameParams
			_ = json.Unmarshal(f.Params(), &p)
			return valueOfGame(f, p, true, func(w *WholeGame) any {
				w, err := forReader(f, w)
				if err != nil {
					return nil
				}
				return GameFiles{Game: w.Game.ID, Files: w.Paths()}
			})
		},
	})

	put := live.Command{
		Descriptor: extensions.Descriptor{ID: "game.putFiles", Source: source}, Title: "Change several parts of a game",
		Description: "Puts, changes and removes several parts of a game in one commit, undone as one: each by the path of its file, whole, or null to take it out; game.json sets the title and description. An area's layout lays out the area made of it anew. With whole, refused unless the game is whole afterwards, so a player never meets half a change. Parts not named stay as they are, and one that is the same already is left alone.",
		Area:        live.AreaDefinitions, TargetType: GameType, Projection: GamesProjector,
		Args: json.RawMessage(`{"type":"object","properties":{
  "files":{"type":"object",` + filesArg + `, or null to take the part out"},
  "whole":{"type":"boolean","description":"Refuse the change unless the game is whole with it"}},"required":["files"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"files":{"items/rope.json":{"id":"rope","title":"A rope"},"items/mint.json":null}}`)},
		Events:   []string{EventChanged, EventPut, EventDeleted, EventLaid},
		Action:   "game.write",
		Resource: func(p features.Principal, _ live.Target) string { return Resource(p) },
		Report: func(args features.ServiceArgs, t live.Target, seq uint64) any {
			return reportOf(args, deps(), t.ID, t, seq)
		},
	}
	put.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
		var g Game
		if d.State == nil || json.Unmarshal(d.State, &g) != nil || g.Deleted || deps().Store == nil {
			return nil, noGame(d.Target.ID, "target")
		}
		var a struct {
			Files map[string]json.RawMessage `json:"files"`
			Whole bool                       `json:"whole"`
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if len(d.Args) > MaxFiles {
			return nil, tooMuch()
		}
		w, err := ReadGame(d.Context(), live.StoreFor(d.Context(), deps().Store), d.Principal.TenantID, g.ID)
		if err != nil {
			return nil, problem("", "", "the game cannot be read: "+err.Error(), "")
		}
		if w == nil {
			return nil, noGame(d.Target.ID, "target")
		}
		made, err := AreasOf(d.Context(), live.StoreFor(d.Context(), deps().Store), d.Principal.TenantID, g.ID)
		if err != nil {
			return nil, problem("", "", "the areas cannot be read: "+err.Error(), "")
		}
		events, undo, ps := putFiles(d, g, w, made, a.Files)
		if ps != nil {
			return nil, ps
		}
		if a.Whole && len(events) > 0 {
			if check := w.Check(); !check.OK {
				return nil, problem("game_not_whole", "args.files", strings.TrimPrefix(check.File+": "+check.Message, ": "), "send what it names too, or leave whole out")
			}
		}
		d.Undo("", undo...)
		return events, nil
	}
	live.Commands.Register(reg, put)

	lay := live.Command{
		Descriptor: extensions.Descriptor{ID: "game.layArea", Source: source}, Title: "Lay an area out anew",
		Description: "Replaces everything in an area at once: its piece set, its size, all its pieces, everybody standing in it, the things in it, its land (flat without any) and its light and weather. To change one thing, use game.placePiece, game.movePiece or game.placeNpc.",
		Area:        live.AreaDefinitions, TargetType: AreaType, Projection: AreasProjector,
		Args: json.RawMessage(`{"type":"object","properties":{
  "pieceSet":{"type":"string","description":"The piece set it is laid out from (game.pieceSets lists them)"},
  "width":{"type":"integer","minimum":1,"maximum":64,"description":"Cells from west to east"},
  "depth":{"type":"integer","minimum":1,"maximum":64,"description":"Cells from north to south"},
  "pieces":{"type":"array","description":"Every piece, each with an id of its own","items":{"type":"object","properties":{"id":{"type":"string","description":"The piece's id, unique in the area"},` + placementSchema + `},"required":["id","piece","x","z"]}},
  "npcs":{"type":"array","description":"Everybody standing in it","items":{"type":"object","properties":{"id":{"type":"string","description":"Their id, unique in the area"},"name":{"type":"string","description":"Their name"},"kind":{"type":"string","description":"How they look, e.g. farmer"},"x":{"type":"number","description":"Metres from the west edge"},"z":{"type":"number","description":"Metres from the north edge"},"facing":{"type":"number","description":"Radians, 0 facing north, clockwise"},"dialogue":{"type":"string","description":"What they say"}},"required":["id","name","x","z"]}},
  "things":{"type":"array","description":"Every one of the game's models standing in it","items":{"type":"object","properties":{"id":{"type":"string","description":"The thing's id, unique in the area"},` + thingSchema + `,"link":{"type":"string","description":"The area its door leads to"}},"required":["id","model","x","z"]}},
  "land":{"type":"object","description":"The land under it, as game.setLand takes it; flat when left out","properties":{"water":{"type":"integer","description":"How high the water stands, in tenths of a metre"},"heights":{"type":"array","description":"The height of each corner of the cells in tenths of a metre, a row for each line between cells","items":{"type":"array","items":{"type":"integer"}}}},"required":["heights"]},
  "air":{` + airSchema + `,"description":"Its light and weather, as game.setAir takes it"}},"required":["pieceSet","width","depth","pieces"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"pieceSet":"farmland","width":6,"depth":6,"pieces":[{"id":"oak","piece":"tree","x":2,"z":3,"rot":0}]}`)},
		Events:   []string{EventLaid},
		Action:   "game.write",
		Resource: func(p features.Principal, _ live.Target) string { return Resource(p) },
	}
	lay.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
		var was GameArea
		if d.State == nil || json.Unmarshal(d.State, &was) != nil || was.Deleted {
			return nil, problem("area_not_found", "target", fmt.Sprintf("there is no area %q", d.Target.ID), "list the areas with the game.areas query")
		}
		var a layArgs
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		l := &story.Layout{PieceSet: a.PieceSet, Width: a.Width, Depth: a.Depth, Land: a.Land, Air: a.Air}
		links := map[string]string{}
		for _, p := range a.Pieces {
			l.Pieces = append(l.Pieces, story.LaidPiece{ID: p.ID, Piece: p.Piece, X: p.X, Z: p.Z, Rot: p.Rot})
			links[p.ID] = p.Link
		}
		for _, n := range a.Npcs {
			l.People = append(l.People, story.LaidPerson{ID: n.ID, Name: n.Name, Kind: n.Kind, X: n.X, Z: n.Z, Facing: n.Facing, Dialogue: n.Dialogue})
		}
		for _, t := range a.Things {
			l.Things = append(l.Things, laidOf(t, ""))
			links[t.ID] = t.Link
			if ps := thingModel(d, was.Game, t.Model); ps != nil && !was.shows(t.Model) {
				return nil, ps
			}
		}
		now, why := laidOut(was.Game, was.ID, &story.Area{ID: was.Part, Title: was.Name, Layout: l})
		if why != "" {
			return nil, problem("layout_wrong", "args", why, "place pieces on free cells where their edges meet their neighbours'")
		}
		for id, link := range links {
			if link != "" && !live.ValidToken(link) {
				return nil, problem("", "args.pieces", fmt.Sprintf("%q is not an area's id", link), "")
			}
			now.link(id, link)
		}
		if sameLay(was, *now) {
			d.Undo("")
			return nil, nil
		}
		d.Undo("", live.OpOf("game.layArea", was.ID, layOf(was)))
		return []live.NewEvent{{Type: EventLaid, Data: areaChange{Area: now}}}, nil
	}
	live.Commands.Register(reg, lay)
}

func tooMuch() []live.Problem {
	return problem("", "args.files", fmt.Sprintf("one change holds at most %d MB of files", MaxFiles>>20), "send them in several, whole left out until the last")
}

// putFiles works out what puts files in the game w, which it changes with
// them: the events, and the ops that take them back.
func putFiles(d live.Decision, g Game, w *WholeGame, made map[string]GameArea, files map[string]json.RawMessage) ([]live.NewEvent, []live.Op, []live.Problem) {
	at := func(path string) string { return "args.files[" + path + "]" }
	var events []live.NewEvent
	back := map[string]json.RawMessage{}
	var relaid []live.Op
	for _, path := range slices.Sorted(maps.Keys(files)) {
		raw := files[path]
		gone := len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null"
		if path == story.GameFile {
			if gone {
				return nil, nil, problem("", at(path), "a game keeps its game.json", "delete the game with game.delete")
			}
			said, _, err := story.Parts(map[string]json.RawMessage{path: raw})
			if err != nil {
				return nil, nil, problem("part_wrong", at(path), err.Error(), "")
			}
			if said.Format != story.Format {
				return nil, nil, problem("", at(path), fmt.Sprintf("its format is %d; this server reads format %d", said.Format, story.Format), "")
			}
			title, ps := checkTitle(said.Title)
			if ps != nil {
				return nil, nil, ps
			}
			description, ps := checkDescription(said.Description)
			if ps != nil {
				return nil, nil, ps
			}
			if title != g.Title || description != g.Description {
				back[path] = story.Paths(story.Game{ID: g.ID, Title: g.Title, Description: g.Description, Format: g.Format}, nil)[path]
				events = append(events, live.NewEvent{Type: EventChanged, Data: gameChange{Title: &title, Description: &description}})
			}
			continue
		}
		k, id, ok := story.PartOf(path)
		if !ok || !k.Single && !live.ValidToken(id) {
			return nil, nil, problem("", at(path), fmt.Sprintf("%s: a game has no such file", path), "game.partKinds gives each kind's folder")
		}
		t := partTarget(g.ID, k.ID, id)
		state, err := d.Read(PartsProjector, t)
		if err != nil {
			return nil, nil, problem("", "", "the game's parts cannot be read: "+err.Error(), "")
		}
		var was Part
		if state != nil {
			if err := json.Unmarshal(state, &was); err != nil {
				return nil, nil, problem("", "", "the part cannot be read: "+err.Error(), "")
			}
			if was.Deleted {
				was = Part{}
			}
		}
		had := was.Kind != ""
		if gone {
			if had {
				back[path] = was.Value
				events = append(events, live.NewEvent{Type: EventDeleted, Target: &t, Data: partChange{Game: g.ID, Kind: k.ID, ID: id}})
				delete(w.Parts, partKey(was))
			}
			continue
		}
		value, err := k.Read(id, raw)
		if err != nil {
			return nil, nil, problem("part_wrong", at(path), err.Error(), fmt.Sprintf("a %s holds %s", k.ID, k.Fields()))
		}
		if len(value) > MaxPart {
			return nil, nil, problem("", at(path), fmt.Sprintf("a part holds at most %d KB", MaxPart>>10), "")
		}
		if !had || !story.Same(path, was.Value, value) {
			back[path] = json.RawMessage(`null`)
			if had {
				back[path] = was.Value
			}
			now := Part{Game: g.ID, Kind: k.ID, ID: id, Value: value}
			events = append(events, live.NewEvent{Type: EventPut, Target: &t, Data: partChange{Game: g.ID, Kind: k.ID, ID: id, Value: value}})
			w.Parts[partKey(now)] = now
		}
		if k.ID != "area" {
			continue
		}
		event, undo, ps := relay(d, at(path), id, value, made)
		if ps != nil {
			return nil, nil, ps
		}
		if event != nil {
			events = append(events, *event)
			relaid = append(relaid, *undo)
		}
	}
	var undo []live.Op
	if len(back) > 0 {
		undo = append(undo, live.OpOf("game.putFiles", g.ID, map[string]any{"files": back}))
	}
	// after the parts, whose old layouts may be older than the areas were
	return events, append(undo, relaid...), nil
}

// relay lays the area made of a part out as its file now says, if it is
// made and the file says how.
func relay(d live.Decision, path, part string, value json.RawMessage, made map[string]GameArea) (*live.NewEvent, *live.Op, []live.Problem) {
	area, ok := made[part]
	var v story.Area
	if !ok || json.Unmarshal(value, &v) != nil || v.Layout == nil {
		return nil, nil, nil
	}
	t := live.Target{Area: live.AreaDefinitions, Type: AreaType, ID: area.ID}
	raw, err := d.Read(AreasProjector, t)
	var was GameArea
	if err != nil || raw == nil || json.Unmarshal(raw, &was) != nil {
		return nil, nil, problem("", "", "the areas cannot be read", "try again")
	}
	now, why := laidOut(was.Game, was.ID, &v)
	if why != "" {
		return nil, nil, problem("layout_wrong", path, why, "")
	}
	inGame := map[string]bool{}
	for _, a := range made {
		inGame[a.ID] = true
	}
	for _, p := range v.Layout.Settled().Pieces {
		pl := now.Pieces[p.ID]
		old := was.Pieces[p.ID]
		switch {
		case p.Leads != "":
			pl.Link = made[p.Leads].ID
		case old.Piece == pl.Piece && !inGame[old.Link]:
			pl.Link = old.Link // it leads out of the game, which no file says
		}
		now.Pieces[p.ID] = pl
	}
	for _, x := range v.Layout.Settled().Things {
		if x.Leads != "" {
			now.link(x.ID, made[x.Leads].ID)
		} else if old := was.Things[x.ID]; old.Model == x.Model && !inGame[old.Link] {
			now.link(x.ID, old.Link)
		}
	}
	if sameLay(was, *now) {
		return nil, nil, nil
	}
	undo := live.OpOf("game.layArea", was.ID, layOf(was))
	return &live.NewEvent{Type: EventLaid, Target: &t, Data: areaChange{Area: now}}, &undo, nil
}
