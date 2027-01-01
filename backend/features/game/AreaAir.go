package game

import (
	"encoding/json"
	"reflect"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// An area's light and weather (forge 394g-5): a list whose first entry that
// holds is what is seen, by the hour or by what has happened in the story.

// EventAir replaces an area's air.
const EventAir = "air" // {air}

const (
	airSchema = `"type":"array","maxItems":24,"items":{"type":"object","additionalProperties":false,"properties":{
  "title":{"type":"string","description":"What to call it, e.g. Morning fog"},
  "from":{"type":"number","minimum":0,"maximum":24,"description":"The hour of the day it begins; with to, or neither for any hour"},
  "to":{"type":"number","minimum":0,"maximum":24,"description":"The hour it ends; smaller than from, it lasts over midnight"},
  "when":{"type":"string","description":"A condition of the story while it is so, as a step's ready is written, e.g. done.storm"},
  "light":{"type":"string","description":"The color of the light, #rrggbb"},
  "bright":{"type":"number","minimum":0,"maximum":3,"description":"How much light there is, 1 as usual"},
  "sky":{"type":"string","description":"The color of the sky and of the fog by day, #rrggbb; it is drawn dark by night"},
  "sight":{"type":"number","minimum":5,"maximum":5000,"description":"How many metres one sees: 25 is thick fog, 80 is mist; left out, there is none"},
  "falls":{"type":"string","enum":["rain","snow"],"description":"What falls"},
  "much":{"type":"number","minimum":0,"maximum":1,"description":"How much of it, 0.5 when left out"},
  "lies":{"type":"number","minimum":0,"maximum":1,"description":"How much snow lies on the ground, the roofs and the trees, whether or not any falls: 0.3 is a first dusting, 1 is deep; left out, there is none"},
  "wind":{"type":"number","minimum":0,"maximum":50,"description":"Metres a second, which slants what falls: 3 is a breeze, 20 a gale"},
  "windFrom":{"type":"string","enum":["north","northeast","east","southeast","south","southwest","west","northwest"],"description":"Where the wind comes from; west when left out"}}}`
	noWeatherInside = "neither rain, snow, wind nor fog comes into a room: only light, bright and sky go with one"
)

// airWrong says why air cannot be an area's with this piece set.
func airWrong(air []story.Air, set *PieceSet) string {
	if why := story.CheckAir(air); why != "" {
		return why
	}
	if set.Interior {
		for _, a := range air {
			if a.Falls != "" || a.Wind != 0 || a.Sight != 0 || a.Lies != nil {
				return noWeatherInside
			}
		}
	}
	return ""
}

func contributeAreaAir(register func(live.Command, areaDecide), alive func(live.Decision, GameArea, bool) (*PieceSet, []live.Problem)) {
	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.setAir"}, Title: "Set the light and weather of an area",
		Description: "Sets an area's light and weather whole: a list, of which the first entry that holds is what is seen there, between two hours, while a condition of the story holds, or always. So put what the story brings, such as a storm, before what comes every morning. An entry changes the light, the sky, how far one sees through fog, rain or snow with the wind, and the snow that lies; what it leaves out stays as usual. Without any, an area is lit by the hour alone. Give the entries there are too (game.describeArea), or they go.",
		Args:        json.RawMessage(`{"type":"object","properties":{"air":{` + airSchema + `,"description":"Every entry, the one that comes first of those that hold is seen; [] for none"}},"required":["air"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"air":[{"title":"The storm","when":"done.storm","sky":"#4a525c","bright":0.5,"falls":"rain","much":0.9,"wind":14,"windFrom":"southwest"},{"title":"Morning fog","from":5,"to":10,"sky":"#c9d2d6","light":"#ffe9cf","bright":0.8,"sight":35}]}`),
			json.RawMessage(`{"air":[]}`)},
		Events: []string{EventAir},
	}, func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		set, ps := alive(d, a, exists)
		if ps != nil {
			return nil, ps
		}
		var in struct {
			Air []story.Air `json:"air"`
		}
		if err := json.Unmarshal(d.Args, &in); err != nil {
			return nil, problem("", "args.air", err.Error(), "")
		}
		if why := airWrong(in.Air, set); why != "" {
			return nil, problem("air_wrong", "args.air", why, "")
		}
		if len(in.Air)+len(a.Air) == 0 || reflect.DeepEqual(in.Air, a.Air) {
			d.Undo("")
			return nil, nil
		}
		was := a.Air
		if was == nil {
			was = []story.Air{}
		}
		d.Undo("", live.OpOf("game.setAir", d.Target.ID, map[string]any{"air": was}))
		return []live.NewEvent{{Type: EventAir, Data: areaChange{Air: in.Air}}}, nil
	})
}
