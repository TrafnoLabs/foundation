package game

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"

	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// PaletteOf is what a game has to lay one of its areas with; its areas must
// have been read.
func PaletteOf(w *WholeGame, part string) Palette {
	out := Palette{Models: map[string]float64{}, Dialogues: map[string]bool{}, Areas: map[string]string{}}
	for _, p := range w.Parts {
		switch p.Kind {
		case "model":
			var m story.Model
			if json.Unmarshal(p.Value, &m) == nil {
				out.Models[p.ID] = modelReach(m.Parts)
			}
		case "dialogue":
			out.Dialogues[p.ID] = true
		}
	}
	for id, a := range w.Areas {
		if id != part {
			out.Areas[id] = a.ID
		}
	}
	return out
}

// modelReach is about how far a model goes from its middle over the ground,
// in metres: too much rather than too little for what is turned over. 0 when
// a file made elsewhere says it, which is not opened here.
func modelReach(parts []story.Part) float64 {
	most := 0.0
	for _, p := range parts {
		if p.Asset != "" {
			return 0
		}
		r := 0.0
		size := func(i int) float64 {
			if i < len(p.Size) {
				return p.Size[i]
			}
			return 0
		}
		switch p.Shape {
		case "box":
			r = math.Hypot(size(0), size(2)) / 2
			if p.Turn != nil && (p.Turn[0] != 0 || p.Turn[2] != 0) {
				r = max(r, size(1)/2)
			}
		case "plane":
			r = math.Hypot(size(0), size(1)) / 2
		case "cylinder", "cone":
			long := size(1)
			if r = size(0); p.Shape == "cylinder" {
				r, long = max(r, size(1)), size(2)
			}
			if p.Turn != nil && (p.Turn[0] != 0 || p.Turn[2] != 0) {
				r = max(r, long/2)
			}
		case "ring":
			r = size(1)
		case "torus":
			r = size(0) + size(1)
		case "ball", "disc":
			r = size(0)
		case "":
			if r = modelReach(p.Parts); r == 0 && len(p.Parts) > 0 {
				return 0
			}
		}
		if p.Scale != nil {
			r *= max(math.Abs(p.Scale[0]), math.Abs(p.Scale[2]))
		}
		if p.At != nil {
			r += math.Hypot(p.At[0], p.At[2])
		}
		most = max(most, r)
	}
	return min(30, most)
}

// LaidThere is what an area holds that was not laid from its words, as a
// model is told of it: a picture of letters, at most sketchWide across, and
// what stands there by name.
type LaidThere struct {
	Rows  []string // each headed by how far south it is, in percent
	Heads string   // how far east the columns are
	Names []Laid
}

const sketchWide = 32

// Sketch draws an area for a model: ~ water, = road, T trees, # a building
// or a wall, ^ too steep to walk, . open ground, o something small.
func Sketch(a GameArea, set *PieceSet) LaidThere {
	a.Pieces, a.Npcs, a.Things = unlaid(a.Pieces), unlaid(a.Npcs), unlaid(a.Things)
	at, g, wet := a.at(set), a.Ground(set), a.wet(0)
	each := (max(a.Width, a.Depth) + sketchWide - 1) / sketchWide
	var out LaidThere
	for z := 0; z < a.Depth; z += each {
		row := fmt.Sprintf("%3d ", int(math.Round((float64(z)+float64(each)/2)/float64(a.Depth)*100)))
		for x := 0; x < a.Width; x += each {
			most := byte('.')
			for i := range each * each {
				cx, cz := x+i%each, z+i/each
				if cx >= a.Width || cz >= a.Depth {
					continue
				}
				l := byte('.')
				if id, on := at[[2]int{cx, cz}]; on {
					switch p, _ := set.Piece(a.Pieces[id].Piece); {
					case p.Solid:
						l = '#'
					case hasRoad(p):
						l = '='
					case p.Woods:
						l = 'T'
					case !p.Bare:
						l = 'o'
					}
				}
				if l == '.' && wet(cx, cz) {
					l = '~'
				} else if l == '.' && !g.Walk((float64(cx)+0.5)*set.Cell, (float64(cz)+0.5)*set.Cell) {
					l = '^'
				}
				if strings.IndexByte(".^T~o=#", l) > strings.IndexByte(".^T~o=#", most) {
					most = l
				}
			}
			row += string(most)
		}
		out.Rows = append(out.Rows, strings.TrimRight(row, " "))
	}
	out.Heads = "the columns run from 0 to 100 percent east"
	percent := func(x, z float64) [2]float64 {
		return [2]float64{math.Round(x / (float64(a.Width) * set.Cell) * 100), math.Round(z / (float64(a.Depth) * set.Cell) * 100)}
	}
	for _, pl := range a.Pieces {
		p, _ := set.Piece(pl.Piece)
		if p.Woods || p.Bare || !p.Solid && !p.Door && p.Size[0]*p.Size[1] < 2 {
			continue
		}
		w, d, _ := Turned(p, pl.Rot)
		out.Names = append(out.Names, Laid{ID: pl.ID, Name: p.Title, What: "piece", At: percent((float64(pl.X)+float64(w)/2)*set.Cell, (float64(pl.Z)+float64(d)/2)*set.Cell)})
	}
	for _, n := range a.Npcs {
		out.Names = append(out.Names, Laid{ID: n.ID, Name: n.Name, What: "person", At: percent(n.X, n.Z)})
	}
	for _, t := range a.Things {
		out.Names = append(out.Names, Laid{ID: t.ID, Name: t.Model, What: "model", At: percent(t.X, t.Z)})
	}
	slices.SortFunc(out.Names, func(a, b Laid) int { return strings.Compare(a.What+a.ID, b.What+b.ID) })
	out.Names = out.Names[:min(len(out.Names), 60)]
	return out
}

// SeedOf is a seed that is always the same for the same words.
func SeedOf(words string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(words))
	return h.Sum32()
}

const planSchema = `"type":"object","description":"What is there and about where, each point [percent east, percent south] of the area from its north-west corner","properties":{
  "buildings":{"type":"array","description":"Pieces of the area's set (game.describeArea lists them)","items":{"type":"object","properties":{"name":{"type":"string","description":"What it is called; the ways and faces go by it"},"piece":{"type":"string","description":"The piece's id"},"at":{"type":"array","items":{"type":"number"}},"faces":{"type":"string","description":"north, east, south or west: the side its door is on"},"leads":{"type":"string","description":"Which of the game's areas its door leads to, by its part"}},"required":["name","piece","at"]}},
  "things":{"type":"array","description":"The game's own models","items":{"type":"object","properties":{"name":{"type":"string"},"model":{"type":"string"},"at":{"type":"array","items":{"type":"number"}},"faces":{"type":"string","description":"A side of the world, or something here by its name"},"water":{"type":"boolean","description":"It floats, or stands in the water"},"leads":{"type":"string"}},"required":["name","model","at"]}},
  "ways":{"type":"array","description":"Roads, from and to a building by its name or a side of the area (north, east, south, west), through points","items":{"type":"object","properties":{"from":{"type":"string"},"through":{"type":"array","items":{"type":"array","items":{"type":"number"}}},"to":{"type":"string"}}}},
  "people":{"type":"array","items":{"type":"object","properties":{"name":{"type":"string"},"kind":{"type":"string"},"at":{"type":"array","items":{"type":"number"}},"faces":{"type":"string"},"dialogue":{"type":"string"}},"required":["name","at"]}},
  "woods":{"type":"array","items":{"type":"object","properties":{"at":{"type":"array","items":{"type":"number"}},"reach":{"type":"number","description":"How far they go from there, in percent of the longer side"},"thick":{"type":"number","description":"0 to 1"}},"required":["at","reach"]}},
  "air":{` + airSchema + `,"description":"Its light and weather, for an area that has none yet, as game.setAir takes it"},
  "lacks":{"type":"array","description":"What should be there and there is no piece or model for","items":{"type":"object","properties":{"what":{"type":"string"},"why":{"type":"string"}}}}}`

func contributePlaceCommand(reg *extensions.Registry, deps func() Deps) {
	c := live.Command{
		Descriptor: extensions.Descriptor{ID: "game.layPlace", Source: source}, Title: "Lay an area out from what is there",
		Description: "Lays out one of a game's areas from what is there and about where, without counting cells: each building, thing and person is put on the nearest place it fits, dry and within reach, doors kept free, ways become road pieces that meet, and trees are planted about points. What was laid this way before gives way, as open ground and the map's trees do where something else is to stand; everything else in the area stays. What there is no piece, model or room for is left out. One change, undone as one.",
		Area:        live.AreaDefinitions, TargetType: AreaType, Projection: AreasProjector,
		Args:     json.RawMessage(`{"type":"object","properties":{"place":{` + planSchema + `},"seed":{"type":"integer","minimum":0,"maximum":4294967295,"description":"Of the trees; another gives others"}},"required":["place"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"place":{"buildings":[{"name":"The inn","piece":"farmhouse","at":[70,40],"faces":"south"}],"ways":[{"from":"west","to":"The inn"}],"people":[{"name":"The innkeeper","at":[70,60],"faces":"The inn"}]}}`)},
		Events:   []string{EventLaid},
		Action:   "game.write",
		Resource: func(p features.Principal, _ live.Target) string { return Resource(p) },
	}
	c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
		var was GameArea
		if d.State == nil || json.Unmarshal(d.State, &was) != nil || was.Deleted {
			return nil, problem("area_not_found", "target", fmt.Sprintf("there is no area %q", d.Target.ID), "list the areas with the game.areas query")
		}
		var in struct {
			Place Plan    `json:"place"`
			Seed  *uint32 `json:"seed"`
		}
		if err := json.Unmarshal(d.Args, &in); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if was.Game == "" || deps().Store == nil {
			return nil, problem("area_of_no_game", "target", "the area is not one of a game's, whose models and people it is laid out with", "say which it is with game.setArea, or place pieces by hand")
		}
		store := live.StoreFor(d.Context(), deps().Store)
		w, err := ReadGame(d.Context(), store, d.Principal.TenantID, was.Game)
		if err == nil && w != nil {
			w.Areas, err = AreasOf(d.Context(), store, d.Principal.TenantID, was.Game)
		}
		if err != nil || w == nil {
			return nil, problem("", "", "the game cannot be read", "try again")
		}
		set, ok := PieceSetOf(was.PieceSet)
		if !ok {
			return nil, problem("layout_wrong", "target", fmt.Sprintf("there is no piece set %q", was.PieceSet), "")
		}
		seed := SeedOf(was.Part)
		if in.Seed != nil {
			seed = *in.Seed
		}
		now := Arrange(was, set, PaletteOf(w, was.Part), in.Place, seed).Area
		if wrong := LayoutWrong(now, set); wrong != nil {
			return nil, problem("layout_wrong", "args.place", strings.Join(wrong, "; "), "say another place for it")
		}
		if sameLay(was, now) {
			d.Undo("")
			return nil, nil
		}
		d.Undo("", live.OpOf("game.layArea", was.ID, layOf(was)))
		return []live.NewEvent{{Type: EventLaid, Data: areaChange{Area: &now}}}, nil
	}
	live.Commands.Register(reg, c)
}
