package game

import (
	"math"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// WhereID is the Where in a world node.
const WhereID = "game.where"

// plainLand is world.json for the blueprints that decide by it.
func plainLand(w *story.WorldRules) map[string]any {
	out := map[string]any{}
	if w == nil {
		return out
	}
	if err := asJSON(w, &out); err != nil {
		return map[string]any{}
	}
	delete(out, "outpost")
	return out
}

// planetIn is the planet a world's game has, as the Story package node gives it.
func planetIn(land any) (*story.Planet, error) {
	var w struct {
		Planet *story.Planet `json:"planet"`
	}
	return w.Planet, asJSON(land, &w)
}

func contributeLand(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: WhereID, Source: source, Order: 984}, Title: "Where in a world", Category: "Game",
		Description: "How high a point is over a world's moon and over its planet, wherever its game puts it and however big they are; below 0 is under their ground. near is the lower of the two, for a point that may be over either.",
		Example:     "Where in a world, its planet into the expression that refuses a crop planted off the planet's ground",
		Tags:        []string{"game", "world", "distance"},
		Sample:      cognition.Values{"moon": 1500.0, "planet": 2.5, "near": 2.5},
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "world", Name: "World", Type: "json", Optional: true, Description: "The world, as game.worlds keeps it; none is one with the usual moon"},
			{ID: "land", Name: "Land", Type: "json", Optional: true, Description: "How its game makes worlds, from the Story package node"},
			{ID: "x", Name: "X", Type: "number", Description: "The point's x, in metres from the moon's centre"},
			{ID: "y", Name: "Y", Type: "number", Description: "The point's y"},
			{ID: "z", Name: "Z", Type: "number", Description: "The point's z"},
		}, Out: []cognition.Pin{
			cognition.DataPin("moon", "Moon", "number", "Metres above the moon's highest hills"),
			cognition.DataPin("planet", "Planet", "json", "Metres above the planet's mean ground, or null in a world of no planet"),
			cognition.DataPin("near", "Near", "number", "The lower of the two"),
		}},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var w struct {
				Generator Moon `json:"generator"`
			}
			if err := asJSON(in["world"], &w); err != nil {
				return nil, "", err
			}
			moon := w.Generator
			if moon.Radius == 0 {
				moon = DefaultMoon
			}
			planet, err := planetIn(in["land"])
			if err != nil {
				return nil, "", err
			}
			x, _ := cognition.Get[float64](in, "x")
			y, _ := cognition.Get[float64](in, "y")
			z, _ := cognition.Get[float64](in, "z")
			above := math.Hypot(math.Hypot(x, y), z) - moon.Radius - moon.Amplitude
			if planet == nil {
				return cognition.Values{"moon": above, "planet": nil, "near": above}, "", nil
			}
			over := math.Hypot(math.Hypot(x-planet.At[0], y-planet.At[1]), z-planet.At[2]) - planet.Radius
			return cognition.Values{"moon": above, "planet": over, "near": min(above, over)}, "", nil
		},
	})
}
