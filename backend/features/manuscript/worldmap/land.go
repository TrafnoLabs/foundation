package worldmap

import (
	"container/heap"
	"math"
	"slices"
)

// Shapes a map can be made in.
const (
	ShapeIsland  = "island"  // one, with sea all around
	ShapeIslands = "islands" // many
	ShapeCoast   = "coast"   // land on one side, sea on the other
	ShapeInland  = "inland"  // land all around, with lakes
	ShapeBlank   = "blank"   // flat, for a town or a house drawn by hand
	ShapePicture = "picture" // one of the author's own, with nothing drawn under it
)

// Shapes are all of them.
var Shapes = []string{ShapeIsland, ShapeIslands, ShapeCoast, ShapeInland, ShapeBlank, ShapePicture}

// plain is the height of flat land; the sea is where a height is 0 or less.
const plain = 0.08

// land is heights with how wooded each cell is. A height is about the
// highest mountain's at 1.
type land struct {
	height, trees []float64
}

func newLand() land { return land{height: make([]float64, cells), trees: make([]float64, cells)} }

// grow makes land from a seed.
func grow(shape string, seed uint64) land {
	l := newLand()
	if shape == ShapeBlank || shape == ShapePicture {
		for c := range l.height {
			l.height[c] = plain
		}
		return l
	}
	d := dice{s: seed*0x2545F491 + 11}
	base, warp, ridge, wet := noise(d.next()), noise(d.next()), noise(d.next()), noise(d.next())
	turn := d.roll() * 2 * math.Pi
	cos, sin := math.Cos(turn), math.Sin(turn)
	middle := Point{0.5 + 0.06*d.spread(), Tall/2 + 0.05*d.spread()}
	long := 0.9 + 0.5*d.roll()
	water := 0.0 // how much of the map is under water
	switch shape {
	case ShapeIsland:
		water = 0.52 + 0.1*d.roll()
	case ShapeIslands:
		water = 0.66 + 0.08*d.roll()
	case ShapeCoast:
		water = 0.34 + 0.12*d.roll()
	case ShapeInland:
		water = 0.04 + 0.03*d.roll()
	}
	rise := make([]float64, cells)
	for c := range rise {
		p := at(c)
		x := p[0]*3 + 0.5*warp.at(p[0]*4, p[1]*4)
		y := p[1]*3 + 0.5*warp.at(p[0]*4+31, p[1]*4+7)
		h := base.rough(x, y, 6)
		dx, dy := (p[0]-middle[0])*2, (p[1]-middle[1])*2/Tall
		u, v := dx*cos+dy*sin, -dx*sin+dy*cos
		round := math.Hypot(u/long, v*long)
		// Nothing but water at the edges, so that an island is one
		edge := smooth((min(p[0], 1-p[0], p[1], Tall-p[1]) - 0.015 + 0.05*warp.rough(p[0]*7+3, p[1]*7, 3)) / 0.11)
		switch shape {
		case ShapeIsland:
			h = 0.95*h - 0.9*round*round
			h = lerp(-3, h, edge)
		case ShapeIslands:
			h = base.rough(x*2, y*2, 6) - 0.35*round*round
			h = lerp(-3, h, edge)
		case ShapeCoast:
			h = 1.15*h + 0.9*(dx*cos+dy*sin)
		case ShapeInland:
			h = 0.8*h + 0.25
		}
		rise[c] = h
	}
	sorted := slices.Clone(rise)
	slices.Sort(sorted)
	sea := sorted[int(water*cells)]
	low, high := sorted[0], sorted[cells-1]
	if shape == ShapeIsland || shape == ShapeIslands {
		low = sea - 1
	}
	for c, h := range rise {
		p := at(c)
		if h <= sea {
			l.height[c] = -0.02 - 0.6*min(1, (sea-h)/(sea-low+1e-9))
			continue
		}
		up := (h - sea) / (high - sea + 1e-9) // 0 at the shore, 1 at the top
		crest := ridge.ridges(p[0]*4.5+0.3*warp.at(p[0]*6, p[1]*6), p[1]*4.5, 4)
		where := smooth((ridge.at(p[0]*2.2+50, p[1]*2.2) + 0.35) / 0.8)
		l.height[c] = min(1, 0.012+0.28*up+0.025*max(0, base.at(p[0]*38, p[1]*38))*smooth(up*12)+0.9*smooth(up*2.2)*where*max(0, crest-0.45)*1.6)
		l.trees[c] = min(1, max(0, 0.5+1.5*wet.rough(p[0]*5, p[1]*5, 4)-1.6*max(0, l.height[c]-0.3)))
	}
	l.sink(9)
	return l
}

// sink takes away islands too small to be more than a speck.
func (l land) sink(least int) {
	seen := make([]bool, cells)
	for c, h := range l.height {
		if seen[c] || h <= 0 {
			continue
		}
		seen[c] = true
		group := []int{c}
		for i := 0; i < len(group); i++ {
			around(group[i], func(n int, _ float64) {
				if !seen[n] && l.height[n] > 0 {
					seen[n] = true
					group = append(group, n)
				}
			})
		}
		if len(group) < least {
			for _, n := range group {
				l.height[n] = -0.02
			}
		}
	}
}

// blend takes the land it had where keep says so, and other's elsewhere.
func (l land) blend(other land, keep []Circle) {
	for c := range l.height {
		w := 0.0
		for _, k := range keep {
			w = max(w, 1-smooth((at(c).far(k.At)-k.Radius)/(0.35*k.Radius+0.02)))
		}
		l.height[c] = lerp(other.height[c], l.height[c], w)
		l.trees[c] = lerp(other.trees[c], l.trees[c], w)
	}
}

// Brushes for changing the land by hand.
const (
	BrushLand  = "land"  // raises the sea to land
	BrushSea   = "sea"   // cuts the land down to sea
	BrushHills = "hills" // raises the land
	BrushPlain = "plain" // makes it flat and bare
	BrushTrees = "trees" // grows a wood
)

// Brushes are all of them.
var Brushes = []string{BrushLand, BrushSea, BrushHills, BrushPlain, BrushTrees}

// Stroke is one movement of a brush.
type Stroke struct {
	Brush  string  `json:"brush"`
	Points []Point `json:"points"`
	Radius float64 `json:"radius"`
}

func (l land) brush(s Stroke) {
	near := make(map[int]float64)
	line := along(s.Points, 0.5/W)
	reach := int(s.Radius*W) + 1
	for _, p := range line {
		x, y := int(p[0]*W), int(p[1]*W)
		for cy := max(0, y-reach); cy <= min(H-1, y+reach); cy++ {
			for cx := max(0, x-reach); cx <= min(W-1, x+reach); cx++ {
				c := cy*W + cx
				d := at(c).far(p)
				if had, is := near[c]; d <= s.Radius && (!is || d < had) {
					near[c] = d
				}
			}
		}
	}
	for c, d := range near {
		if s.Brush == BrushLand || s.Brush == BrushSea { // no coast is a circle
			p := at(c)
			d += 0.45 * d * noise(77).rough(p[0]*16, p[1]*16, 3)
		}
		w := smooth(1.6 * (1 - d/s.Radius))
		h := l.height[c]
		switch s.Brush {
		case BrushLand:
			if h < plain {
				l.height[c] = max(h, lerp(-0.05, plain, w))
			}
		case BrushSea:
			if h > -0.12 {
				l.height[c] = min(h, lerp(0.05, -0.12, w))
			}
			l.trees[c] *= 1 - w
		case BrushHills:
			if h > 0 {
				l.height[c] = min(1, h+0.3*w*(0.75+0.5*l.lump(c)))
			}
		case BrushPlain:
			if h > 0 {
				l.height[c] = lerp(h, min(h, plain), w)
				l.trees[c] *= 1 - w
			}
		case BrushTrees:
			if h > 0 {
				l.trees[c] = max(l.trees[c], w)
			}
		}
	}
}

// lump makes raised hills uneven, the same each time.
func (l land) lump(c int) float64 {
	p := at(c)
	return noise(4242).ridges(p[0]*9, p[1]*9, 3)
}

// carve cuts a bed for a river drawn by hand, down all the way.
func (l land) carve(line []Point) {
	bed, last := math.Inf(1), -1
	for _, p := range along(line, 0.4/W) {
		c := p.cell()
		if c == last {
			continue
		}
		last = c
		if l.height[c] <= 0 {
			if !math.IsInf(bed, 1) {
				return // it has come to water
			}
			continue
		}
		bed = max(1e-4, min(l.height[c], bed-1e-5))
		l.height[c] = bed
		around(c, func(n int, _ float64) {
			if l.height[n] > bed+0.05 {
				l.height[n] = lerp(bed+0.02, l.height[n], 0.6)
			}
		})
	}
}

// water is how a land's rain runs to the sea.
type water struct {
	down   []int32 // the next cell of the way to the sea, -1 in the water
	flow   []float64
	lake   []bool
	rivers [][]int // each from where it rises to the water or a larger one
}

// how much rain makes a river, in cells of land
const riverFlow = 90

// lakeCells is the fewest cells a lake is drawn with.
const lakeCells = 9

// mostLakes is how many hollows are lakes at most.
const mostLakes = 5

type spill struct {
	cell int
	h    float64
	n    int // in the order found, so that equal heights always go alike
}
type spills []spill

func (s spills) Len() int { return len(s) }
func (s spills) Less(i, j int) bool {
	return s[i].h < s[j].h || s[i].h == s[j].h && s[i].n < s[j].n
}
func (s spills) Swap(i, j int) { s[i], s[j] = s[j], s[i] }
func (s *spills) Push(v any)   { *s = append(*s, v.(spill)) }
func (s *spills) Pop() any {
	old := *s
	v := old[len(old)-1]
	*s = old[:len(old)-1]
	return v
}

// rain fills every hollow to where it spills over, so that from any cell the
// way down never climbs, and finds the rivers. springs are where rivers
// drawn by hand rise; those are all there are on land that is not wet.
func (l land) rain(springs []Point, wet bool) water {
	w := water{down: make([]int32, cells), flow: make([]float64, cells), lake: make([]bool, cells)}
	seen := make([]bool, cells)
	var open spills
	n := 0
	push := func(c int) {
		seen[c] = true
		n++
		heap.Push(&open, spill{c, l.height[c], n})
	}
	for c, h := range l.height {
		w.down[c] = -1
		if h <= 0 {
			push(c)
		}
	}
	if n == 0 {
		return w // a map with no water has no rivers
	}
	filled := make([]float64, cells)
	order := make([]int, 0, cells)
	for open.Len() > 0 {
		c := heap.Pop(&open).(spill).cell
		order = append(order, c)
		around(c, func(m int, _ float64) {
			if seen[m] {
				return
			}
			w.down[m] = int32(c)
			// over flat ground it wanders, a little higher here than there
			if low := max(l.height[c], 0) + 1e-7*(1+40*dice{s: uint64(m)}.first()); l.height[m] < low {
				filled[m] = low - l.height[m]
				l.height[m] = low
			}
			push(m)
		})
	}
	// The hollows widest and deep enough are lakes; the others have filled up
	done := make([]bool, cells)
	var hollows [][]int
	for c := range filled {
		if done[c] || filled[c] < 0.008 {
			continue
		}
		group, deepest := []int{c}, 0.0
		done[c] = true
		for i := 0; i < len(group); i++ {
			deepest = max(deepest, filled[group[i]])
			around(group[i], func(m int, _ float64) {
				if !done[m] && filled[m] >= 0.008 {
					done[m] = true
					group = append(group, m)
				}
			})
		}
		if len(group) >= lakeCells && deepest > 0.025 {
			hollows = append(hollows, group)
		}
	}
	slices.SortStableFunc(hollows, func(a, b []int) int { return len(b) - len(a) })
	for _, g := range hollows[:min(len(hollows), mostLakes)] {
		for _, m := range g {
			w.lake[m] = true
		}
	}
	for _, p := range springs {
		w.flow[p.cell()] += riverFlow
	}
	river := func(c int) bool { return w.flow[c] >= riverFlow && l.height[c] > 0 && !w.lake[c] }
	fed := make([]bool, cells) // a river comes in from above
	for i := len(order) - 1; i >= 0; i-- {
		c := order[i]
		if l.height[c] <= 0 {
			continue
		}
		if wet {
			w.flow[c]++
		}
		if d := w.down[c]; d >= 0 {
			w.flow[d] += w.flow[c]
			if river(c) {
				fed[d] = true
			}
		}
	}
	drawn := make([]bool, cells)
	var heads []int
	for c := range w.flow {
		if river(c) && !fed[c] {
			heads = append(heads, c)
		}
	}
	slices.SortStableFunc(heads, func(a, b int) int { return int(l.height[b]*1e6) - int(l.height[a]*1e6) })
	for _, c := range heads {
		var r []int
		for c >= 0 {
			r = append(r, c)
			if drawn[c] || l.height[c] <= 0 || w.lake[c] {
				break
			}
			drawn[c] = true
			c = int(w.down[c])
		}
		if len(r) >= 5 {
			w.rivers = append(w.rivers, r)
		}
	}
	return w
}
