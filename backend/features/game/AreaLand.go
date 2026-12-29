package game

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/ground"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// The land under an area (forge 394g-2). An area without any is flat, and
// land made flat again is none, so what was never shaped stays as it was.

// EventLand is land shaped: {land} whole, or {corners, water, dry}.
const EventLand = "land"

// landChange is what a command does to land.
type landChange struct {
	Land    *ground.Land `json:"land,omitempty"`    // whole, in place of what there was
	Corners [][3]int     `json:"corners,omitempty"` // east, south and the new height of each
	Water   *int         `json:"water,omitempty"`
	Dry     bool         `json:"dry,omitempty"` // the water is gone
}

// shaped is the area's land with a change to it.
func (a GameArea) shaped(c landChange) *ground.Land {
	l := a.Land.Fitted(a.Width, a.Depth)
	if c.Land != nil {
		l = c.Land.Fitted(a.Width, a.Depth)
	}
	for _, p := range c.Corners {
		if x, z := p[0], p[1]; x >= 0 && z >= 0 && x <= a.Width && z <= a.Depth {
			l.Heights[z][x] = p[2]
		}
	}
	if c.Water != nil {
		l.Water = c.Water
	}
	if c.Dry {
		l.Water = nil
	}
	return landOrNone(l)
}

// landOrNone is nil for land that is flat and dry.
func landOrNone(l *ground.Land) *ground.Land {
	if l == nil || l.Water == nil && !slices.ContainsFunc(l.Heights, func(row []int) bool {
		return slices.ContainsFunc(row, func(h int) bool { return h != 0 })
	}) {
		return nil
	}
	return l
}

// landWhole is the area's land with a height for each corner.
func (a GameArea) landWhole() *ground.Land {
	if a.Land == nil {
		return nil
	}
	return a.Land.Fitted(a.Width, a.Depth)
}

// Ground is the area's land as it is walked on.
func (a GameArea) Ground(set *PieceSet) *ground.Ground {
	var level []ground.Rect
	for _, id := range slices.Sorted(maps.Keys(a.Pieces)) {
		pl := a.Pieces[id]
		if p, ok := set.Piece(pl.Piece); ok && p.Level {
			w, d, _ := Turned(p, pl.Rot)
			level = append(level, ground.Rect{X: pl.X, Z: pl.Z, W: w, D: d})
		}
	}
	return ground.New(a.Land, a.Width, a.Depth, set.Cell, level)
}

// Unreached is something in an area nobody can walk to over its land.
type Unreached struct {
	ID    string `json:"id"`
	What  string `json:"what"` // door or person
	Title string `json:"title"`
}

// CutOff are the doors and the people of an area that are too steep or too
// wet a way from the rest of them.
func (a GameArea) CutOff(set *PieceSet) []Unreached {
	out := []Unreached{}
	if a.Land == nil {
		return out
	}
	var all []Unreached
	var at []ground.Point
	for _, id := range slices.Sorted(maps.Keys(a.Pieces)) {
		pl := a.Pieces[id]
		if p, ok := set.Piece(pl.Piece); ok && p.Door {
			w, d, _ := Turned(p, pl.Rot)
			all = append(all, Unreached{ID: id, What: "door", Title: p.Title})
			at = append(at, ground.Point{X: (float64(pl.X) + float64(w)/2) * set.Cell, Z: (float64(pl.Z) + float64(d)/2) * set.Cell})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(a.Npcs)) {
		n := a.Npcs[id]
		all = append(all, Unreached{ID: id, What: "person", Title: n.Name})
		at = append(at, ground.Point{X: n.X, Z: n.Z})
	}
	for _, id := range slices.Sorted(maps.Keys(a.Things)) {
		if t := a.Things[id]; t.Link != "" {
			all = append(all, Unreached{ID: id, What: "door", Title: t.Model})
			at = append(at, ground.Point{X: t.X, Z: t.Z})
		}
	}
	for _, i := range a.Ground(set).Apart(at) {
		out = append(out, all[i])
	}
	return out
}

// dryLand lifts land out of its water about what already stands on it: a
// house keeps its feet dry, and the ways between houses can be waded.
func (a GameArea) dryLand(l *ground.Land, set *PieceSet) {
	if l.Water == nil {
		return
	}
	var on [][4]float64 // what stands there, in cells
	for _, pl := range a.Pieces {
		if p, ok := set.Piece(pl.Piece); ok {
			w, d, _ := Turned(p, pl.Rot)
			on = append(on, [4]float64{float64(pl.X), float64(pl.Z), float64(pl.X + w), float64(pl.Z + d)})
		}
	}
	for _, n := range a.Npcs {
		x, z := math.Floor(n.X/set.Cell), math.Floor(n.Z/set.Cell)
		on = append(on, [4]float64{x, z, x + 1, z + 1})
	}
	for z, row := range l.Heights {
		for x := range row {
			for _, r := range on {
				far := math.Hypot(max(0, r[0]-float64(x), float64(x)-r[2]), max(0, r[1]-float64(z), float64(z)-r[3]))
				// 0.6 m above the water, and shallows a cell away
				if far < 2 {
					row[x] = max(row[x], *l.Water+6-int(math.Round(far*10)))
				}
			}
		}
	}
}

// mapUnder is the map an area is on with where it is: the most local of
// those that have a place the area is of.
func mapUnder(p *story.Package, area, only string) (*story.Map, [2]float64, bool) {
	var best *story.Map
	var at [2]float64
	for _, id := range slices.Sorted(maps.Keys(p.Maps)) {
		m := p.Maps[id]
		if only != "" && id != only || m.Land == "" || best != nil && (best.Of != "" || m.Of == "") {
			continue
		}
		pin := ""
		for _, lore := range slices.Sorted(maps.Keys(m.Pins)) {
			l := p.Lore[lore]
			if l == nil || !slices.Contains(l.Areas, area) && !slices.ContainsFunc(l.Places, func(id string) bool { return p.Places[id] != nil && p.Places[id].Area == area }) {
				continue
			}
			if pin == "" || p.Lore[pin].Kind != "place" && l.Kind == "place" {
				pin = lore
			}
		}
		if pin != "" {
			best, at = m, m.Pins[pin].At
		}
	}
	return best, at, best != nil
}

// heightsAbout reads a map's land about a point: across is how much of the
// map's width the area takes. Where there is no sea in reach but there is a
// lake, the lake's own height is what everything is measured from.
func heightsAbout(m *story.Map, at [2]float64, across float64) (func(x, z float64) float64, error) {
	land, err := base64.StdEncoding.DecodeString(m.Land)
	if err != nil || len(land) != story.MapW*story.MapH {
		return nil, fmt.Errorf("the map has no land that can be read")
	}
	lakes, _ := base64.StdEncoding.DecodeString(m.Lakes)
	lake := func(c int) bool { return c/8 < len(lakes) && lakes[c/8]&(0x80>>(c%8)) != 0 }
	height := func(c int) float64 { // as Story Desk writes it down
		if b := int(land[c]); b > story.MapSea {
			return float64(b-story.MapSea) / float64(254-story.MapSea)
		} else {
			return float64(b-story.MapSea)/story.MapSea - 0.02
		}
	}
	x0, z0 := at[0]*story.MapW-0.5, at[1]*story.MapW-0.5
	reach := across * story.MapW
	sea, low := false, math.Inf(1)
	for z := max(0, int(z0-reach/2)); z < story.MapH && float64(z) <= z0+reach/2+1; z++ {
		for x := max(0, int(x0-reach/2)); x < story.MapW && float64(x) <= x0+reach/2+1; x++ {
			c := z*story.MapW + x
			if lake(c) {
				low = min(low, height(c))
			} else if land[c] <= story.MapSea {
				sea = true
			}
		}
	}
	of := func(c int) float64 {
		switch h := height(c); {
		case lake(c):
			return -0.04
		case !sea && !math.IsInf(low, 1):
			return max(0.01, h-low)
		default:
			return h
		}
	}
	return func(x, z float64) float64 {
		x = min(story.MapW-1.001, max(0, x0+x*reach))
		z = min(story.MapH-1.001, max(0, z0+z*reach))
		i, j := int(x), int(z)
		u, v := x-float64(i), z-float64(j)
		c := j*story.MapW + i
		n := of(c) + (of(c+1)-of(c))*u
		s := of(c+story.MapW) + (of(c+story.MapW+1)-of(c+story.MapW))*u
		return n + (s-n)*v
	}, nil
}

const (
	usualAcross = 0.08 // of the map's width under an area: some eight cells of it
	flatInside  = "an interior's floor is flat: only an area out of doors has land"
)

func contributeAreaLand(register func(live.Command, areaDecide), alive func(live.Decision, GameArea, bool) (*PieceSet, []live.Problem), deps func() Deps) {
	outside := func(d live.Decision, a GameArea, exists bool) []live.Problem {
		set, ps := alive(d, a, exists)
		if ps == nil && set.Interior {
			ps = problem("area_inside", "target", flatInside, "use an area of another piece set")
		}
		return ps
	}
	// to makes the event and the way back for land that is now other land
	to := func(d live.Decision, a GameArea, now *ground.Land, whole bool) ([]live.NewEvent, []live.Problem) {
		was := a.Land.Fitted(a.Width, a.Depth)
		if ground.Same(was, now.Fitted(a.Width, a.Depth), a.Width, a.Depth) {
			d.Undo("")
			return nil, nil
		}
		next := now.Fitted(a.Width, a.Depth)
		c, back := landChange{Corners: next.Changed(was)}, landChange{Corners: was.Changed(next)}
		if (was.Water == nil) != (next.Water == nil) || was.Water != nil && *was.Water != *next.Water {
			c.Water, c.Dry = next.Water, next.Water == nil
			back.Water, back.Dry = was.Water, was.Water == nil
		}
		// Land put there whole goes back whole. A stroke keeps to the corners it
		// moved, so that taking it back leaves what others shaped beside it.
		if whole {
			c, back = landChange{Land: next}, landChange{Land: was}
		}
		d.Undo("", live.OpOf("game.setLand", d.Target.ID, back))
		return []live.NewEvent{{Type: EventLand, Data: areaChange{landChange: c}}}, nil
	}

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.shapeLand"}, Title: "Shape the land under an area",
		Description: "Raises, lowers, smooths or levels the land under an area out of doors with one stroke of a round tool, strongest in its middle: a hill, a hollow, a harbour's bed, a terrace for a house. An area is flat until it has land. Buildings stand level whatever the land does; what rises more than 0.8 m in a metre is not walked, and game.describeArea names the doors and people that cannot be reached. Every height is kept at the corners of the area's cells, in tenths of a metre.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "tool":{"type":"string","enum":["raise","lower","smooth","level"],"description":"What the stroke does; level makes the land as high as it is where the stroke begins"},
  "at":{"type":"array","minItems":1,"maxItems":500,"items":{"type":"array","items":{"type":"number"},"minItems":2,"maxItems":2},"description":"Where it goes, a dab of the tool at each: [east, south] in cells from the area's north-west corner, so [2, 3] is a corner and [2.5, 3.5] the middle of a cell"},
  "reach":{"type":"number","minimum":0.5,"maximum":32,"description":"How far from each point it works, in cells (3 when left out)"},
  "by":{"type":"number","exclusiveMinimum":0,"maximum":50,"description":"How much each dab does in its middle: metres for raise and lower (1 when left out), a share of the way up to 1 for smooth and level (1 when left out)"}},"required":["tool","at"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"tool":"raise","at":[[8,3]],"reach":5,"by":12}`), json.RawMessage(`{"tool":"smooth","at":[[6,4],[8,4],[10,4]],"reach":3,"by":0.5}`)},
		Events:   []string{EventLand},
	}, func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		if ps := outside(d, a, exists); ps != nil {
			return nil, ps
		}
		s := ground.Stroke{Reach: 3, By: 1}
		if err := json.Unmarshal(d.Args, &s); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if why := s.Check(); why != "" {
			return nil, problem("stroke_wrong", "args", why, "")
		}
		now := a.Land.Fitted(a.Width, a.Depth)
		now.Shape(s)
		return to(d, a, now, false)
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.setLand"}, Title: "Set the land under an area",
		Description: "Sets the land under an area out of doors as numbers: whole, or some corners of its cells, or the water in it. To shape it as with a tool use game.shapeLand, and to begin it from the game's map game.beginLand.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "land":{"type":"object","description":"The land whole, in place of what there is","properties":{"water":{"type":"integer","description":"How high the water stands, in tenths of a metre; none when left out"},"heights":{"type":"array","description":"A row from west to east for each line between cells from north to south: the height of each corner in tenths of a metre","items":{"type":"array","items":{"type":"integer"}}}},"required":["heights"]},
  "corners":{"type":"array","maxItems":4225,"items":{"type":"array","items":{"type":"integer"},"minItems":3,"maxItems":3},"description":"Some corners: [east, south, height in tenths of a metre], counted in cells from the area's north-west corner"},
  "water":{"type":"integer","minimum":-2000,"maximum":2000,"description":"How high the water stands, in tenths of a metre: land below it is under water"},
  "dry":{"type":"boolean","description":"There is no water in it any more"},
  "flat":{"type":"boolean","description":"There is no land any more: the area is flat, as it was before it had any"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{"water":-5}`), json.RawMessage(`{"corners":[[3,2,45],[4,2,50]]}`), json.RawMessage(`{"flat":true}`)},
		Events:   []string{EventLand},
	}, func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		if ps := outside(d, a, exists); ps != nil {
			return nil, ps
		}
		var in struct {
			landChange
			Flat bool `json:"flat"`
		}
		if err := json.Unmarshal(d.Args, &in); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if why := in.Land.Check(); why != "" {
			return nil, problem("land_wrong", "args.land", why, "")
		}
		for i, c := range in.Corners {
			if c[0] < 0 || c[1] < 0 || c[0] > a.Width || c[1] > a.Depth || c[2] < -ground.Most || c[2] > ground.Most {
				return nil, problem("land_wrong", fmt.Sprintf("args.corners[%d]", i), fmt.Sprintf("a corner is 0 to %d east and 0 to %d south, and -%d to %d tenths of a metre high", a.Width, a.Depth, ground.Most, ground.Most), "")
			}
		}
		if in.Flat {
			in.landChange = landChange{Land: (*ground.Land)(nil).Fitted(a.Width, a.Depth)}
		}
		return to(d, a, a.shaped(in.landChange), in.Land != nil)
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.beginLand"}, Title: "Begin an area's land from the map",
		Description: "Makes the land under a game's area anew from the game's map: the piece of it about the place the area is of, with its hills and its water, drawn small enough to walk, and finer hills the map does not say. With ways, also its rivers cut into the land, its roads laid in pieces that meet and come in and go out where they do on the map, and trees where it is wooded, in place of what the map laid there before; whatever else stands in the area stays. The area must be one of the game's, and lore that names it pinned on a map of the game. Takes the place of the land there is; the same map, place and seed make the same land.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "map":{"type":"string","description":"Which of the game's maps; the most local one the area is on when left out"},
  "across":{"type":"number","minimum":0.02,"maximum":1,"description":"How much of the map's width is under the area (0.08 when left out): more shows more of the coast and the hills about, smaller"},
  "seed":{"type":"integer","minimum":0,"maximum":4294967295,"description":"Of the finer hills and the trees; another gives others"},
  "ways":{"type":"boolean","description":"Lay the map's rivers, roads and woods too (not when left out)"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{}`), json.RawMessage(`{"across":0.15,"seed":4,"ways":true}`)},
		Events:   []string{EventLand, EventLaid},
	}, func(d live.Decision, a GameArea, exists bool) ([]live.NewEvent, []live.Problem) {
		if ps := outside(d, a, exists); ps != nil {
			return nil, ps
		}
		set, _ := PieceSetOf(a.PieceSet)
		in := struct {
			Map    string  `json:"map"`
			Across float64 `json:"across"`
			Seed   *uint32 `json:"seed"`
			Ways   bool    `json:"ways"`
		}{Across: usualAcross}
		if err := json.Unmarshal(d.Args, &in); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if a.Game == "" || a.Part == "" || deps().Store == nil {
			return nil, problem("area_of_no_game", "target", "the area is not one of a game's, so no map has it", "say which it is with game.setArea, or shape it by hand")
		}
		w, err := ReadGame(d.Context(), live.StoreFor(d.Context(), deps().Store), d.Principal.TenantID, a.Game)
		if err != nil || w == nil {
			return nil, problem("", "", "the game cannot be read", "try again")
		}
		m, at, ok := mapUnder(w.assemble(), a.Part, in.Map)
		if !ok {
			return nil, problem("area_not_on_map", "target", "no map of the game shows where this area is", "put a map in the game with a place on it whose lore names this area, or shape the land by hand")
		}
		of, err := heightsAbout(m, at, in.Across)
		if err != nil {
			return nil, problem("area_not_on_map", "args.map", err.Error(), "take the map from the story again")
		}
		if in.Seed == nil {
			h := fnv.New32a()
			_, _ = h.Write([]byte(a.Part))
			seed := h.Sum32()
			in.Seed = &seed
		}
		stretch := m.Stretch
		if stretch == 0 {
			stretch = ground.Usual
		}
		land := ground.Begin(of, a.Width, a.Depth, set.Cell, stretch, *in.Seed)
		if in.Ways {
			now := a
			now.Land = land
			now.followMap(set, m, at, in.Across, *in.Seed)
			now.Land = landOrNone(now.Land)
			if sameLay(a, now) {
				d.Undo("")
				return nil, nil
			}
			d.Undo("", live.OpOf("game.layArea", a.ID, layOf(a)))
			return []live.NewEvent{{Type: EventLaid, Data: areaChange{Area: &now}}}, nil
		}
		a.dryLand(land, set)
		return to(d, a, land, true)
	})
}
