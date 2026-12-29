package game

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Things (forge 394g-4): the game's own models standing in an area, in
// metres and turned any way, over its pieces or beside them. What a player
// walks round is worked out from a model's shapes, by the engine.

const (
	// MaxThings bounds the things in an area.
	MaxThings = 500
	// smallest and largest are how much a model may be made smaller or larger.
	smallest, largest = 0.05, 50
)

var tooManyThings = fmt.Sprintf("an area holds at most %d things", MaxThings)

// Thing is one of the game's models standing in an area.
type Thing struct {
	ID      string  `json:"id"`
	Model   string  `json:"model"`
	X       float64 `json:"x"`                 // metres from the west edge, of its middle
	Z       float64 `json:"z"`                 // metres from the north edge
	Facing  float64 `json:"facing"`            // radians, the way its front looks, 0 north, clockwise
	Scale   float64 `json:"scale,omitempty"`   // how large, 1 (as it was made) without it
	Through bool    `json:"through,omitempty"` // the player walks through it
	Link    string  `json:"link,omitempty"`    // the area its door leads to
}

// NewThingID is a new thing's id, unique in its area.
func NewThingID() string { return "t" + strconv.FormatUint(features.NewTSID(), 36) }

func laidOf(t Thing, leads string) story.LaidThing {
	return story.LaidThing{ID: t.ID, Model: t.Model, X: t.X, Z: t.Z, Facing: t.Facing, Scale: t.Scale, Through: t.Through, Leads: leads}
}

func thingOf(l story.LaidThing) Thing {
	return Thing{ID: l.ID, Model: l.Model, X: l.X, Z: l.Z, Facing: l.Facing, Scale: l.Scale, Through: l.Through}.settled()
}

// settled leaves out a scale that changes nothing.
func (t Thing) settled() Thing {
	if t.Scale == 1 {
		t.Scale = 0
	}
	return t
}

// wrong says why a thing cannot be in an area of w by d metres.
func (t Thing) wrong(w, d float64) string {
	switch {
	case math.IsNaN(t.X+t.Z+t.Facing+t.Scale) || t.X < 0 || t.Z < 0 || t.X > w || t.Z > d:
		return fmt.Sprintf("the %s at %g, %g m is not in the %g × %g m area", t.Model, t.X, t.Z, w, d)
	case t.Scale != 0 && (t.Scale < smallest || t.Scale > largest):
		return fmt.Sprintf("the %s can be %g to %g times as large as it was made", t.Model, smallest, float64(largest))
	}
	return ""
}

// link sets where a door leads, a piece's or a thing's.
func (a *GameArea) link(id, to string) {
	if pl, ok := a.Pieces[id]; ok {
		pl.Link = to
		a.Pieces[id] = pl
	} else if t, ok := a.Things[id]; ok {
		t.Link = to
		a.Things[id] = t
	}
}

// shows says whether a model stands in the area already.
func (a GameArea) shows(model string) bool {
	for _, t := range a.Things {
		if t.Model == model {
			return true
		}
	}
	return false
}

// thingModel refuses a model that is not one of the area's game, or of the
// built-in story in an area of no game.
func thingModel(d live.Decision, game, model string) []live.Problem {
	if game != "" {
		return hasPart(d, game, "model", model, "args.model")
	}
	if storyPackage.Models[model] == nil {
		return problem("part_not_found", "args.model", fmt.Sprintf("there is no model %q", model), "say with game.setArea which game the area is of, whose models can stand in it")
	}
	return nil
}

const thingSchema = `"model":{"type":"string","description":"The model: the id of one of the game's model parts (game.describe lists them)"},
  "x":{"type":"number","minimum":0,"description":"Metres of its middle from the area's west edge"},
  "z":{"type":"number","minimum":0,"description":"Metres of its middle from the area's north edge"},
  "facing":{"type":"number","description":"The way its front looks in radians: 0 north, turning clockwise, 3.14 south"},
  "scale":{"type":"number","minimum":0.05,"maximum":50,"description":"How large it is, 1 as it was made"},
  "through":{"type":"boolean","description":"Whether the player walks through it, as through a bush or a banner; else they go round what of it is in the way"}`

func contributeAreaThings(register func(live.Command, areaDecide), alive func(live.Decision, GameArea, bool) (*PieceSet, []live.Problem)) {
	asArgs := func(t Thing) map[string]any {
		scale := t.Scale
		if scale == 0 {
			scale = 1
		}
		return map[string]any{"id": t.ID, "model": t.Model, "x": t.X, "z": t.Z, "facing": t.Facing, "scale": scale, "through": t.Through}
	}
	fits := func(set *PieceSet, a GameArea, t Thing) []live.Problem {
		if why := t.wrong(float64(a.Width)*set.Cell, float64(a.Depth)*set.Cell); why != "" {
			return problem("thing_misplaced", "args", why, "")
		}
		return nil
	}

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.placeThing"}, Title: "Stand a model in an area",
		Description: "Stands one of the game's own models in an area, such as a building, a boat or a lamp made for it: at a point in metres, facing any way, over pieces or beside them. It stands on the land; the player goes round what of it is in the way. Its door is led to another area with game.linkDoor. The thing's id is made when not given and returned in the ack's events.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "id":{"type":"string","description":"The thing's id in the area; made when left out"},
  ` + thingSchema + `,
  "link":{"type":"string","description":"The area its door leads to (game.linkDoor sets it later)"}},"required":["model","x","z"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"model":"inn","x":42,"z":18.5,"facing":3.14}`)},
		Events:   []string{EventThingPlaced},
	}, func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		set, ps := alive(d, a, exists)
		if ps != nil {
			return nil, ps
		}
		var t Thing
		if err := json.Unmarshal(d.Args, &t); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		_, piece := a.Pieces[t.ID]
		_, thing := a.Things[t.ID]
		switch {
		case t.ID == "":
			t.ID = NewThingID()
		case !live.ValidToken(t.ID):
			return nil, problem("", "args.id", "a thing's id is letters, digits, - and _", "")
		case piece || thing:
			return nil, problem("thing_exists", "args.id", fmt.Sprintf("the area already has something called %q", t.ID), "leave id out to make one, or move it with game.moveThing")
		}
		if t.Link != "" && !live.ValidToken(t.Link) {
			return nil, problem("", "args.link", "a link is an area's id", "")
		}
		if len(a.Things) >= MaxThings {
			return nil, problem("too_many_things", "", tooManyThings, "take some out first")
		}
		if ps := thingModel(d, a.Game, t.Model); ps != nil {
			return nil, ps
		}
		if ps := fits(set, a, t); ps != nil {
			return nil, ps
		}
		t = t.settled()
		d.Undo("", live.OpOf("game.removeThing", d.Target.ID, map[string]any{"id": t.ID}))
		return []live.NewEvent{{Type: EventThingPlaced, Data: areaChange{Thing: &t}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.moveThing"}, Title: "Move or change a thing",
		Description: "Moves one of the game's models standing in an area, turns it, makes it larger or smaller, or puts another model in its place: fields left out keep their value.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "id":{"type":"string","description":"The thing's id in the area"},
  ` + thingSchema + `},"required":["id"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"id":"t1","x":44,"facing":1.57}`), json.RawMessage(`{"id":"t1","scale":1.5}`)},
		Events:   []string{EventThingMoved},
	}, func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		set, ps := alive(d, a, exists)
		if ps != nil {
			return nil, ps
		}
		var in struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(d.Args, &in); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		old, ok := a.Things[in.ID]
		if !ok {
			return nil, problem("thing_not_found", "args.id", fmt.Sprintf("the area has no thing %q", in.ID), "game.describeArea lists them")
		}
		t := old
		if err := json.Unmarshal(d.Args, &t); err != nil { // what is left out stays
			return nil, problem("", "args", err.Error(), "")
		}
		t.Link = old.Link
		t = t.settled()
		if t == old {
			d.Undo("")
			return nil, nil
		}
		if t.Model != old.Model {
			if ps := thingModel(d, a.Game, t.Model); ps != nil {
				return nil, ps
			}
		}
		if ps := fits(set, a, t); ps != nil {
			return nil, ps
		}
		d.Undo("", live.OpOf("game.moveThing", d.Target.ID, asArgs(old)))
		return []live.NewEvent{{Type: EventThingMoved, Data: areaChange{Thing: &t}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.removeThing"}, Title: "Remove a thing",
		Description: "Takes one of the game's models out of an area. The model stays in the game.",
		Args:        json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The thing's id in the area"}},"required":["id"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"id":"t1"}`)},
		Events:      []string{EventThingRemoved},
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
		old, ok := a.Things[in.ID]
		if !ok {
			d.Undo("")
			return nil, nil
		}
		back := asArgs(old)
		if old.Link != "" {
			back["link"] = old.Link
		}
		d.Undo("", live.OpOf("game.placeThing", d.Target.ID, back))
		return []live.NewEvent{{Type: EventThingRemoved, Data: areaChange{ID: old.ID}}}, nil
	})
}
