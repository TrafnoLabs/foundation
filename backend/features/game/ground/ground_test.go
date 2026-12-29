package ground

import (
	"encoding/json"
	"flag"
	"math"
	"math/rand"
	"os"
	"reflect"
	"testing"
)

var update = flag.Bool("update", false, "write testdata/ground.json anew")

// shared is what this package and the browser's Land.ts must both get.
type shared struct {
	Land    *Land        `json:"land"`
	Width   int          `json:"width"`
	Depth   int          `json:"depth"`
	Cell    float64      `json:"cell"`
	Level   [][4]int     `json:"level"`
	Corners []int        `json:"corners"` // the ground's, with the buildings on it
	Points  [][2]float64 `json:"points"`
	High    []float64    `json:"high"`
	Walk    []bool       `json:"walk"`
	Apart   []int        `json:"apart"`
	Strokes []struct {
		Stroke
		Changed [][3]int `json:"changed"`
	} `json:"strokes"`
}

// sums works out all but what is given.
func (s shared) sums() shared {
	var level []Rect
	for _, r := range s.Level {
		level = append(level, Rect{r[0], r[1], r[2], r[3]})
	}
	g := New(s.Land, s.Width, s.Depth, s.Cell, level)
	s.Corners, s.High, s.Walk = g.h, nil, nil
	var points []Point
	for _, p := range s.Points {
		s.High = append(s.High, g.At(p[0], p[1]))
		s.Walk = append(s.Walk, g.Walk(p[0], p[1]))
		points = append(points, Point{p[0], p[1]})
	}
	s.Apart = g.Apart(points)
	now := s.Land.Fitted(s.Width, s.Depth)
	strokes := s.Strokes
	s.Strokes = nil
	for _, k := range strokes {
		was := now.Fitted(s.Width, s.Depth)
		now.Shape(k.Stroke)
		k.Changed = now.Changed(was)
		s.Strokes = append(s.Strokes, k)
	}
	return s
}

func hilly() shared {
	r := rand.New(rand.NewSource(7))
	s := shared{Width: 12, Depth: 9, Cell: 10, Level: [][4]int{{1, 1, 2, 2}, {3, 2, 3, 3}, {9, 6, 2, 3}}}
	s.Land = Begin(func(x, z float64) float64 { return 0.35*x - 0.2*z + 0.02 }, 11, 9, 10, 2, 41) // a column short of the area
	for z := 0; z <= 9; z++ {
		s.Land.Heights[z][7] += 90 // a wall across it
	}
	for range 60 {
		s.Points = append(s.Points, [2]float64{math.Round(r.Float64()*1200) / 10, math.Round(r.Float64()*900) / 10})
	}
	s.Points = append(s.Points, [2]float64{120, 90}, [2]float64{0, 0}, [2]float64{-4, 200})
	for i, tool := range []string{Raise, Lower, Smooth, Level, Smooth, Raise} {
		k := Stroke{Tool: tool, Reach: 1.5 + float64(i)*0.7, By: 1}
		if tool == Smooth {
			k.By = 0.6
		}
		for range 5 {
			k.At = append(k.At, [2]float64{math.Round(r.Float64()*120) / 10, math.Round(r.Float64()*90) / 10})
		}
		s.Strokes = append(s.Strokes, struct {
			Stroke
			Changed [][3]int `json:"changed"`
		}{Stroke: k})
	}
	return s
}

func TestSharedWithTheBrowser(t *testing.T) {
	const file = "testdata/ground.json"
	if *update {
		raw, _ := json.Marshal(hilly().sums())
		if err := os.WriteFile(file, append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var want shared
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if got := want.sums(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the sums are others than the file has: run go test -update and the engine's tests")
	}
	walked := 0
	for _, w := range want.Walk {
		if w {
			walked++
		}
	}
	if walked < 10 || walked == len(want.Walk) || len(want.Apart) == 0 {
		t.Fatalf("the file should hold both: %d of %d walked, %d apart", walked, len(want.Walk), len(want.Apart))
	}
}

func TestNoLandIsFlat(t *testing.T) {
	g := New(nil, 4, 4, 10, []Rect{{1, 1, 2, 2}})
	for _, p := range []Point{{0, 0}, {17, 33}, {40, 40}} {
		if g.At(p.X, p.Z) != 0 || !g.Walk(p.X, p.Z) {
			t.Fatalf("%v is not flat", p)
		}
	}
	if apart := g.Apart([]Point{{1, 1}, {39, 39}}); len(apart) != 0 {
		t.Fatalf("apart: %v", apart)
	}
}

func TestBegin(t *testing.T) {
	bay := func(x, z float64) float64 { return z*0.6 + x*x } // sea to the north
	a, b := Begin(bay, 16, 12, 10, Usual, 5), Begin(bay, 16, 12, 10, Usual, 5)
	if !Same(a, b, 16, 12) || a.Check() != "" {
		t.Fatalf("the same map and seed make other land, or it is wrong: %s", a.Check())
	}
	if Same(a, Begin(bay, 16, 12, 10, Usual, 6), 16, 12) {
		t.Fatal("another seed makes the same hills")
	}
	if a.Water == nil || *a.Water != 0 || a.Heights[0][8] >= 0 || a.Heights[12][8] <= 0 {
		t.Fatalf("the sea is not north: %d, %d", a.Heights[0][8], a.Heights[12][8])
	}
	g := New(a, 16, 12, 10, nil)
	for x := 0.5; x < 160; x += 3 {
		for z := 90.0; z < 120; z += 3 {
			if !g.Walk(x, z) {
				t.Fatalf("%g, %g inland is too steep", x, z)
			}
		}
	}
	// A plain far inland has no water and begins near nothing
	p := Begin(func(_, _ float64) float64 { return 0.3 }, 8, 8, 10, Usual, 1)
	if p.Water != nil || p.Heights[3][3] < -40 || p.Heights[3][3] > 40 {
		t.Fatalf("plain: %v %d", p.Water, p.Heights[3][3])
	}
}

func TestChecks(t *testing.T) {
	for _, l := range []Land{{}, {Heights: [][]int{{0, 1}, {0}}}, {Heights: [][]int{{9000}}}} {
		if l.Check() == "" {
			t.Errorf("%v passes", l)
		}
	}
	for _, s := range []Stroke{{}, {Tool: Raise, Reach: 2, By: 1}, {Tool: Smooth, At: [][2]float64{{1, 1}}, Reach: 2, By: 3}, {Tool: Raise, At: [][2]float64{{math.NaN(), 1}}, Reach: 2, By: 1}} {
		if s.Check() == "" {
			t.Errorf("%v passes", s)
		}
	}
}
