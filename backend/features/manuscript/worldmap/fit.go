package worldmap

import (
	"math"
	"slices"
)

// Wants are what the land about a place is like.
const (
	WantLand   = "land" // which is all most need
	WantCoast  = "coast"
	WantIsland = "island"
	WantHills  = "hills"
	WantRiver  = "river"
	WantSea    = "sea"
	WantLake   = "lake"
)

// Site is a place to find room for.
type Site struct {
	ID   string
	Want string
	At   *Point // where it has to stay
}

// Drawing is what to draw a map for.
type Drawing struct {
	Shape    string
	Seed     uint32
	Width    float64 // km; 0 for what the bearings need
	Speeds   Speeds
	Keep     []Circle
	Sites    []Site
	Bearings []Bearing // the most to be believed first
	Before   []Edit    // of the map there is
}

// Draw makes land and puts the places on it so that the bearings hold:
// the edits that make the map so, one new drawing and the scale it takes.
func Draw(d Drawing) []Edit {
	// What cannot hold beside the rest is left out of account
	held := d.Bearings
	if out := Clashes(d.Bearings, d.Speeds); len(out) > 0 {
		held = slices.DeleteFunc(slices.Clone(held), func(b Bearing) bool {
			return slices.ContainsFunc(out, func(c Clash) bool { return c.Key == b.Key })
		})
	}
	width := d.Width
	if width == 0 {
		width = widthFor(held, d.Speeds)
	}
	draw := Edit{Kind: EditDraw, Shape: d.Shape, Seed: d.Seed, Keep: d.Keep}
	set := Edit{Kind: EditSet, Width: width}
	under := Fold(append(slices.Clone(d.Before), set, draw))
	island := func(id string) bool {
		return slices.ContainsFunc(d.Sites, func(s Site) bool { return s.ID == id && s.Want == WantIsland })
	}
	best, most := draw, -1
	for try := range uint64(5) {
		e := draw
		e.Places, e.Fit = under.settle(d.Sites, held, dice{s: uint64(d.Seed)*7 + try})
		w := Fold(append(slices.Clone(d.Before), set, e))
		// Where a ship is said to go, the sea comes in between, and where
		// somebody rides or walks to a part that was kept, land does
		var arms []Stroke
		for _, b := range held {
			m, on := w.Measure(b)
			if !on || m.Trip.Can() || b.Days == 0 {
				continue
			}
			from, of := w.Places[b.From], w.Places[b.Of]
			switch b.By {
			case Foot, Horse:
				arms = append(arms, Stroke{BrushLand, []Point{from, of}, 0.045})
			case Ship:
				if !island(b.From) {
					from = towards(from, of, 0.04)
				}
				if !island(b.Of) {
					of = towards(of, from, 0.04)
				}
				arms = append(arms, Stroke{BrushSea, []Point{from, of}, 0.035})
			}
		}
		if len(arms) > 0 {
			e.Fit = append(arms, e.Fit...)
			w = Fold(append(slices.Clone(d.Before), set, e))
		}
		n := 0
		for _, b := range held {
			if m, on := w.Measure(b); !on || m.Holds {
				n++
			}
		}
		if n > most {
			best, most = e, n
		}
		if n == len(held) {
			break
		}
	}
	return []Edit{set, best}
}

// Settle finds room for more places on a map as it is, those it has staying
// where they are; the land is not changed for them.
func (w *World) Settle(sites []Site, bearings []Bearing, seed uint32) map[string]Point {
	all := slices.Clone(sites)
	for id, p := range w.Places {
		if !slices.ContainsFunc(sites, func(s Site) bool { return s.ID == id }) {
			all = append(all, Site{ID: id, At: &p})
		}
	}
	slices.SortFunc(all, func(a, b Site) int {
		if a.ID < b.ID {
			return -1
		}
		return 1
	})
	places, _ := w.settle(all, bearings, dice{s: uint64(seed)})
	out := map[string]Point{}
	for _, s := range sites {
		out[s.ID] = places[s.ID]
	}
	return out
}

// widthFor is how many km a map is across so that the furthest the bearings
// say has room.
func widthFor(bearings []Bearing, s Speeds) float64 {
	far := map[[2]string]float64{}
	names := []string{}
	for _, b := range bearings {
		km := b.straight(s)
		if km == 0 {
			continue
		}
		for _, id := range []string{b.Of, b.From} {
			if !slices.Contains(names, id) {
				names = append(names, id)
			}
		}
		far[[2]string{b.Of, b.From}], far[[2]string{b.From, b.Of}] = km, km
	}
	if len(names) == 0 {
		return UsualWidth
	}
	for _, k := range names {
		for _, i := range names {
			for _, j := range names {
				a, b := far[[2]string{i, k}], far[[2]string{k, j}]
				if had := far[[2]string{i, j}]; i != j && a > 0 && b > 0 && (had == 0 || a+b < had) {
					far[[2]string{i, j}] = a + b
				}
			}
		}
	}
	most := 0.0
	for _, km := range far {
		most = max(most, km)
	}
	width := most * 1.9
	round := math.Pow(10, math.Floor(math.Log10(width))) / 2 // to 1, 1.5, 2, 2.5 ...
	return math.Ceil(width/round) * round
}

// measures are how far each cell is, in map widths, from what places want.
type measures struct{ land, water, coast, river []float64 }

func (w *World) measure() measures {
	from := func(is func(c int) bool) []float64 {
		far := make([]float64, cells)
		var line []int
		for c := range far {
			if far[c] = 2; is(c) {
				far[c] = 0
				line = append(line, c)
			}
		}
		for ; len(line) > 0; line = line[1:] {
			c := line[0]
			around(c, func(n int, step float64) {
				if d := far[c] + step/W; d < far[n]-1e-9 {
					far[n] = d
					line = append(line, n)
				}
			})
		}
		return far
	}
	wet := func(c int) bool { return w.height[c] <= 0 }
	runs := make([]bool, cells)
	for _, r := range w.rivers {
		for _, c := range r {
			runs[c] = true
		}
	}
	return measures{
		land: from(func(c int) bool { return !wet(c) }), water: from(wet),
		coast: from(func(c int) bool {
			sea := false
			around(c, func(n int, _ float64) { sea = sea || wet(n) })
			return sea && !wet(c)
		}),
		river: from(func(c int) bool { return runs[c] && !wet(c) }),
	}
}

// misfit is how badly the land at a point is what a place wants.
func (w *World) misfit(m measures, want string, p Point) float64 {
	c := p.cell()
	switch want {
	case WantCoast:
		return m.coast[c]
	case WantIsland:
		return max(0, 0.05-m.land[c]) + 0.3*max(0, m.land[c]-0.12)
	case WantSea:
		return max(0, 0.04-m.land[c])
	case WantLake:
		return max(m.land[c]-0.01, 0.02-m.coast[c], 0) // any land but the shore
	case WantHills:
		return m.land[c] + 0.4*max(0, 0.35-w.height[c])
	case WantRiver:
		return m.land[c] + 0.6*min(0.15, m.river[c])
	}
	return m.land[c] + max(0, 0.02-m.water[c])
}

// settle finds a point for each site: by many small moves, each kept when it
// makes the bearings and the land fit better, from several beginnings. Then
// the strokes that bring the land to those it still does not fit.
func (w *World) settle(sites []Site, bearings []Bearing, d dice) (map[string]Point, []Stroke) {
	index := map[string]int{}
	for i, s := range sites {
		index[s.ID] = i
	}
	type pull struct {
		b    Bearing
		a, z int // from and of
		far  float64
	}
	pulls := make([][]pull, len(sites))
	for _, b := range bearings {
		a, has := index[b.From]
		z, is := index[b.Of]
		if !has || !is || a == z {
			continue
		}
		p := pull{b, a, z, b.straight(w.Speeds) / w.Width}
		pulls[a] = append(pulls[a], p)
		pulls[z] = append(pulls[z], p)
	}
	m := w.measure()
	spots := make([]Point, len(sites))
	cost := func(i int) float64 {
		at, sum := spots[i], 0.0
		sum += 9 * w.misfit(m, sites[i].Want, at)
		for j, o := range spots {
			if j != i {
				if gap := 0.05 - at.far(o); gap > 0 {
					sum += 25 * gap
				}
			}
		}
		for _, p := range pulls[i] {
			from, of := spots[p.a], spots[p.z]
			if p.b.Way != "" {
				if off := p.b.off(from, of); off > 25 {
					sum += (off - 25) / 20
				}
			}
			if p.far > 0 {
				if by := math.Abs(math.Log(max(1e-6, from.far(of)) / p.far)); by > 0.12 {
					sum += 4 * (by - 0.12)
				}
			}
			if p.b.By == Ship { // over water, but for its ends
				for t := 0.3; t < 0.8; t += 0.1 {
					if w.height[(Point{lerp(from[0], of[0], t), lerp(from[1], of[1], t)}).cell()] > 0 {
						sum += 0.25
					}
				}
			}
			if limit := max(nearKm/w.Width, 0.08) * 0.8; p.b.Near && from.far(of) > limit {
				sum += 1 + 10*(from.far(of)-limit)
			}
		}
		return sum
	}
	total := func() float64 {
		sum := 0.0
		for i := range spots {
			sum += cost(i)
		}
		return sum
	}
	const margin = 0.06
	inside := func(p Point) Point {
		return Point{min(1-margin, max(margin, p[0])), min(Tall-margin, max(margin, p[1]))}
	}
	var free []int
	for i, s := range sites {
		if s.At == nil {
			free = append(free, i)
		}
	}
	best, least := make([]Point, len(sites)), math.Inf(1)
	for range 6 {
		for i, s := range sites {
			spots[i] = inside(Point{d.roll(), d.roll() * Tall})
			if s.At != nil {
				spots[i] = *s.At
			}
		}
		if len(free) > 0 {
			steps := 700 * len(free)
			for n := range steps {
				hot := 1 - float64(n)/float64(steps)
				i := free[int(d.next()%uint64(len(free)))]
				had, was := cost(i), spots[i]
				spots[i] = inside(Point{was[0] + 0.35*hot*hot*d.spread() + 0.012*d.spread(), was[1] + 0.35*hot*hot*d.spread() + 0.012*d.spread()})
				if more := cost(i) - had; more > 0 && d.roll() > math.Exp(-more/(0.25*hot+1e-3)) {
					spots[i] = was
				}
			}
		}
		if t := total(); t < least {
			least = t
			copy(best, spots)
		}
	}
	places := make(map[string]Point, len(sites))
	var cut, rise []Stroke // the sea first, so that land made for a place stays
	for i, s := range sites {
		p := best[i].round()
		places[s.ID] = p
		if s.At != nil {
			continue
		}
		c := p.cell()
		land := func(r float64) { rise = append(rise, Stroke{BrushLand, []Point{p}, r}) }
		switch s.Want {
		case WantCoast:
			if m.coast[c] <= 0.012 {
				continue
			}
			if m.land[c] > 0 {
				land(0.03) // a spit of land, or an island
				continue
			}
			// an arm of the sea comes up to it
			sea := nearest(p, func(c int) bool { return w.height[c] < -0.03 })
			if sea == nil {
				sea = &Point{p[0], 0}
			}
			cut = append(cut, Stroke{BrushSea, []Point{towards(p, *sea, 0.026), *sea}, 0.026})
			land(0.014)
		case WantIsland:
			if w.misfit(m, WantIsland, p) > 0.015 {
				cut = append(cut, Stroke{BrushSea, []Point{p}, 0.085})
			}
			land(0.036)
		case WantSea, WantLake:
			if w.misfit(m, s.Want, p) > 0.01 {
				cut = append(cut, Stroke{BrushSea, []Point{p}, 0.045})
			}
		default:
			if m.land[c] > 0 {
				land(0.05)
			}
			if s.Want == WantHills && w.height[c] < 0.3 {
				rise = append(rise, Stroke{BrushHills, []Point{p}, 0.05})
			}
		}
	}
	return places, append(cut, rise...)
}

// towards is the point so far from one on the way to another.
func towards(a, b Point, far float64) Point {
	t := min(1, far/max(a.far(b), 1e-9))
	return Point{lerp(a[0], b[0], t), lerp(a[1], b[1], t)}
}

// nearest is the middle of the nearest cell that is so.
func nearest(p Point, is func(c int) bool) *Point {
	var out *Point
	least := math.Inf(1)
	for c := range cells {
		if q := at(c); is(c) && p.far(q) < least {
			least = p.far(q)
			out = &q
		}
	}
	return out
}
