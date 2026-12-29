package game

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/game/ground"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// A place laid out from its words (forge 394g-3). A model says what is there
// and about where, in percent of the area, and which ways go through it; it
// counts no cells. Arrange puts each thing where there is room nearest to
// where it is wanted, turns ways into pieces that meet, and says what it had
// no piece, no model or no room for. LayoutWrong is what is held against
// what comes out before anybody sees it.

// fromWords are the ids of what was laid from an area's words, which gives
// way when it is laid from them anew.
var fromWords = regexp.MustCompile(`^made[0-9]+$`)

// Plan is a place as a model names it. A point is [east, south] in percent
// from the area's north-west corner.
type Plan struct {
	Buildings []PlanBuilding `json:"buildings,omitempty"`
	Things    []PlanThing    `json:"things,omitempty"`
	Ways      []PlanWay      `json:"ways,omitempty"`
	People    []PlanPerson   `json:"people,omitempty"`
	Woods     []PlanWood     `json:"woods,omitempty"`
	Air       []story.Air    `json:"air,omitempty"`
	Lacks     []Lack         `json:"lacks,omitempty"`
}

// PlanBuilding is one of the piece set's pieces, with a name for the others
// to go by.
type PlanBuilding struct {
	Name  string    `json:"name"`
	Piece string    `json:"piece"`
	At    []float64 `json:"at"`
	Faces string    `json:"faces,omitempty"` // north, east, south or west: where its door is
	Leads string    `json:"leads,omitempty"` // which of the game's areas its door leads to
}

// PlanThing is one of the game's models.
type PlanThing struct {
	Name  string    `json:"name"`
	Model string    `json:"model"`
	At    []float64 `json:"at"`
	Faces string    `json:"faces,omitempty"` // a side of the world, or something by its name
	Water bool      `json:"water,omitempty"` // it floats, or stands in the water
	Leads string    `json:"leads,omitempty"`
}

// PlanWay is a road: from a building, a side of the area or a point, through
// some points, to another.
type PlanWay struct {
	From    string      `json:"from,omitempty"`
	Through [][]float64 `json:"through,omitempty"`
	To      string      `json:"to,omitempty"`
}

// PlanPerson is somebody found there.
type PlanPerson struct {
	Name     string    `json:"name"`
	Kind     string    `json:"kind,omitempty"`
	At       []float64 `json:"at"`
	Faces    string    `json:"faces,omitempty"`
	Dialogue string    `json:"dialogue,omitempty"`
}

// PlanWood is trees about a point.
type PlanWood struct {
	At    []float64 `json:"at"`
	Reach float64   `json:"reach"`           // percent of the longer side
	Thick float64   `json:"thick,omitempty"` // 0 to 1
}

// Lack is something the words have and the area could not get.
type Lack struct {
	What string `json:"what"`
	Why  string `json:"why"`
}

// Palette is what a game has to lay a place with.
type Palette struct {
	Models    map[string]float64 // how far each reaches from its middle, in metres
	Dialogues map[string]bool
	Areas     map[string]string // the areas made of the game's area parts, by part
}

// Laid is one thing that found its place.
type Laid struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	What  string     `json:"what"` // the piece or the model, or person
	At    [2]float64 `json:"at"`   // percent, of its middle
	Moved float64    `json:"moved,omitempty"`
}

// Arranged is an area laid out from a plan.
type Arranged struct {
	Area  GameArea
	Laid  []Laid
	Lacks []Lack
}

const (
	mostPlanned  = 60 // buildings, things or people in a plan
	notable      = 0.12
	personApart  = 1.2 // metres
	aModelsReach = 2   // metres, for a model whose size nobody can tell
)

// compass are the sides of the world as radians, 0 north, clockwise.
var compass = map[string]float64{"north": 0, "northeast": math.Pi / 4, "east": math.Pi / 2, "southeast": 3 * math.Pi / 4, "south": math.Pi, "southwest": 5 * math.Pi / 4, "west": 3 * math.Pi / 2, "northwest": 7 * math.Pi / 4}

// arranging is an area while things find their places in it.
type arranging struct {
	a      GameArea
	set    *PieceSet
	in     Palette
	out    Arranged
	n      int
	fronts map[[2]int]bool       // before doors, kept free
	doors  map[string][2]float64 // before a building's door by its name, in cells
	named  map[string][2]float64 // where something is by its name, in metres
}

// Arrange lays a plan out in an area as it stands: what is there stays, but
// for what was laid from its words before, open ground, and trees of the
// map's where something else is to stand. The same plan in the same area
// comes out the same.
func Arrange(area GameArea, set *PieceSet, in Palette, p Plan, seed uint32) Arranged {
	s := &arranging{a: area, set: set, in: in, fronts: map[[2]int]bool{}, doors: map[string][2]float64{}, named: map[string][2]float64{}}
	s.a.Pieces, s.a.Npcs, s.a.Things = unlaid(area.Pieces), unlaid(area.Npcs), unlaid(area.Things)
	for _, pl := range s.a.Pieces {
		s.keepFronts(pl)
	}
	s.out.Lacks = slices.DeleteFunc(slices.Clone(p.Lacks), func(l Lack) bool { return strings.TrimSpace(l.What) == "" })
	s.buildings(upToMost(p.Buildings))
	s.ways(upToMost(p.Ways))
	s.things(upToMost(p.Things))
	s.people(upToMost(p.People))
	s.woods(upToMost(p.Woods), seed)
	s.air(p.Air)
	s.out.Area = s.a
	return s.out
}

func upToMost[T any](all []T) []T { return all[:min(len(all), mostPlanned)] }

// unlaid is what stands in an area but for what was laid from its words.
func unlaid[T any](all map[string]T) map[string]T {
	out := maps.Clone(all)
	if out == nil {
		out = map[string]T{}
	}
	maps.DeleteFunc(out, func(id string, _ T) bool { return fromWords.MatchString(id) })
	return out
}

func (s *arranging) id() string {
	for {
		s.n++
		id := fmt.Sprintf("made%d", s.n)
		_, piece := s.a.Pieces[id]
		_, thing := s.a.Things[id]
		_, person := s.a.Npcs[id]
		if !piece && !thing && !person {
			return id
		}
	}
}

func (s *arranging) lack(what, why string) { s.out.Lacks = append(s.out.Lacks, Lack{what, why}) }

func (s *arranging) long() float64 { return float64(max(s.a.Width, s.a.Depth)) }

// cells is a point of a plan in cells.
func (s *arranging) cells(at []float64) (p [2]float64, ok bool) {
	if len(at) != 2 || math.IsNaN(at[0]+at[1]) {
		return p, false
	}
	of := func(v float64, n int) float64 { return min(100, max(0, v)) / 100 * float64(n) }
	return [2]float64{of(at[0], s.a.Width), of(at[1], s.a.Depth)}, true
}

// lay notes where something was put, in cells, and how far that is from
// where it was wanted.
func (s *arranging) lay(id, name, what string, is, wanted [2]float64) {
	percent := func(v float64, n int) float64 { return math.Round(v / float64(n) * 100) }
	l := Laid{ID: id, Name: name, What: what, At: [2]float64{percent(is[0], s.a.Width), percent(is[1], s.a.Depth)}}
	if far := math.Hypot(is[0]-wanted[0], is[1]-wanted[1]); far > notable*s.long() {
		l.Moved = math.Round(far * s.set.Cell)
	}
	s.out.Laid = append(s.out.Laid, l)
	s.named[nameKey(name)] = [2]float64{is[0] * s.set.Cell, is[1] * s.set.Cell}
}

func nameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// calledOr is a name as it is kept, or what to call it without one.
func calledOr(name, otherwise string) string {
	if name = strings.Join(strings.Fields(name), " "); name == "" {
		name = otherwise
	}
	r := []rune(name)
	return string(r[:min(len(r), 80)])
}

// frontsOf are the cells before a piece's doors: those its road's ends look
// at, all of which must be free; for a door without any, every cell beside
// it, of which one must be.
func frontsOf(p Piece, pl Placement) (cells [][2]int, every bool) {
	if !p.Door {
		return nil, true
	}
	var beside [][2]int
	for at, edge := range boundary(p, pl) {
		c := [2]int{at.x + step[at.dir][0], at.z + step[at.dir][1]}
		beside = append(beside, c)
		if edge == roadEdge {
			cells = append(cells, c)
		}
	}
	if cells == nil {
		return beside, false
	}
	slices.SortFunc(cells, func(a, b [2]int) int { return cmp.Or(a[1]-b[1], a[0]-b[0]) })
	return cells, true
}

func (s *arranging) keepFronts(pl Placement) {
	p, _ := s.set.Piece(pl.Piece)
	if cells, every := frontsOf(p, pl); every {
		for _, c := range cells {
			s.fronts[c] = true
		}
	}
}

// givesWay says whether something else may take a piece's place.
func givesWay(p Piece, id string) bool { return p.Bare || p.Woods && fromMap.MatchString(id) }

// wet says whether a corner of a cell is less than so far over the water.
func (a GameArea) wet(over int) func(x, z int) bool {
	l := a.landWhole()
	return func(x, z int) bool {
		return l != nil && l.Water != nil && min(l.Heights[z][x], l.Heights[z][x+1], l.Heights[z+1][x], l.Heights[z+1][x+1]) < *l.Water+over
	}
}

func (s *arranging) buildings(all []PlanBuilding) {
	reach := s.a.walked(s.set)
	wet := s.a.wet(2)
	land := s.a.landWhole()
	for _, b := range all {
		p, known := s.set.Piece(b.Piece)
		name := calledOr(b.Name, p.Title)
		want, ok := s.cells(b.At)
		switch {
		case !known:
			s.lack(calledOr(b.Name, b.Piece), "there is no piece for it")
			continue
		case !ok:
			s.lack(name, "nothing was said of where it is")
			continue
		}
		stands := s.a.at(s.set)
		type spot struct {
			pl  Placement
			far float64
		}
		var spots []spot
		for rot := range 4 {
			w, d, e := Turned(p, rot)
			off := 0.01 * float64(rot)
			if side := strings.ToLower(b.Faces); p.Door && len(side) > 0 {
				if edges := map[byte][]string{'n': e.N, 'e': e.E, 's': e.S, 'w': e.W}[side[0]]; slices.Contains(slices.Concat(e.N, e.E, e.S, e.W), roadEdge) && !slices.Contains(edges, roadEdge) {
					off += 1.5
				}
			}
			for z := 0; z+d <= s.a.Depth; z++ {
				for x := 0; x+w <= s.a.Width; x++ {
					far := math.Hypot(float64(x)+float64(w)/2-want[0], float64(z)+float64(d)/2-want[1])
					if far > max(5, s.long()/3) {
						continue
					}
					if land != nil {
						low, high := math.MaxInt, math.MinInt
						for _, c := range [][2]int{{x, z}, {x + w, z}, {x, z + d}, {x + w, z + d}} {
							low, high = min(low, land.Heights[c[1]][c[0]]), max(high, land.Heights[c[1]][c[0]])
						}
						far += float64(high-low) / 40
					}
					spots = append(spots, spot{Placement{Piece: p.ID, X: x, Z: z, Rot: rot}, far + off})
				}
			}
		}
		slices.SortStableFunc(spots, func(a, b spot) int { return cmp.Compare(a.far, b.far) })
		found := false
	spots:
		for _, at := range spots {
			w, d, _ := Turned(p, at.pl.Rot)
			gone := map[string]bool{}
			for z := at.pl.Z; z < at.pl.Z+d; z++ {
				for x := at.pl.X; x < at.pl.X+w; x++ {
					c := [2]int{x, z}
					if s.fronts[c] || wet(x, z) {
						continue spots
					}
					if on, taken := stands[c]; taken {
						if q, _ := s.set.Piece(s.a.Pieces[on].Piece); !givesWay(q, on) {
							continue spots
						}
						gone[on] = true
					}
				}
			}
			others := maps.Clone(s.a.Pieces)
			maps.DeleteFunc(others, func(id string, _ Placement) bool { return gone[id] })
			if Fit(s.set, s.a.Width, s.a.Depth, others, at.pl) != "" {
				continue
			}
			if !s.a.open(s.set, reach, stands, p, at.pl) {
				continue
			}
			// Nobody is built over
			over := func(x, z float64) bool {
				c := [2]int{int(x / s.set.Cell), int(z / s.set.Cell)}
				return c[0] >= at.pl.X && c[1] >= at.pl.Z && c[0] < at.pl.X+w && c[1] < at.pl.Z+d
			}
			for _, n := range s.a.Npcs {
				if over(n.X, n.Z) {
					continue spots
				}
			}
			for _, t := range s.a.Things {
				if over(t.X, t.Z) {
					continue spots
				}
			}
			at.pl.ID = s.id()
			at.pl.Link = s.leads(name, b.Leads, p.Door)
			s.a.Pieces = others
			s.a.Pieces[at.pl.ID] = at.pl
			s.keepFronts(at.pl)
			is := [2]float64{float64(at.pl.X) + float64(w)/2, float64(at.pl.Z) + float64(d)/2}
			if cells, every := frontsOf(p, at.pl); every && len(cells) > 0 {
				s.doors[nameKey(name)] = [2]float64{float64(cells[0][0]) + 0.5, float64(cells[0][1]) + 0.5}
			} else {
				s.doors[nameKey(name)] = is
			}
			s.lay(at.pl.ID, name, p.Title, is, want)
			found = true
			break
		}
		if !found {
			s.lack(name, "there is no room for it near where it should be")
		}
	}
}

// leads is the area a door goes to, by which of the game's it is.
func (s *arranging) leads(name, part string, door bool) string {
	if part == "" {
		return ""
	}
	if id := s.in.Areas[part]; door && id != "" && id != s.a.ID {
		return id
	}
	s.lack("The door of "+name, "it cannot lead to "+part)
	return ""
}

// open says whether a piece has a free, dry cell before each of its doors,
// within reach of the rest of the area.
func (a GameArea) open(set *PieceSet, reach *walked, stands map[[2]int]string, p Piece, pl Placement) bool {
	cells, every := frontsOf(p, pl)
	free := func(c [2]int) bool {
		if c[0] < 0 || c[1] < 0 || c[0] >= a.Width || c[1] >= a.Depth {
			return false
		}
		if on, taken := stands[c]; taken && on != pl.ID {
			if q, _ := set.Piece(a.Pieces[on].Piece); q.Solid {
				return false
			}
		}
		return reach.main((float64(c[0])+0.5)*set.Cell, (float64(c[1])+0.5)*set.Cell)
	}
	if every {
		return !slices.ContainsFunc(cells, func(c [2]int) bool { return !free(c) })
	}
	return slices.ContainsFunc(cells, free)
}

func (s *arranging) ways(all []PlanWay) {
	if _, ok := s.set.EdgeTypes[roadEdge]; !ok {
		if len(all) > 0 {
			s.lack("The ways", "there are no roads in here")
		}
		return
	}
	var roads []course
	for _, w := range all {
		var r course
		for _, at := range w.Through {
			if p, ok := s.cells(at); ok {
				r = append(r, p)
			}
		}
		// end is where a way begins or ends; next is the point it goes on to
		end := func(name string, next *[2]float64) (p [2]float64, ok bool) {
			if p, ok = s.doors[nameKey(name)]; ok {
				return p, true
			}
			if m, there := s.named[nameKey(name)]; there {
				return [2]float64{m[0] / s.set.Cell, m[1] / s.set.Cell}, true
			}
			p = [2]float64{float64(s.a.Width) / 2, float64(s.a.Depth) / 2}
			if next != nil {
				p = *next
			}
			switch nameKey(name) {
			case "north":
				p[1] = 0
			case "south":
				p[1] = float64(s.a.Depth)
			case "west":
				p[0] = 0
			case "east":
				p[0] = float64(s.a.Width)
			default:
				return p, false
			}
			return p, true
		}
		near := func(i int, other string) *[2]float64 {
			if len(r) > 0 {
				return &r[i*(len(r)-1)]
			}
			if p, ok := s.doors[nameKey(other)]; ok {
				return &p
			}
			return nil
		}
		if w.To != "" {
			if p, ok := end(w.To, near(1, w.From)); ok {
				r = append(r, p)
			}
		}
		if w.From != "" {
			if p, ok := end(w.From, near(0, w.To)); ok {
				r = slices.Insert(r, 0, p)
			}
		}
		if len(r) < 2 {
			s.lack(strings.TrimSpace("A way "+strings.Join(slices.DeleteFunc([]string{w.From, w.To}, func(t string) bool { return t == "" }), " to ")), "it has no beginning or no end here")
			continue
		}
		roads = append(roads, r)
	}
	s.a.layWays(s.set, roads, s.id)
}

// facing is the way something looks from a point in metres, given a side of
// the world or the name of something laid.
func (s *arranging) facing(faces string, x, z float64) float64 {
	key := nameKey(faces)
	if rad, ok := compass[strings.ReplaceAll(key, "-", "")]; ok {
		return round2(rad)
	}
	if at, ok := s.named[key]; ok && (at[0] != x || at[1] != z) {
		return round2(math.Mod(math.Atan2(at[0]-x, z-at[1])+2*math.Pi, 2*math.Pi))
	}
	return round2(math.Pi)
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// spot is the nearest point to one in cells that will do, in metres.
func (s *arranging) spot(reach *walked, want [2]float64, do func(x, z float64) bool) (x, z float64, ok bool) {
	wx, wz := want[0]*s.set.Cell, want[1]*s.set.Cell
	most := max(5, s.long()/3) * s.set.Cell
	type at struct{ x, z, far float64 }
	var all []at
	for i := range reach.part {
		x, z := reach.at(i)
		if far := math.Hypot(x-wx, z-wz); far <= most {
			all = append(all, at{x, z, far})
		}
	}
	slices.SortStableFunc(all, func(a, b at) int { return cmp.Compare(a.far, b.far) })
	for _, p := range all {
		if do(p.x, p.z) {
			return round2(p.x), round2(p.z), true
		}
	}
	return 0, 0, false
}

func (s *arranging) reachOf(model string) float64 {
	if r := s.in.Models[model]; r > 0 {
		return r
	}
	return aModelsReach
}

// under is the piece at a point.
func (s *arranging) under(stands map[[2]int]string, x, z float64) (Piece, bool) {
	id, ok := stands[[2]int{int(x / s.set.Cell), int(z / s.set.Cell)}]
	if !ok {
		return Piece{}, false
	}
	return s.set.Piece(s.a.Pieces[id].Piece)
}

func hasRoad(p Piece) bool {
	return slices.Contains(slices.Concat(p.Edges.N, p.Edges.E, p.Edges.S, p.Edges.W), roadEdge)
}

func (s *arranging) things(all []PlanThing) {
	if len(all) == 0 {
		return
	}
	reach, stands, g := s.a.walked(s.set), s.a.at(s.set), s.a.Ground(s.set)
	w, d := float64(s.a.Width)*s.set.Cell, float64(s.a.Depth)*s.set.Cell
	for _, t := range all {
		name := calledOr(t.Name, t.Model)
		want, ok := s.cells(t.At)
		_, known := s.in.Models[t.Model]
		switch {
		case !known:
			s.lack(name, "the game has no model of it")
			continue
		case !ok:
			s.lack(name, "nothing was said of where it is")
			continue
		case len(s.a.Things) >= MaxThings:
			s.lack(name, tooManyThings)
			continue
		}
		r := s.reachOf(t.Model)
		x, z, ok := s.spot(reach, want, func(x, z float64) bool {
			if x < min(r, w/2) || z < min(r, d/2) || x > w-min(r, w/2) || z > d-min(r, d/2) {
				return false
			}
			if deep := s.a.under(g, x, z); t.Water != (deep > 0.3) || !t.Water && !reach.main(x, z) {
				return false
			}
			for _, o := range s.a.Things {
				if math.Hypot(o.X-x, o.Z-z) < r+s.reachOf(o.Model)*scaleOf(o) {
					return false
				}
			}
			for _, n := range s.a.Npcs {
				if math.Hypot(n.X-x, n.Z-z) < r+0.6 {
					return false
				}
			}
			for c := range s.fronts {
				if math.Hypot((float64(c[0])+0.5)*s.set.Cell-x, (float64(c[1])+0.5)*s.set.Cell-z) < r+s.set.Cell*0.2 {
					return false
				}
			}
			for i := range 9 {
				px, pz := x, z
				if i > 0 {
					sin, cos := math.Sincos(float64(i) * math.Pi / 4)
					px, pz = x+r*0.9*cos, z+r*0.9*sin
				}
				if p, on := s.under(stands, px, pz); on && (p.Solid || p.Woods || r > 1.5 && hasRoad(p)) {
					return false
				}
			}
			return true
		})
		if !ok {
			why := "there is no room for it near where it should be"
			if t.Water {
				why = "there is no water for it near where it should be"
			}
			s.lack(name, why)
			continue
		}
		th := Thing{ID: s.id(), Model: t.Model, X: x, Z: z, Facing: s.facing(t.Faces, x, z), Link: s.leads(name, t.Leads, true)}
		s.a.Things[th.ID] = th
		s.lay(th.ID, name, t.Model, [2]float64{x / s.set.Cell, z / s.set.Cell}, want)
	}
}

func scaleOf(t Thing) float64 {
	if t.Scale == 0 {
		return 1
	}
	return t.Scale
}

// under is how deep a point is under the water, in metres; less than nothing
// where it is dry.
func (a GameArea) under(g *ground.Ground, x, z float64) float64 {
	if a.Land == nil || a.Land.Water == nil {
		return -1
	}
	return float64(*a.Land.Water)/10 - g.At(x, z)
}

func (s *arranging) people(all []PlanPerson) {
	if len(all) == 0 {
		return
	}
	reach, stands, g := s.a.walked(s.set), s.a.at(s.set), s.a.Ground(s.set)
	for _, n := range all {
		name := calledOr(n.Name, "Somebody")
		want, ok := s.cells(n.At)
		if !ok {
			s.lack(name, "nothing was said of where they are")
			continue
		}
		x, z, ok := s.spot(reach, want, func(x, z float64) bool {
			if !reach.main(x, z) || s.a.under(g, x, z) > -0.1 {
				return false
			}
			if p, on := s.under(stands, x, z); on && (p.Solid || p.Woods) {
				return false
			}
			for _, o := range s.a.Npcs {
				if math.Hypot(o.X-x, o.Z-z) < personApart {
					return false
				}
			}
			for _, t := range s.a.Things {
				if math.Hypot(t.X-x, t.Z-z) < s.reachOf(t.Model)*scaleOf(t)+0.6 {
					return false
				}
			}
			return true
		})
		if !ok {
			s.lack(name, "there is nowhere to stand near where they should be")
			continue
		}
		who := Npc{ID: s.id(), Name: name, Kind: calledOr(n.Kind, ""), X: x, Z: z, Facing: s.facing(n.Faces, x, z), Dialogue: n.Dialogue}
		if n.Dialogue != "" && !s.in.Dialogues[n.Dialogue] {
			who.Dialogue = ""
			s.lack("What "+name+" says", "the game has no such dialogue")
		}
		s.a.Npcs[who.ID] = who
		s.lay(who.ID, name, "person", [2]float64{x / s.set.Cell, z / s.set.Cell}, want)
	}
}

func (s *arranging) woods(all []PlanWood, seed uint32) {
	if len(all) == 0 {
		return
	}
	if !slices.ContainsFunc(s.set.Pieces, func(p Piece) bool { return p.Woods }) {
		s.lack("Trees", "there is no piece for them")
		return
	}
	wet := s.a.wet(2)
	s.a.plantWoods(s.set, func(x, z float64) float64 {
		// from parts of the longer side about the middle to cells
		cx, cz := x*s.long()+float64(s.a.Width)/2, z*s.long()+float64(s.a.Depth)/2
		most := 0.0
		for _, w := range all {
			at, ok := s.cells(w.At)
			if !ok {
				continue
			}
			thick := w.Thick
			if thick <= 0 {
				thick = 0.6
			}
			if math.Hypot(cx-at[0], cz-at[1]) <= max(0.6, min(100, w.Reach)/100*s.long()) {
				most = max(most, 0.2+0.8*min(1, thick))
			}
		}
		return most
	}, func(x, z int) bool { return wet(x, z) || s.fronts[[2]int{x, z}] }, seed, s.id)
}

func (s *arranging) air(all []story.Air) {
	if len(all) == 0 {
		return
	}
	if len(s.a.Air) > 0 {
		s.lack("Its light and weather", "the area has its own already: take that away first")
		return
	}
	var out []story.Air
	for _, a := range all[:min(len(all), story.MaxAir)] {
		a.When = ""
		if why := airWrong([]story.Air{a}, s.set); why != "" {
			s.lack(calledOr(a.Title, "Its light and weather"), why)
			continue
		}
		out = append(out, a)
	}
	s.a.Air = out
}

// walked is where one can walk to in an area, over its land and round its
// buildings, in steps of at most a metre.
type walked struct {
	cols, rows int
	step       float64
	part       []int // 0 nowhere
	most       int   // the largest part
}

func (a GameArea) walked(set *PieceSet) *walked {
	step := min(1, set.Cell/4)
	w := &walked{cols: int(math.Round(float64(a.Width) * set.Cell / step)), rows: int(math.Round(float64(a.Depth) * set.Cell / step)), step: step}
	w.part = make([]int, w.cols*w.rows)
	stands, g := a.at(set), a.Ground(set)
	can := func(i int) bool {
		x, z := w.at(i)
		if id, on := stands[[2]int{int(x / set.Cell), int(z / set.Cell)}]; on {
			if p, _ := set.Piece(a.Pieces[id].Piece); p.Solid {
				return false
			}
		}
		return g.Walk(x, z)
	}
	seen := make([]bool, len(w.part))
	most, n := 0, 0
	for i := range w.part {
		if seen[i] {
			continue
		}
		seen[i] = true
		if !can(i) {
			continue
		}
		n++
		size := 0
		for next := []int{i}; len(next) > 0; {
			j := next[len(next)-1]
			next = next[:len(next)-1]
			w.part[j] = n
			size++
			c, r := j%w.cols, j/w.cols
			for _, to := range [][2]int{{c + 1, r}, {c - 1, r}, {c, r + 1}, {c, r - 1}} {
				if to[0] < 0 || to[1] < 0 || to[0] >= w.cols || to[1] >= w.rows {
					continue
				}
				if k := to[1]*w.cols + to[0]; !seen[k] {
					if seen[k] = true; can(k) {
						next = append(next, k)
					}
				}
			}
		}
		if size > most {
			most, w.most = size, n
		}
	}
	return w
}

func (w *walked) at(i int) (x, z float64) {
	return (float64(i%w.cols) + 0.5) * w.step, (float64(i/w.cols) + 0.5) * w.step
}

// main says whether a point is within reach of most of the area.
func (w *walked) main(x, z float64) bool {
	c, r := int(x/w.step), int(z/w.step)
	return w.most > 0 && c >= 0 && r >= 0 && c < w.cols && r < w.rows && w.part[r*w.cols+c] == w.most
}

// LayoutWrong is what nobody would lay out so, of what was laid from an
// area's words: somebody in the water or inside a building, a door against a
// wall, a house in the water, or something out of reach.
func LayoutWrong(a GameArea, set *PieceSet) []string {
	var out []string
	say := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	reach, stands, g, wet := a.walked(set), a.at(set), a.Ground(set), a.wet(0)
	for _, id := range slices.Sorted(maps.Keys(a.Pieces)) {
		pl := a.Pieces[id]
		if !fromWords.MatchString(id) {
			continue
		}
		p, _ := set.Piece(pl.Piece)
		others := maps.Clone(a.Pieces)
		delete(others, id)
		if why := Fit(set, a.Width, a.Depth, others, pl); why != "" {
			say("%s", why)
			continue
		}
		if p.Solid || p.Level {
			w, d, _ := Turned(p, pl.Rot)
			for c := range w * d {
				if wet(pl.X+c%w, pl.Z+c/w) {
					say("the %s at cell %d, %d stands in the water", p.Title, pl.X, pl.Z)
					break
				}
			}
		}
		if p.Door && !a.open(set, reach, stands, p, pl) {
			say("the door of the %s at cell %d, %d cannot be reached", p.Title, pl.X, pl.Z)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(a.Npcs)) {
		n := a.Npcs[id]
		if !fromWords.MatchString(id) {
			continue
		}
		on := stands[[2]int{int(n.X / set.Cell), int(n.Z / set.Cell)}]
		p, _ := set.Piece(a.Pieces[on].Piece)
		switch {
		case a.under(g, n.X, n.Z) > 0:
			say("%s stands in the water", n.Name)
		case p.Solid:
			say("%s stands inside the %s", n.Name, p.Title)
		case !reach.main(n.X, n.Z):
			say("nobody can walk to %s", n.Name)
		}
	}
	return out
}
