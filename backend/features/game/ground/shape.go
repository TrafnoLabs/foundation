package ground

import (
	"fmt"
	"math"
	"slices"
)

// The tools land is shaped with.
const (
	Raise  = "raise"
	Lower  = "lower"
	Smooth = "smooth"
	Level  = "level" // as high as where the stroke began
)

// Tools are all of them.
var Tools = []string{Raise, Lower, Smooth, Level}

// mostDabs bounds a stroke.
const mostDabs = 500

// Stroke is one drag of a tool over the land.
type Stroke struct {
	Tool string `json:"tool"`
	// At is where it went, in cells from the area's north-west corner, a dab
	// of the tool at each.
	At [][2]float64 `json:"at"`
	// Reach is how far from there it works, in cells.
	Reach float64 `json:"reach"`
	// By is how much each dab does: metres up or down in the middle of it,
	// or for smooth and level the share of the way, up to 1.
	By float64 `json:"by"`
}

// Check says what is wrong with a stroke, or "".
func (s Stroke) Check() string {
	switch {
	case !slices.Contains(Tools, s.Tool):
		return "a stroke raises, lowers, smooths or levels the land"
	case len(s.At) < 1 || len(s.At) > mostDabs:
		return fmt.Sprintf("a stroke goes over 1 to %d points", mostDabs)
	case !(s.Reach >= 0.5) || s.Reach > 32:
		return "a stroke reaches half a cell to 32 cells"
	case !(s.By > 0) || s.By > 50 || s.By > 1 && (s.Tool == Smooth || s.Tool == Level):
		return "a dab raises or lowers by up to 50 metres, and smooths or levels by a share of up to 1"
	}
	for _, p := range s.At {
		if !(p[0] >= -32 && p[0] <= 96 && p[1] >= -32 && p[1] <= 96) {
			return "a stroke stays on the area"
		}
	}
	return ""
}

func round(v float64) int { return int(math.Floor(v + 0.5)) }

// Shape does a stroke to land, which has a height for each corner (Fitted).
func (l *Land) Shape(s Stroke) {
	d, w := len(l.Heights), len(l.Heights[0])
	corner := func(v float64, most int) int { return min(most-1, max(0, round(v))) }
	to := l.Heights[corner(s.At[0][1], d)][corner(s.At[0][0], w)]
	for _, at := range s.At {
		was := make([][]int, d)
		if s.Tool == Smooth {
			for z := range was {
				was[z] = slices.Clone(l.Heights[z])
			}
		}
		for z := max(0, int(math.Ceil(at[1]-s.Reach))); z < d && float64(z) <= at[1]+s.Reach; z++ {
			for x := max(0, int(math.Ceil(at[0]-s.Reach))); x < w && float64(x) <= at[0]+s.Reach; x++ {
				dx, dz := float64(x)-at[0], float64(z)-at[1]
				far := (float64(dx*dx) + float64(dz*dz)) / float64(s.Reach*s.Reach)
				if far >= 1 {
					continue
				}
				much := (1 - far) * (1 - far) // 1 in the middle, 0 at the edge
				h := l.Heights[z][x]
				switch s.Tool {
				case Raise:
					h += round(float64(s.By*10) * much)
				case Lower:
					h -= round(float64(s.By*10) * much)
				case Smooth:
					sum, n := 0, 0
					for j := max(0, z-1); j <= min(d-1, z+1); j++ {
						for i := max(0, x-1); i <= min(w-1, x+1); i++ {
							sum += was[j][i]
							n++
						}
					}
					h += round(float64((float64(sum)/float64(n)-float64(h))*s.By) * much)
				case Level:
					h += round(float64(float64(to-h)*s.By) * min(1, 2*much))
				}
				l.Heights[z][x] = min(Most, max(-Most, h))
			}
		}
	}
}

// Changed are the corners at which land is another height than it was, as
// east, south and height; both have a height for each corner.
func (l *Land) Changed(was *Land) [][3]int {
	out := [][3]int{}
	for z, row := range l.Heights {
		for x, h := range row {
			if was.Heights[z][x] != h {
				out = append(out, [3]int{x, z, h})
			}
		}
	}
	return out
}
