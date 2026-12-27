// Package worldmap draws and measures the maps of a story's world (forge
// 81b-5): land made from a seed, with rivers that run down to the sea, the
// places of the books where their text says they are, what people change by
// hand, how long a journey takes, and the map as a picture for print.
//
// A map is kept as the edits made to it, in order (Edit), never as a
// picture: Fold gives the land they make, as heights with lines and places
// to scale, and SVG draws that. Everything here is worked out alike for the
// same edits, by whichever process does it.
package worldmap

import "math"

// The land is a grid of heights, W by H. Places on it are measured in map
// widths: x from 0 to 1, and y down from 0 to Tall.
const (
	W, H  = 192, 144
	cells = W * H
	Tall  = float64(H) / W
)

// Point is a place on a map, in map widths, y down.
type Point [2]float64

func (p Point) far(q Point) float64 { return math.Hypot(p[0]-q[0], p[1]-q[1]) }

func (p Point) round() Point {
	return Point{math.Round(p[0]*1e4) / 1e4, math.Round(p[1]*1e4) / 1e4}
}

// cell is the cell of the grid a point is in, the nearest one for a point
// outside it.
func (p Point) cell() int {
	x := min(W-1, max(0, int(p[0]*W)))
	y := min(H-1, max(0, int(p[1]*W)))
	return y*W + x
}

// at is the middle of a cell.
func at(c int) Point { return Point{(float64(c%W) + 0.5) / W, (float64(c/W) + 0.5) / W} }

// around are the eight cells about one, those that are on the grid.
func around(c int, yield func(n int, step float64)) {
	x, y := c%W, c/W
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if nx, ny := x+dx, y+dy; (dx != 0 || dy != 0) && nx >= 0 && nx < W && ny >= 0 && ny < H {
				step := 1.0
				if dx != 0 && dy != 0 {
					step = math.Sqrt2
				}
				yield(ny*W+nx, step)
			}
		}
	}
}

// along are the points of a line no more than step apart.
func along(line []Point, step float64) []Point {
	if len(line) < 2 {
		return line
	}
	out := []Point{line[0]}
	for i := 1; i < len(line); i++ {
		a, b := line[i-1], line[i]
		n := int(math.Ceil(a.far(b) / step))
		for k := 1; k <= n; k++ {
			t := float64(k) / float64(n)
			out = append(out, Point{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t})
		}
	}
	return out
}

func smooth(t float64) float64 {
	t = min(1, max(0, t))
	return t * t * (3 - 2*t)
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }
