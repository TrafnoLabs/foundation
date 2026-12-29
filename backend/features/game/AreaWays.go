package game

import (
	"encoding/base64"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/game/ground"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// What a map has besides hills, in an area (forge 394g-6): its rivers cut
// into the land, its roads laid with the piece set's own pieces, coming in
// and going out where they do on the map, and its woods as trees. Nobody
// counts cells for a road: whoever has one gives a line, and roads turns it
// into pieces that meet.

// roadEdge is the edge type a piece of road meets another with.
const roadEdge = "road"

// fromMap are the ids of the pieces the map put there, which it takes away
// again when it is followed anew.
var fromMap = regexp.MustCompile(`^map[0-9]+$`)

// course is a line through an area, in cells from its north-west corner.
type course [][2]float64

// coursesOf are a map's rivers or roads as they go through an area of w by d
// cells about a point of the map, cut off at its edges.
func coursesOf(m *story.Map, line string, at [2]float64, across float64, w, d int) []course {
	long := float64(max(w, d))
	in := func(p [2]float64) [2]float64 {
		return [2]float64{(p[0]-at[0])/across*long + float64(w)/2, (p[1]-at[1])/across*long + float64(d)/2}
	}
	var out []course
	for _, l := range m.Lines {
		if l.Line != line {
			continue
		}
		var now course
		for i := 1; i < len(l.Points); i++ {
			a, b, ok := clip(in(l.Points[i-1]), in(l.Points[i]), float64(w), float64(d))
			if !ok {
				continue
			}
			if len(now) == 0 || now[len(now)-1] != a {
				if len(now) > 1 {
					out = append(out, now)
				}
				now = course{a}
			}
			if a != b {
				now = append(now, b)
			}
		}
		if len(now) > 1 {
			out = append(out, now)
		}
	}
	return out
}

// clip is the part of a line within w by d, if any.
func clip(a, b [2]float64, w, d float64) (from, to [2]float64, ok bool) {
	t0, t1 := 0.0, 1.0
	dx, dz := b[0]-a[0], b[1]-a[1]
	for _, e := range [][2]float64{{-dx, a[0]}, {dx, w - a[0]}, {-dz, a[1]}, {dz, d - a[1]}} {
		switch {
		case e[0] == 0 && e[1] < 0:
			return a, b, false
		case e[0] < 0:
			t0 = max(t0, e[1]/e[0])
		case e[0] > 0:
			t1 = min(t1, e[1]/e[0])
		}
	}
	if t0 > t1 {
		return a, b, false
	}
	from, to = a, b
	if t0 > 0 {
		from = [2]float64{a[0] + dx*t0, a[1] + dz*t0}
	}
	if t1 < 1 {
		to = [2]float64{a[0] + dx*t1, a[1] + dz*t1}
	}
	return from, to, true
}

// from is how far a point is from the line, in cells.
func (c course) from(x, z float64) float64 {
	best := math.Inf(1)
	for i := 1; i < len(c); i++ {
		a, b := c[i-1], c[i]
		dx, dz := b[0]-a[0], b[1]-a[1]
		t := 0.0
		if long := dx*dx + dz*dz; long > 0 {
			t = min(1, max(0, ((x-a[0])*dx+(z-a[1])*dz)/long))
		}
		best = min(best, math.Hypot(x-a[0]-dx*t, z-a[1]-dz*t))
	}
	return best
}

// cutRivers sinks rivers into land. The water of an area is all one height,
// so where there is none yet it stands as high as the lowest the river comes
// to, and the land rises from its banks no steeper than is walked.
func cutRivers(l *ground.Land, rivers []course, cell float64) {
	if len(rivers) == 0 {
		return
	}
	const half = 0.8 // of a cell from the middle to the bank: more than any corner is from a line through its cell
	far := func(x, z int) float64 {
		best := math.Inf(1)
		for _, r := range rivers {
			best = min(best, r.from(float64(x), float64(z)))
		}
		return best
	}
	if l.Water == nil {
		least := math.MaxInt
		for z, row := range l.Heights {
			for x, h := range row {
				if far(x, z) < half {
					least = min(least, h)
				}
			}
		}
		if least == math.MaxInt {
			return
		}
		l.Water = &least
		for _, row := range l.Heights {
			for x := range row {
				row[x] = max(row[x], least+4) // what was dry stays dry
			}
		}
	}
	water := *l.Water
	for z, row := range l.Heights {
		for x, h := range row {
			switch f := far(x, z) - half; {
			case f < 0:
				row[x] = min(h, water-12)
			case h > water:
				row[x] = min(h, water+4+int(f*cell*5)) // 0.5 m in a metre
			}
		}
	}
}

// at is what stands on each cell of an area.
func (a GameArea) at(set *PieceSet) map[[2]int]string {
	out := map[[2]int]string{}
	for id, pl := range a.Pieces {
		p, _ := set.Piece(pl.Piece)
		w, d, _ := Turned(p, pl.Rot)
		for z := pl.Z; z < pl.Z+d; z++ {
			for x := pl.X; x < pl.X+w; x++ {
				out[[2]int{x, z}] = id
			}
		}
	}
	return out
}

const sides = "nesw"

// roadPiece is the piece of a set, and its turn, with a road's end on just
// these of its sides.
func roadPiece(set *PieceSet, on [4]bool) (piece string, rot int, ok bool) {
	for _, p := range set.Pieces {
		if p.Size != [2]int{1, 1} || p.Door || p.Boundary {
			continue
		}
		for rot := range 4 {
			_, _, e := Turned(p, rot)
			if [4]bool{e.N[0] == roadEdge, e.E[0] == roadEdge, e.S[0] == roadEdge, e.W[0] == roadEdge} == on {
				return p.ID, rot, true
			}
		}
	}
	return "", 0, false
}

// layRoads lays roads along lines: each goes the way of its line, round what
// stands there, through water only where it must, joins a road it meets, and
// goes on out of the area where its line does. It gives the cells it took.
func (a *GameArea) layRoads(set *PieceSet, roads []course, wet func(x, z int) bool, id func() string) [][2]int {
	if _, ok := set.EdgeTypes[roadEdge]; !ok {
		return nil
	}
	stands := a.at(set)
	free := func(c [2]int) bool {
		if c[0] < 0 || c[1] < 0 || c[0] >= a.Width || c[1] >= a.Depth {
			return false
		}
		on, taken := stands[c]
		if !taken {
			return true
		}
		p, _ := set.Piece(a.Pieces[on].Piece)
		return p.Bare
	}
	edges := map[side]string{} // of what stands there
	for _, pl := range a.Pieces {
		p, _ := set.Piece(pl.Piece)
		maps.Copy(edges, boundary(p, pl))
	}
	next := func(c [2]int, s int) [2]int {
		st := step[sides[s]]
		return [2]int{c[0] + st[0], c[1] + st[1]}
	}
	// joins says whether a road of what stands there ends at that side of a cell
	joins := func(c [2]int, s int) bool {
		n := next(c, s)
		return edges[side{n[0], n[1], opposite[sides[s]]}] == roadEdge
	}
	laid := map[[2]int][4]bool{}
	cells := func(yield func([2]int) bool) {
		for z := range a.Depth {
			for x := range a.Width {
				if !yield([2]int{x, z}) {
					return
				}
			}
		}
	}
	// nearest is the free cell nearest a point that is as wanted
	nearest := func(p [2]float64, within float64, want func([2]int) bool) ([2]int, bool) {
		best, found := [2]int{}, false
		for c := range cells {
			if far := math.Hypot(float64(c[0])+0.5-p[0], float64(c[1])+0.5-p[1]); far < within && free(c) && want(c) {
				best, within, found = c, far, true
			}
		}
		return best, found
	}
	// end is the cell a road begins or ends in, and the side it leaves by
	end := func(p [2]float64) (c [2]int, out int, ok bool) {
		for s, on := range []bool{p[1] <= 0, p[0] >= float64(a.Width), p[1] >= float64(a.Depth), p[0] <= 0} {
			if on {
				c, ok = nearest(p, math.Inf(1), func(c [2]int) bool {
					n := next(c, s)
					return n[0] < 0 || n[1] < 0 || n[0] >= a.Width || n[1] >= a.Depth
				})
				return c, s, ok
			}
		}
		// Near a road that is there it joins that one
		if c, ok = nearest(p, 3.5, func(c [2]int) bool {
			return joins(c, 0) || joins(c, 1) || joins(c, 2) || joins(c, 3)
		}); ok {
			return c, -1, true
		}
		c, ok = nearest(p, math.Inf(1), func([2]int) bool { return true })
		return c, -1, ok
	}
	for _, r := range roads {
		if len(r) < 2 {
			continue
		}
		from, outFrom, ok := end(r[0])
		to, outTo, ok2 := end(r[len(r)-1])
		if !ok || !ok2 {
			continue
		}
		path := cheapest(from, to, a.Width, a.Depth, func(c [2]int) float64 {
			if !free(c) {
				return math.Inf(1)
			}
			if _, there := laid[c]; there {
				return 0.3
			}
			cost := 1 + 1.5*r.from(float64(c[0])+0.5, float64(c[1])+0.5)
			if wet(c[0], c[1]) {
				cost += 6
			}
			return cost
		})
		for i, c := range path {
			on := laid[c]
			for s := range 4 {
				n := next(c, s)
				if i > 0 && n == path[i-1] || i < len(path)-1 && n == path[i+1] || joins(c, s) ||
					i == 0 && s == outFrom || i == len(path)-1 && s == outTo {
					on[s] = true
				}
			}
			laid[c] = on
		}
	}
	var took [][2]int
	for c := range cells {
		on, ok := laid[c]
		if !ok {
			continue
		}
		piece, rot, ok := roadPiece(set, on)
		if !ok {
			continue // a cell a road only begins and ends in
		}
		if old, bare := stands[c]; bare {
			delete(a.Pieces, old)
		}
		pl := Placement{ID: id(), Piece: piece, X: c[0], Z: c[1], Rot: rot}
		a.Pieces[pl.ID] = pl
		took = append(took, c)
	}
	return took
}

// cheapest is the cheapest way from one cell to another over cells side by
// side, both with it; nil when there is none.
func cheapest(from, to [2]int, w, d int, cost func([2]int) float64) [][2]int {
	n := w * d
	far, back, done := make([]float64, n), make([]int, n), make([]bool, n)
	for i := range far {
		far[i], back[i] = math.Inf(1), -1
	}
	start, goal := from[1]*w+from[0], to[1]*w+to[0]
	far[start] = 0
	for {
		i := -1
		for j := range far {
			if !done[j] && !math.IsInf(far[j], 1) && (i < 0 || far[j] < far[i]) {
				i = j
			}
		}
		if i < 0 {
			return nil
		}
		if i == goal {
			break
		}
		done[i] = true
		x, z := i%w, i/w
		for _, c := range [][2]int{{x, z - 1}, {x + 1, z}, {x, z + 1}, {x - 1, z}} {
			if c[0] < 0 || c[1] < 0 || c[0] >= w || c[1] >= d {
				continue
			}
			if j := c[1]*w + c[0]; far[i]+cost(c) < far[j] {
				far[j], back[j] = far[i]+cost(c), i
			}
		}
	}
	var out [][2]int
	for i := goal; i >= 0; i = back[i] {
		out = append(out, [2]int{i % w, i / w})
	}
	slices.Reverse(out)
	return out
}

// woodedAbout says how wooded a map is about a point, from 0 to 1, taking
// points as heightsAbout does.
func woodedAbout(m *story.Map, at [2]float64, across float64) func(x, z float64) float64 {
	woods, _ := base64.StdEncoding.DecodeString(m.Woods)
	bit := func(x, z int) float64 {
		c := min(story.MapH-1, max(0, z))*story.MapW + min(story.MapW-1, max(0, x))
		if c/8 < len(woods) && woods[c/8]&(0x80>>(c%8)) != 0 {
			return 1
		}
		return 0
	}
	return func(x, z float64) float64 {
		x, z = (at[0]+x*across)*story.MapW-0.5, (at[1]+z*across)*story.MapW-0.5
		i, j := math.Floor(x), math.Floor(z)
		u, v := x-i, z-j
		n := bit(int(i), int(j))*(1-u) + bit(int(i)+1, int(j))*u
		s := bit(int(i), int(j)+1)*(1-u) + bit(int(i)+1, int(j)+1)*u
		return n*(1-v) + s*v
	}
}

// plantWoods stands trees where it is wooded, never so thick that nobody
// comes through, nor on what stands there or where somebody does.
func (a *GameArea) plantWoods(set *PieceSet, wooded func(x, z float64) float64, wet func(x, z int) bool, seed uint32, id func() string) {
	var trees []Piece // the widest first
	for _, p := range set.Pieces {
		if p.Woods {
			trees = append(trees, p)
		}
	}
	if len(trees) == 0 {
		return
	}
	slices.SortStableFunc(trees, func(x, y Piece) int { return y.Size[0]*y.Size[1] - x.Size[0]*x.Size[1] })
	keep := map[[2]int]bool{}
	on := func(x, z float64) { keep[[2]int{int(x / set.Cell), int(z / set.Cell)}] = true }
	for _, n := range a.Npcs {
		on(n.X, n.Z)
	}
	for _, t := range a.Things {
		on(t.X, t.Z)
	}
	long := float64(max(a.Width, a.Depth))
	stands := a.at(set)
	for z := range a.Depth {
	cell:
		for x := range a.Width {
			dice := func(n uint32) float64 { return (ground.Dice(seed+n, int32(x), int32(z)) + 1) / 2 }
			w := wooded((float64(x)+0.5-float64(a.Width)/2)/long, (float64(z)+0.5-float64(a.Depth)/2)/long)
			if w+(dice(1)-0.5)*0.5 < 0.5 || dice(2) > 0.65 {
				continue
			}
			p := trees[0]
			if dice(3) > 0.45 {
				p = trees[len(trees)-1]
			}
			for cz := z; cz < z+p.Size[1]; cz++ {
				for cx := x; cx < x+p.Size[0]; cx++ {
					c := [2]int{cx, cz}
					old, taken := stands[c]
					under, _ := set.Piece(a.Pieces[old].Piece)
					if cx >= a.Width || cz >= a.Depth || keep[c] || taken && !under.Bare || wet(cx, cz) {
						continue cell
					}
				}
			}
			pl := Placement{ID: "", Piece: p.ID, X: x, Z: z}
			// What is bare gives way, unless the trees do not fit there
			others := maps.Clone(a.Pieces)
			for cz := z; cz < z+p.Size[1]; cz++ {
				for cx := x; cx < x+p.Size[0]; cx++ {
					delete(others, stands[[2]int{cx, cz}])
				}
			}
			if Fit(set, a.Width, a.Depth, others, pl) != "" {
				continue
			}
			pl.ID = id()
			a.Pieces = others
			a.Pieces[pl.ID] = pl
			for cz := z; cz < z+p.Size[1]; cz++ {
				for cx := x; cx < x+p.Size[0]; cx++ {
					stands[[2]int{cx, cz}] = pl.ID
				}
			}
		}
	}
}

// followMap lays what the map has into an area whose land was just begun
// from it: its rivers, its roads and its woods, in place of what it laid
// before. Whatever else stands there stays.
func (a *GameArea) followMap(set *PieceSet, m *story.Map, at [2]float64, across float64, seed uint32) {
	a.Pieces = maps.Clone(a.Pieces)
	if a.Pieces == nil {
		a.Pieces = map[string]Placement{}
	}
	maps.DeleteFunc(a.Pieces, func(id string, pl Placement) bool { return fromMap.MatchString(id) && pl.Link == "" })
	n := 0
	id := func() string {
		for {
			n++
			if s := fmt.Sprintf("map%d", n); a.Pieces[s].ID == "" && a.Things[s].ID == "" {
				return s
			}
		}
	}
	l := a.Land
	cutRivers(l, coursesOf(m, "river", at, across, a.Width, a.Depth), set.Cell)
	a.dryLand(l, set)
	// wet says whether a corner of a cell is less than so far over the water
	wet := func(over int) func(x, z int) bool {
		return func(x, z int) bool {
			return l.Water != nil && min(l.Heights[z][x], l.Heights[z][x+1], l.Heights[z+1][x], l.Heights[z+1][x+1]) < *l.Water+over
		}
	}
	for _, c := range a.layRoads(set, coursesOf(m, "road", at, across, a.Width, a.Depth), wet(-ground.Wade), id) {
		if l.Water == nil {
			break
		}
		// Where a road goes through water there is a ford
		for _, k := range [][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
			h := &l.Heights[c[1]+k[1]][c[0]+k[0]]
			*h = max(*h, *l.Water-3)
		}
	}
	a.plantWoods(set, woodedAbout(m, at, across), wet(2), seed, id)
}
