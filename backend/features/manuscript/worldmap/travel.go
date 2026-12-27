package worldmap

import (
	"container/heap"
	"fmt"
	"math"
	"slices"
)

// Trip is a journey from one place to another.
type Trip struct {
	By   string  `json:"by"`
	Km   float64 `json:"km"`   // along the way taken; 0 when there is none
	Days float64 `json:"days"` // travelled, not counting halts
	Path []Point `json:"path"`
}

// Can says whether there is such a way at all.
func (t Trip) Can() bool { return t.Km > 0 }

// Journeys are found on a grid half as fine as the land's.
const (
	tw, th = W / 2, H / 2
	troads = 1 // a cell with a road
	twater = 2 // one of water
	triver = 4 // one with a river a boat can use
)

// ground is what the cells of the coarser grid are like to cross.
func (w *World) ground() (kind []int, slow []float64) {
	kind, slow = make([]int, tw*th), make([]float64, tw*th)
	for y := range th {
		for x := range tw {
			wet, high, wood := 0, 0.0, 0.0
			for _, c := range []int{2*y*W + 2*x, 2*y*W + 2*x + 1, (2*y+1)*W + 2*x, (2*y+1)*W + 2*x + 1} {
				if w.height[c] <= 0 || w.lake[c] {
					wet++
				}
				high = max(high, w.height[c])
				wood = max(wood, w.trees[c])
				if w.flow[c] > 4*riverFlow {
					kind[y*tw+x] |= triver
				}
			}
			t := y*tw + x
			if wet >= 3 && w.Shape != ShapePicture {
				kind[t] |= twater
			}
			slow[t] = winding + 2.2*max(0, high-0.32)
			if wood > 0.6 {
				slow[t] += 0.15
			}
		}
	}
	for _, l := range w.Lines {
		for _, p := range along(l.Points, 0.4/tw) {
			t := coarse(p)
			switch l.Line {
			case LineRoad:
				kind[t] = kind[t]&^twater | troads // over a bridge, a causeway or a ferry
			case LineRiver:
				kind[t] |= triver
			}
		}
	}
	return kind, slow
}

func coarse(p Point) int {
	return min(th-1, max(0, int(p[1]*tw)))*tw + min(tw-1, max(0, int(p[0]*tw)))
}

func fine(t int) Point { return Point{(float64(t%tw) + 0.5) / tw, (float64(t/tw) + 0.5) / tw} }

// spread is how far every cell is from one, going one way, and the cell each
// is come to from.
type spread struct {
	far  []float64 // in cells, with what makes them slow
	came []int
}

// quay is how many cells of land or water a journey may begin or end with
// that it could not cross: a place by the water may lie in a cell of water,
// and a harbour in one of land.
const quay = 2

func near(c, about int) bool {
	return max(abs(c%tw-about%tw), abs(c/tw-about/tw)) <= quay
}

func (w *World) spread(start int, by string) spread {
	w.travelled.Lock()
	defer w.travelled.Unlock()
	key := fmt.Sprint(start, by)
	if s, is := w.travelled.by[key]; is {
		return s
	}
	if w.travelled.kind == nil {
		w.travelled.kind, w.travelled.slow = w.ground()
		w.travelled.by = map[string]spread{}
	}
	kind, slow := w.travelled.kind, w.travelled.slow
	cost := func(c int) float64 { // for a step over it; 0 when it cannot be crossed
		switch {
		case by == Ship && w.Shape == ShapePicture:
			return winding
		case by == Ship && kind[c]&twater != 0:
			return 1.05
		case by == Ship && kind[c]&triver != 0:
			return 1.4
		case by == Ship:
			return 0
		case kind[c]&troads != 0:
			return 1
		case kind[c]&twater != 0:
			return 0
		}
		return slow[c]
	}
	out := spread{far: make([]float64, tw*th), came: make([]int, tw*th)}
	for i := range out.far {
		out.far[i], out.came[i] = math.Inf(1), -1
	}
	var open spills
	out.far[start] = 0
	heap.Push(&open, spill{cell: start})
	for n := 1; open.Len() > 0; {
		s := heap.Pop(&open).(spill)
		if s.h > out.far[s.cell] {
			continue
		}
		beside(s.cell, func(c int, step float64) {
			k := cost(c)
			if k == 0 {
				if !near(c, start) {
					return
				}
				k = winding
			}
			if d := out.far[s.cell] + k*step; d < out.far[c] {
				out.far[c], out.came[c] = d, s.cell
				n++
				heap.Push(&open, spill{cell: c, h: d, n: n})
			}
		})
	}
	w.travelled.by[key] = out
	return out
}

// beside are the cells of the coarser grid about one.
func beside(c int, yield func(n int, step float64)) {
	x, y := c%tw, c/tw
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if nx, ny := x+dx, y+dy; (dx != 0 || dy != 0) && nx >= 0 && ny >= 0 && nx < tw && ny < th {
				yield(ny*tw+nx, math.Hypot(float64(dx), float64(dy)))
			}
		}
	}
}

// Travel is the shortest way between two points of the map on foot, on
// horseback or by ship.
func (w *World) Travel(from, to Point, by string) Trip {
	t := Trip{By: by, Path: []Point{}}
	start, end := coarse(from), coarse(to)
	s := w.spread(start, by)
	last, far := end, s.far[end]
	if math.IsInf(far, 1) { // from the nearest cell it does come to
		for c := range s.far {
			if near(c, end) {
				if d := s.far[c] + winding*math.Hypot(float64(c%tw-end%tw), float64(c/tw-end/tw)); d < far {
					last, far = c, d
				}
			}
		}
	}
	if math.IsInf(far, 1) {
		return t
	}
	t.Path = append(t.Path, to.round())
	for c := last; c != start && c >= 0; c = s.came[c] {
		if c != end {
			t.Path = append(t.Path, fine(c).round())
		}
	}
	t.Path = append(t.Path, from.round())
	slices.Reverse(t.Path)
	// Steps in eight directions make a way about 4 in a hundred too long,
	// and one inside a cell none at all
	t.Km = max(far/tw*0.96, from.far(to), 1e-6) * w.Width
	t.Days = t.Km / w.Speeds.of(by)
	return t
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// Measured is a bearing beside what the map has.
type Measured struct {
	Bearing
	Holds bool
	Off   bool    // the direction is another
	Trip  Trip    // how the map has the journey, when the bearing says how long
	Is    float64 // km between them in a straight line
	Time  bool    // the journey takes another time than it says
}

// A journey the map has as this much shorter or longer than it is said to
// be is another journey.
const (
	muchLess = 0.55
	muchMore = 1.8
)

// Measure holds a bearing to the map; false when one of its places is not on
// it.
func (w *World) Measure(b Bearing) (Measured, bool) {
	from, has := w.Places[b.From]
	of, is := w.Places[b.Of]
	m := Measured{Bearing: b, Holds: true}
	if !has || !is {
		return m, false
	}
	m.Is = from.far(of) * w.Width
	if b.Way != "" && b.off(from, of) > slack {
		m.Holds, m.Off = false, true
	}
	if b.Near && m.Is > max(nearKm, 0.08*w.Width) {
		m.Holds = false
	}
	fits := func(said, is float64) bool { return is >= said*muchLess && is <= said*muchMore }
	switch {
	case b.Km > 0:
		m.Holds = m.Holds && fits(b.Km, m.Is)
	case b.Days > 0:
		ways := []string{b.By}
		if b.By == "" {
			ways = []string{Horse, Foot, Ship} // whichever it may have been
		}
		best := math.Inf(1)
		for _, by := range ways {
			t := w.Travel(from, of, by)
			if off := math.Abs(math.Log(t.Days / b.Days)); t.Can() && off < best {
				best, m.Trip = off, t
			}
		}
		if m.Trip.By == "" {
			m.Trip = Trip{By: ways[0], Path: []Point{}} // no way there
		}
		m.Time = !m.Trip.Can() || !fits(b.Days, m.Trip.Days)
		m.Holds = m.Holds && !m.Time
	}
	return m, true
}
