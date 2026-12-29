package game

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/ground"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Areas: a story game's places, laid out from a piece set's
// pieces on a grid of 10 × 10 m cells. An area is a definition on the def
// stream (type gameArea, projector game.areas); placing, moving and
// removing a piece are ops with inverses, each checked by Fit, so the
// server refuses a piece that covers another or whose edges do not meet
// its neighbours'.

const (
	// AreaType is an area's target type on the def stream.
	AreaType = "gameArea"
	// AreasProjector folds each area, keyed gameArea.<id>.
	AreasProjector = "game.areas"
	// MaxAreaCells bounds an area's width and depth in cells.
	MaxAreaCells = 64
)

// Events of an area, beside created, changed, deleted and restored.
const (
	EventPlaced  = "placed"  // {placement}
	EventMoved   = "moved"   // {placement}
	EventRemoved = "removed" // {id}
	// Doors and people
	EventLinked     = "linked"     // {id, link}
	EventNpcPlaced  = "npcPlaced"  // {npc}
	EventNpcMoved   = "npcMoved"   // {npc}
	EventNpcRemoved = "npcRemoved" // {id}
	// The game's own models (394g-4)
	EventThingPlaced  = "thingPlaced"  // {thing}
	EventThingMoved   = "thingMoved"   // {thing}
	EventThingRemoved = "thingRemoved" // {id}
)

// Npc is a person standing in an area: where, facing which way, and
// what they say when the player talks to them.
type Npc struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind,omitempty"` // a look, e.g. farmer
	X        float64 `json:"x"`              // metres from the west edge
	Z        float64 `json:"z"`              // metres from the north edge
	Facing   float64 `json:"facing"`         // radians, 0 facing north, clockwise
	Dialogue string  `json:"dialogue,omitempty"`
}

// GameArea is an area definition as the projection keeps it.
type GameArea struct {
	ID        string               `json:"id"`
	Name      string               `json:"name"`
	PieceSet  string               `json:"pieceSet"`
	Width     int                  `json:"width"`
	Depth     int                  `json:"depth"`
	Pieces    map[string]Placement `json:"pieces"`
	Npcs      map[string]Npc       `json:"npcs,omitempty"`
	Things    map[string]Thing     `json:"things,omitempty"` // the game's own models (394g-4)
	Land      *ground.Land         `json:"land,omitempty"`   // none is flat (394g-2)
	Air       []story.Air          `json:"air,omitempty"`    // its light and weather, the first that holds (394g-5)
	Game      string               `json:"game,omitempty"`   // the game it belongs to (393c-2), none for the built-in story's
	Part      string               `json:"part,omitempty"`   // which of the game's areas it is
	Deleted   bool                 `json:"deleted,omitempty"`
	Version   uint64               `json:"version"`
	CreatedAt time.Time            `json:"createdAt"`
	UpdatedAt time.Time            `json:"updatedAt"`
}

const areaFields = `{id, name, pieceSet, width, depth (cells of the set's size, 10 m for farmland), pieces: {<id>: {id, piece, x, z, rot, link (the area a door leads to)}}, npcs: {<id>: {id, name, kind, x, z (metres), facing, dialogue}}, things: {<id>: {id, model, x, z (metres), facing, scale, through, link}} (the game's own models standing in it), land ({water, heights} in tenths of a metre, a row of corners for each line between cells; none is flat), air (its light and weather, a list whose first entry that holds is seen: {title, from, to, when, light, bright, sky, sight, falls, much, wind, windFrom}), game (the game it belongs to; none plays the built-in story), part (which of that game's areas it is), deleted, version, createdAt, updatedAt}`

type areaChange struct {
	Area      *GameArea   `json:"area,omitempty"`
	Name      string      `json:"name,omitempty"`
	Width     int         `json:"width,omitempty"`
	Depth     int         `json:"depth,omitempty"`
	Placement *Placement  `json:"placement,omitempty"`
	ID        string      `json:"id,omitempty"`
	Link      string      `json:"link,omitempty"`
	Npc       *Npc        `json:"npc,omitempty"`
	Thing     *Thing      `json:"thing,omitempty"`
	Air       []story.Air `json:"air,omitempty"`
	Game      *string     `json:"game,omitempty"`
	Part      *string     `json:"part,omitempty"`
	landChange
}

func foldArea(f live.Fold) (json.RawMessage, error) {
	var a GameArea
	if f.State != nil {
		if err := json.Unmarshal(f.State, &a); err != nil {
			return nil, err
		}
	}
	var c areaChange
	if err := json.Unmarshal(f.Event.Data, &c); err != nil {
		return nil, err
	}
	if a.Pieces == nil {
		a.Pieces = map[string]Placement{}
	}
	switch f.Event.Type {
	case EventCreated:
		if c.Area == nil {
			return f.State, nil
		}
		a = *c.Area
		if a.Pieces == nil {
			a.Pieces = map[string]Placement{}
		}
		a.CreatedAt = f.Event.Time
	case EventChanged:
		if c.Name != "" {
			a.Name = c.Name
		}
		if c.Width > 0 {
			a.Width = c.Width
		}
		if c.Depth > 0 {
			a.Depth = c.Depth
		}
		if c.Game != nil {
			a.Game = *c.Game
		}
		if c.Part != nil {
			a.Part = *c.Part
		}
	case EventPlaced, EventMoved:
		if c.Placement == nil {
			return f.State, nil
		}
		a.Pieces[c.Placement.ID] = *c.Placement
	case EventRemoved:
		delete(a.Pieces, c.ID)
	case EventLinked:
		if pl, ok := a.Pieces[c.ID]; ok {
			pl.Link = c.Link
			a.Pieces[c.ID] = pl
		} else if t, ok := a.Things[c.ID]; ok {
			t.Link = c.Link
			a.Things[c.ID] = t
		}
	case EventNpcPlaced, EventNpcMoved:
		if c.Npc == nil {
			return f.State, nil
		}
		if a.Npcs == nil {
			a.Npcs = map[string]Npc{}
		}
		a.Npcs[c.Npc.ID] = *c.Npc
	case EventNpcRemoved:
		delete(a.Npcs, c.ID)
	case EventThingPlaced, EventThingMoved:
		if c.Thing == nil {
			return f.State, nil
		}
		if a.Things == nil {
			a.Things = map[string]Thing{}
		}
		a.Things[c.Thing.ID] = *c.Thing
	case EventThingRemoved:
		delete(a.Things, c.ID)
	case EventLand:
		a.Land = a.shaped(c.landChange)
	case EventAir:
		a.Air = c.Air
	case EventLaid:
		if c.Area == nil {
			return f.State, nil
		}
		a.PieceSet, a.Width, a.Depth, a.Pieces, a.Npcs, a.Things, a.Land, a.Air = c.Area.PieceSet, c.Area.Width, c.Area.Depth, c.Area.Pieces, c.Area.Npcs, c.Area.Things, c.Area.Land, c.Area.Air
		if a.Pieces == nil {
			a.Pieces = map[string]Placement{}
		}
	case EventDeleted:
		a.Deleted = true
	case EventRestored:
		a.Deleted = false
	default:
		return f.State, nil
	}
	a.Version++
	a.UpdatedAt = f.Event.Time
	return json.Marshal(a)
}

// NewAreaID is a new area's id.
func NewAreaID() string { return "a" + strconv.FormatUint(features.NewTSID(), 10) }

// NewPieceID is a new placement's id, unique in its area.
func NewPieceID() string { return "p" + strconv.FormatUint(features.NewTSID(), 36) }

const placementSchema = `"piece":{"type":"string","description":"The piece's id in the area's piece set, e.g. farmhouse (game.pieceSet lists them)"},
  "x":{"type":"integer","minimum":0,"description":"The cell of the footprint's north-west corner after turning, from the west edge"},
  "z":{"type":"integer","minimum":0,"description":"That cell from the north edge"},
  "rot":{"type":"integer","minimum":0,"maximum":3,"description":"Turns of 90° clockwise seen from above (0 to 3)"},
  "link":{"type":"string","description":"For a door piece: the area it leads to (game.linkDoor sets it later)"}`

func contributeAreas(reg *extensions.Registry, deps func() Deps) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: AreasProjector, Source: source}, Title: "Game areas",
		Description: "Each game area definition, keyed gameArea.<id>: " + areaFields,
		Area:        live.AreaDefinitions, Types: []string{AreaType}, Fold: foldArea, Branchable: true, Format: 1, // 1: things, land and air (394g)
	})
	register := func(c live.Command, decide func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem)) {
		c.Source = source
		c.Area, c.TargetType, c.Projection = live.AreaDefinitions, AreaType, AreasProjector
		c.Action = "game.write"
		c.Resource = func(p features.Principal, _ live.Target) string { return Resource(p) }
		c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
			var a GameArea
			exists := d.State != nil
			if exists {
				if err := json.Unmarshal(d.State, &a); err != nil {
					return nil, problem("", "", "the area cannot be read: "+err.Error(), "")
				}
			}
			return decide(d, a, exists)
		}
		live.Commands.Register(reg, c)
	}
	missing := func(d live.Decision) []live.Problem {
		return problem("area_not_found", "target", fmt.Sprintf("there is no area %q", d.Target.ID), "list the areas with the game.areas query")
	}
	alive := func(d live.Decision, a GameArea, exists bool) (*PieceSet, []live.Problem) {
		if !exists || a.Deleted {
			return nil, missing(d)
		}
		set, ok := PieceSetOf(a.PieceSet)
		if !ok {
			return nil, problem("", "target", fmt.Sprintf("the area's piece set %q is not known", a.PieceSet), "")
		}
		return set, nil
	}
	misfit := func(msg string) []live.Problem {
		return problem("piece_misfit", "args", msg, "place it on free cells where its edges meet its neighbours' (game.describeArea shows the area), or turn it with rot")
	}
	sizeOK := func(path string, n int) []live.Problem {
		if n < 1 || n > MaxAreaCells {
			return problem("", path, fmt.Sprintf("an area is 1 to %d cells across", MaxAreaCells), "")
		}
		return nil
	}

	const inGame = `"game":{"type":"string","description":"The game it belongs to (game.games); none plays the built-in story"},
  "part":{"type":"string","description":"Which of that game's areas it is: the id of one of its area parts"}`
	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.createArea"}, Title: "Make an area",
		Description: "Makes a game area: a place laid out from a piece set's pieces on a grid of 10 × 10 m cells, width cells east to west and depth north to south. Empty at first; place pieces with game.placePiece.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "name":{"type":"string","description":"The area's name, at most 80 characters, e.g. North farm"},
  "pieceSet":{"type":"string","description":"The piece set it is laid out from (farmland by default; game.pieceSets lists them)"},
  "width":{"type":"integer","minimum":1,"maximum":64,"description":"Cells from west to east (16 by default)"},
  "depth":{"type":"integer","minimum":1,"maximum":64,"description":"Cells from north to south (16 by default)"},
  ` + inGame + `},"required":["name"]}`),
		Examples:  []json.RawMessage{json.RawMessage(`{"name":"North farm","pieceSet":"farmland","width":12,"depth":10}`)},
		Events:    []string{EventCreated},
		NewTarget: NewAreaID,
	}, func(d live.Decision, _ GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		if exists {
			return nil, problem("area_exists", "target", fmt.Sprintf("the area %q exists", d.Target.ID), "change it with game.setArea")
		}
		var a struct {
			Name     string `json:"name"`
			PieceSet string `json:"pieceSet"`
			Width    int    `json:"width"`
			Depth    int    `json:"depth"`
			Game     string `json:"game"`
			Part     string `json:"part"`
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		name, ps := checkName(a.Name)
		if ps != nil {
			return nil, ps
		}
		if a.PieceSet == "" {
			a.PieceSet = "farmland"
		}
		if _, ok := PieceSetOf(a.PieceSet); !ok {
			return nil, problem("", "args.pieceSet", fmt.Sprintf("there is no piece set %q", a.PieceSet), "use one game.pieceSets lists")
		}
		if a.Width == 0 {
			a.Width = 16
		}
		if a.Depth == 0 {
			a.Depth = 16
		}
		if ps := sizeOK("args.width", a.Width); ps != nil {
			return nil, ps
		}
		if ps := sizeOK("args.depth", a.Depth); ps != nil {
			return nil, ps
		}
		if ps := inBranchedGame(d, a.Game); ps != nil {
			return nil, ps
		}
		if ps := checkInGame(d, a.Game, a.Part); ps != nil {
			return nil, ps
		}
		d.Undo("", live.OpOf("game.deleteArea", d.Target.ID, map[string]any{}))
		return []live.NewEvent{{Type: EventCreated, Data: areaChange{Area: &GameArea{ID: d.Target.ID, Name: name, PieceSet: a.PieceSet, Width: a.Width, Depth: a.Depth, Game: a.Game, Part: a.Part, Pieces: map[string]Placement{}}}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.setArea"}, Title: "Change an area",
		Description: "Renames an area, changes its size in cells (it cannot shrink past a placed piece), or says which game it belongs to and which of that game's areas it is. An empty game takes it out of its game; another game without a part leaves it none.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "name":{"type":"string","description":"The area's new name"},
  "width":{"type":"integer","minimum":1,"maximum":64,"description":"Cells from west to east"},
  "depth":{"type":"integer","minimum":1,"maximum":64,"description":"Cells from north to south"},
  ` + inGame + `}}`),
		Examples: []json.RawMessage{json.RawMessage(`{"name":"North farm at night"}`), json.RawMessage(`{"width":20,"depth":14}`), json.RawMessage(`{"game":"the-mill","part":"mill"}`)},
		Events:   []string{EventChanged},
	}, func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		set, ps := alive(d, a, exists)
		if ps != nil {
			return nil, ps
		}
		var in struct {
			Name  *string `json:"name"`
			Width int     `json:"width"`
			Depth int     `json:"depth"`
			Game  *string `json:"game"`
			Part  *string `json:"part"`
		}
		if err := json.Unmarshal(d.Args, &in); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		c := areaChange{}
		undo := map[string]any{}
		if in.Name != nil {
			name, ps := checkName(*in.Name)
			if ps != nil {
				return nil, ps
			}
			if name != a.Name {
				c.Name, undo["name"] = name, a.Name
			}
		}
		if in.Width != 0 && in.Width != a.Width {
			if ps := sizeOK("args.width", in.Width); ps != nil {
				return nil, ps
			}
			c.Width, undo["width"] = in.Width, a.Width
		}
		if in.Depth != 0 && in.Depth != a.Depth {
			if ps := sizeOK("args.depth", in.Depth); ps != nil {
				return nil, ps
			}
			c.Depth, undo["depth"] = in.Depth, a.Depth
		}
		game, part := a.Game, a.Part
		if in.Game != nil && *in.Game != game {
			game, part = *in.Game, ""
		}
		if in.Part != nil {
			part = *in.Part
		}
		if game != a.Game || part != a.Part {
			if ps := inBranchedGame(d, game); ps != nil {
				return nil, ps
			}
			if ps := checkInGame(d, game, part); ps != nil {
				return nil, ps
			}
			c.Game, c.Part = &game, &part
			undo["game"], undo["part"] = a.Game, a.Part
		}
		if len(undo) == 0 {
			d.Undo("")
			return nil, nil
		}
		w, dp := a.Width, a.Depth
		if c.Width > 0 {
			w = c.Width
		}
		if c.Depth > 0 {
			dp = c.Depth
		}
		for _, pl := range a.Pieces {
			if p, ok := set.Piece(pl.Piece); ok {
				pw, pd, _ := Turned(p, pl.Rot)
				if pl.X+pw > w || pl.Z+pd > dp {
					return nil, problem("area_shrinks_past_piece", "args", fmt.Sprintf("the %s at cell %d, %d would be outside a %d × %d area", p.Title, pl.X, pl.Z, w, dp), "remove or move it first")
				}
			}
		}
		for _, id := range slices.Sorted(maps.Keys(a.Things)) {
			if t := a.Things[id]; t.X > float64(w)*set.Cell || t.Z > float64(dp)*set.Cell {
				return nil, problem("area_shrinks_past_piece", "args", fmt.Sprintf("the %s at %g, %g m would be outside a %d × %d area", t.Model, t.X, t.Z, w, dp), "remove or move it first")
			}
		}
		d.Undo("", live.OpOf("game.setArea", d.Target.ID, undo))
		return []live.NewEvent{{Type: EventChanged, Data: c}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.placePiece"}, Title: "Place a piece",
		Description: "Places a piece of the area's piece set at a cell, turned in steps of 90°. Refused when it leaves the area, covers another piece, or an edge does not meet its neighbour's (a road's end must meet a road). The piece's id in the area is made when not given and returned in the ack's events.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "id":{"type":"string","description":"The placement's id in the area; made when left out"},
  ` + placementSchema + `},"required":["piece","x","z"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"piece":"farmhouse","x":2,"z":3,"rot":0}`), json.RawMessage(`{"piece":"road","x":3,"z":5}`)},
		Events:   []string{EventPlaced},
	}, func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		set, ps := alive(d, a, exists)
		if ps != nil {
			return nil, ps
		}
		var pl Placement
		if err := json.Unmarshal(d.Args, &pl); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if pl.ID == "" {
			pl.ID = NewPieceID()
		} else if !live.ValidToken(pl.ID) {
			return nil, problem("", "args.id", "a placement's id is letters, digits, - and _", "")
		} else if _, taken := a.Pieces[pl.ID]; taken {
			return nil, problem("piece_exists", "args.id", fmt.Sprintf("the area already has a piece %q", pl.ID), "leave id out to make one, or move it with game.movePiece")
		}
		pl.Rot = ((pl.Rot % 4) + 4) % 4
		if msg := Fit(set, a.Width, a.Depth, a.Pieces, pl); msg != "" {
			return nil, misfit(msg)
		}
		if pl.Link != "" && !live.ValidToken(pl.Link) {
			return nil, problem("", "args.link", "a link is an area's id", "")
		}
		d.Undo("", live.OpOf("game.removePiece", d.Target.ID, map[string]any{"id": pl.ID}))
		return []live.NewEvent{{Type: EventPlaced, Data: areaChange{Placement: &pl}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.movePiece"}, Title: "Move a piece",
		Description: "Moves or turns a placed piece: fields left out keep their value. Refused as game.placePiece would be.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "id":{"type":"string","description":"The placement's id in the area"},
  "x":{"type":"integer","minimum":0,"description":"The new cell from the west edge"},
  "z":{"type":"integer","minimum":0,"description":"The new cell from the north edge"},
  "rot":{"type":"integer","minimum":0,"maximum":3,"description":"The new turn (0 to 3)"}},"required":["id"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"id":"p1","rot":1}`)},
		Events:   []string{EventMoved},
	}, func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		set, ps := alive(d, a, exists)
		if ps != nil {
			return nil, ps
		}
		var in struct {
			ID  string `json:"id"`
			X   *int   `json:"x"`
			Z   *int   `json:"z"`
			Rot *int   `json:"rot"`
		}
		if err := json.Unmarshal(d.Args, &in); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		old, ok := a.Pieces[in.ID]
		if !ok {
			return nil, problem("piece_not_found", "args.id", fmt.Sprintf("the area has no piece %q", in.ID), "")
		}
		pl := old
		if in.X != nil {
			pl.X = *in.X
		}
		if in.Z != nil {
			pl.Z = *in.Z
		}
		if in.Rot != nil {
			pl.Rot = ((*in.Rot % 4) + 4) % 4
		}
		if pl == old {
			d.Undo("")
			return nil, nil
		}
		if msg := Fit(set, a.Width, a.Depth, a.Pieces, pl); msg != "" {
			return nil, misfit(msg)
		}
		d.Undo("", live.OpOf("game.movePiece", d.Target.ID, map[string]any{"id": old.ID, "x": old.X, "z": old.Z, "rot": old.Rot}))
		return []live.NewEvent{{Type: EventMoved, Data: areaChange{Placement: &pl}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.removePiece"}, Title: "Remove a piece",
		Description: "Removes a placed piece from an area.",
		Args:        json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The placement's id in the area"}},"required":["id"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"id":"p1"}`)},
		Events:      []string{EventRemoved},
	}, func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		if _, ps := alive(d, a, exists); ps != nil {
			return nil, ps
		}
		var in struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(d.Args, &in); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		old, ok := a.Pieces[in.ID]
		if !ok {
			d.Undo("") // already gone
			return nil, nil
		}
		back := map[string]any{"id": old.ID, "piece": old.Piece, "x": old.X, "z": old.Z, "rot": old.Rot}
		if old.Link != "" {
			back["link"] = old.Link
		}
		d.Undo("", live.OpOf("game.placePiece", d.Target.ID, back))
		return []live.NewEvent{{Type: EventRemoved, Data: areaChange{ID: old.ID}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.deleteArea"}, Title: "Delete an area",
		Description: "Deletes an area; game.restoreArea brings it back with its pieces.",
		Args:        json.RawMessage(`{"type":"object","properties":{}}`), Examples: []json.RawMessage{json.RawMessage(`{}`)},
		Events: []string{EventDeleted},
	}, func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		if !exists {
			return nil, missing(d)
		}
		if a.Deleted {
			d.Undo("")
			return nil, nil
		}
		d.Undo("", live.OpOf("game.restoreArea", d.Target.ID, map[string]any{}))
		return []live.NewEvent{{Type: EventDeleted, Data: areaChange{}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.restoreArea"}, Title: "Restore an area",
		Description: "Brings back a deleted area.",
		Args:        json.RawMessage(`{"type":"object","properties":{}}`), Examples: []json.RawMessage{json.RawMessage(`{}`)},
		Events: []string{EventRestored},
	}, func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		if !exists {
			return nil, missing(d)
		}
		if !a.Deleted {
			d.Undo("")
			return nil, nil
		}
		d.Undo("", live.OpOf("game.deleteArea", d.Target.ID, map[string]any{}))
		return []live.NewEvent{{Type: EventRestored, Data: areaChange{}}}, nil
	})

	contributeAreaPeople(register, alive, missing)
	contributeAreaThings(register, alive)
	contributeAreaLand(register, alive, deps)
	contributeAreaAir(register, alive)
	areaQueries(reg)
}
