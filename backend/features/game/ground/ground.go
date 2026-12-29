// Package ground is the land under an area of a game (forge 394g-2): how
// high it is at each corner of the area's cells, the water in it, what a
// building does to it, where somebody can walk, and the strokes that shape
// it by hand.
//
// Heights are whole tenths of a metre, and every sum here is done the same
// way in the browser (frontend/engine/src/area/Land.ts): testdata/ground.json
// holds the two together. An area without land is flat.
package ground

import (
	"fmt"
	"math"
	"slices"
)

const (
	// Most is how high or deep land may be, in tenths of a metre.
	Most = 2000
	// Steep is what nobody walks up or down: a rise of 0.8 m in a metre.
	Steep = 0.8
	// Wade is how deep somebody walks into water, in tenths of a metre.
	Wade = 5
	// mostCorners bounds a side of the land, for areas of up to 64 cells.
	mostCorners = 65
)

// Land is the ground of an area.
type Land struct {
	// Water is how high the water stands, in tenths of a metre; there is
	// none when left out.
	Water *int `json:"water,omitempty"`
	// Heights are those of the corners of the cells in tenths of a metre: a
	// row from west to east for each line between cells from north to south,
	// so one more each way than there are cells. Past the last, the land
	// goes on as it is there.
	Heights [][]int `json:"heights"`
}

// Check says what is wrong with land, or "".
func (l *Land) Check() string {
	if l == nil {
		return ""
	}
	if len(l.Heights) < 1 || len(l.Heights) > mostCorners {
		return fmt.Sprintf("land has 1 to %d rows of heights, one for each line between cells", mostCorners)
	}
	if l.Water != nil && (*l.Water < -Most || *l.Water > Most) {
		return fmt.Sprintf("water stands at -%d to %d tenths of a metre", Most, Most)
	}
	for i, row := range l.Heights {
		if len(row) < 1 || len(row) > mostCorners || len(row) != len(l.Heights[0]) {
			return fmt.Sprintf("row %d of the land has %d heights: every row has as many, 1 to %d", i, len(row), mostCorners)
		}
		for _, h := range row {
			if h < -Most || h > Most {
				return fmt.Sprintf("a height is -%d to %d tenths of a metre, not %d", Most, Most, h)
			}
		}
	}
	return ""
}

// Fitted is the land of an area of w by d cells, a height for each corner;
// flat for no land.
func (l *Land) Fitted(w, d int) *Land {
	out := &Land{Heights: make([][]int, d+1)}
	if l != nil && l.Water != nil {
		water := *l.Water
		out.Water = &water
	}
	for z := range out.Heights {
		out.Heights[z] = make([]int, w+1)
		if l == nil || len(l.Heights) == 0 {
			continue
		}
		row := l.Heights[min(z, len(l.Heights)-1)]
		for x := range out.Heights[z] {
			out.Heights[z][x] = row[min(x, len(row)-1)]
		}
	}
	return out
}

// Same says whether two are the same land under an area of w by d cells.
func Same(a, b *Land, w, d int) bool {
	if a == nil || b == nil {
		return a == b
	}
	x, y := a.Fitted(w, d), b.Fitted(w, d)
	if (x.Water == nil) != (y.Water == nil) || x.Water != nil && *x.Water != *y.Water {
		return false
	}
	return slices.EqualFunc(x.Heights, y.Heights, slices.Equal[[]int])
}

// Rect is the cells something stands on: from its north-west one, w by d.
type Rect struct{ X, Z, W, D int }

// Ground is land as it is walked on: with the ground under each building
// made level.
type Ground struct {
	w, d  int
	cell  float64 // metres
	h     []int
	water *int
}

// New is the ground of an area of w by d cells of so many metres. Under
// each of level the land is made as high as it is there on average, and
// those that touch stand on one level.
func New(l *Land, w, d int, cell float64, level []Rect) *Ground {
	fit := l.Fitted(w, d)
	g := &Ground{w: w, d: d, cell: cell, h: make([]int, 0, (w+1)*(d+1)), water: fit.Water}
	for _, row := range fit.Heights {
		g.h = append(g.h, row...)
	}
	if l != nil {
		g.level(level)
	}
	return g
}

func (g *Ground) level(rects []Rect) {
	// which corners go together: 0 for none
	group := make([]int, len(g.h))
	var of [][]int
	for _, r := range rects {
		mine := len(of) + 1
		var corners []int
		for z := max(0, r.Z); z <= min(g.d, r.Z+r.D); z++ {
			for x := max(0, r.X); x <= min(g.w, r.X+r.W); x++ {
				i := z*(g.w+1) + x
				if was := group[i]; was == mine {
					continue
				} else if was != 0 {
					// it touches another, which joins this
					for _, j := range of[was-1] {
						group[j] = mine
					}
					corners = append(corners, of[was-1]...)
					of[was-1] = nil
					continue
				}
				group[i] = mine
				corners = append(corners, i)
			}
		}
		of = append(of, corners)
	}
	for _, corners := range of {
		if len(corners) == 0 {
			continue
		}
		sum, n := 0, len(corners)
		for _, i := range corners {
			sum += g.h[i]
		}
		mean := int(math.Floor(float64(2*sum+n) / float64(2*n)))
		for _, i := range corners {
			g.h[i] = mean
		}
	}
}

// Corner is how high a corner of the cells is, in tenths of a metre.
func (g *Ground) Corner(x, z int) int {
	return g.h[min(g.d, max(0, z))*(g.w+1)+min(g.w, max(0, x))]
}

// slope is the height at a point in metres, with how much higher the land is
// over the length of a cell to the east and to the south, in tenths of a
// metre. A cell is two triangles, parted from its north-west corner to its
// south-east one.
func (g *Ground) slope(x, z float64) (h float64, east, south int) {
	fx := min(float64(g.w), max(0, x/g.cell))
	fz := min(float64(g.d), max(0, z/g.cell))
	i := min(g.w-1, int(math.Floor(fx)))
	j := min(g.d-1, int(math.Floor(fz)))
	fx -= float64(i)
	fz -= float64(j)
	nw, se := g.Corner(i, j), g.Corner(i+1, j+1)
	if fx >= fz {
		ne := g.Corner(i+1, j)
		east, south = ne-nw, se-ne
	} else {
		sw := g.Corner(i, j+1)
		east, south = se-sw, sw-nw
	}
	return (float64(nw) + float64(float64(east)*fx) + float64(float64(south)*fz)) / 10, east, south
}

// At is how high the ground is at a point, in metres.
func (g *Ground) At(x, z float64) float64 {
	h, _, _ := g.slope(x, z)
	return h
}

// Walk says whether somebody can be on the ground at a point: it is not too
// steep, and not too deep under water.
func (g *Ground) Walk(x, z float64) bool {
	h, east, south := g.slope(x, z)
	most := Steep * 10 * g.cell
	if float64(east*east+south*south) > most*most {
		return false
	}
	return g.water == nil || h*10 >= float64(*g.water-Wade)
}

// Point is a place in an area, in metres.
type Point struct{ X, Z float64 }

// Apart are those of the points, by their place in the list, that nobody can
// walk to over the land from where most of them are. It knows the land
// alone: what stands in the way is not in it.
func (g *Ground) Apart(points []Point) []int {
	cols, rows := int(math.Ceil(float64(g.w)*g.cell)), int(math.Ceil(float64(g.d)*g.cell))
	part := make([]int, cols*rows) // 0 not yet looked at, -1 not walked
	cellOf := func(p Point) int {
		c := min(cols-1, max(0, int(math.Floor(p.X))))
		r := min(rows-1, max(0, int(math.Floor(p.Z))))
		return r*cols + c
	}
	can := func(i int) bool {
		if part[i] == 0 && !g.Walk(float64(i%cols)+0.5, float64(i/cols)+0.5) {
			part[i] = -1
		}
		return part[i] != -1
	}
	count := []int{0} // of the points in each part
	for _, p := range points {
		start := cellOf(p)
		if !can(start) {
			continue
		}
		if part[start] == 0 {
			count = append(count, 0)
			n := len(count) - 1
			part[start] = n
			for next := []int{start}; len(next) > 0; {
				i := next[len(next)-1]
				next = next[:len(next)-1]
				c, r := i%cols, i/cols
				for _, to := range [][2]int{{c + 1, r}, {c - 1, r}, {c, r + 1}, {c, r - 1}} {
					if to[0] < 0 || to[1] < 0 || to[0] >= cols || to[1] >= rows {
						continue
					}
					if j := to[1]*cols + to[0]; can(j) && part[j] == 0 {
						part[j] = n
						next = append(next, j)
					}
				}
			}
		}
		count[part[start]]++
	}
	most := 0
	for n, c := range count {
		if c > count[most] {
			most = n
		}
	}
	out := []int{}
	for i, p := range points {
		if n := part[cellOf(p)]; n < 1 || n != most {
			out = append(out, i)
		}
	}
	return out
}
