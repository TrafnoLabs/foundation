package worldmap

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestRiversRunDown(t *testing.T) {
	rivers := 0
	for seed := range uint32(200) {
		shape := Shapes[seed%4]
		w := Fold([]Edit{{Kind: EditDraw, Shape: shape, Seed: seed}})
		for _, r := range w.rivers {
			rivers++
			for i := 1; i < len(r); i++ {
				if w.height[r[i]] > w.height[r[i-1]] {
					t.Fatalf("%s %d: a river climbs from %g to %g", shape, seed, w.height[r[i-1]], w.height[r[i]])
				}
			}
			// On from its end, which may be where it joins another
			c, steps := r[len(r)-1], 0
			for w.height[c] > 0 && !w.lake[c] {
				if c = int(w.down[c]); c < 0 || steps > cells {
					t.Fatalf("%s %d: a river comes to nothing", shape, seed)
				}
				steps++
			}
		}
	}
	if rivers < 1000 {
		t.Errorf("only %d rivers on 200 maps", rivers)
	}
}

func TestSameSeedSameMap(t *testing.T) {
	draw := func(seed uint32) string {
		return Fold([]Edit{{Kind: EditDraw, Shape: ShapeIsland, Seed: seed}}).SVG(Print{})
	}
	if draw(7) != draw(7) {
		t.Error("the same seed drew two maps")
	}
	if draw(7) == draw(8) {
		t.Error("two seeds drew one map")
	}
}

func ten() []Bearing {
	return []Bearing{
		{Key: "1", Of: "keep", From: "harbour", Way: "n", Days: 2, By: Horse},
		{Key: "2", Of: "mill", From: "harbour", Way: "e", Days: 1, By: Foot},
		{Key: "3", Of: "abbey", From: "keep", Way: "e", Km: 60},
		{Key: "4", Of: "island", From: "harbour", Way: "s", Days: 1, By: Ship},
		{Key: "5", Of: "chapel", From: "harbour", Near: true},
		{Key: "6", Of: "mine", From: "keep", Way: "nw", Days: 1.5, By: Foot},
		{Key: "7", Of: "ferry", From: "mill", Way: "ne"},
		{Key: "8", Of: "inn", From: "keep", Way: "s"},
		{Key: "9", Of: "inn", From: "harbour", Way: "n", Days: 1, By: Horse},
		{Key: "10", Of: "abbey", From: "mill", Way: "n"},
	}
}

func sites() []Site {
	return []Site{{ID: "harbour", Want: WantCoast}, {ID: "keep", Want: WantHills}, {ID: "mill", Want: WantRiver}, {ID: "abbey", Want: WantLand}, {ID: "island", Want: WantIsland},
		{ID: "chapel", Want: WantLand}, {ID: "mine", Want: WantHills}, {ID: "ferry", Want: WantRiver}, {ID: "inn", Want: WantLand}}
}

func TestMapKeepsToTheBook(t *testing.T) {
	speeds := Speeds{30, 50, 150}
	missed := 0
	for seed := uint32(1); seed <= 8; seed++ {
		for _, shape := range []string{ShapeIsland, ShapeCoast} {
			edits := Draw(Drawing{Shape: shape, Seed: seed, Speeds: speeds, Sites: sites(), Bearings: append(ten(), Bearing{Key: "11", Of: "harbour", From: "keep", Way: "n"})})
			for _, e := range edits {
				if why := e.Check(); why != "" {
					t.Fatal(why)
				}
			}
			w := Fold(edits)
			for _, b := range ten() {
				if m, on := w.Measure(b); !on || !m.Holds {
					missed++
					t.Logf("%s %d: %s is not kept to: %.0f km, %+v days %.1f off %v", shape, seed, b.Key, m.Is, b, m.Trip.Days, m.Off)
				}
			}
			if h := w.height[w.Places["harbour"].cell()]; h <= 0 {
				t.Errorf("%s %d: the harbour is in the sea", shape, seed)
			}
			if os.Getenv("MAPS") != "" {
				var names []Named
				for _, s := range sites() {
					names = append(names, Named{ID: s.ID, Title: strings.ToUpper(s.ID[:1]) + s.ID[1:]})
				}
				w.Style = Styles[int(seed)%3]
				_ = os.WriteFile(fmt.Sprintf("%s/%s-%d.svg", os.Getenv("MAPS"), shape, seed), []byte(w.SVG(Print{Title: "The Tideborn Shore", Places: names})), 0o644)
			}
		}
	}
	if missed > 0 {
		t.Errorf("%d of 160 bearings are not kept to", missed)
	}
}

func TestClashes(t *testing.T) {
	s := Speeds{30, 50, 150}
	is := func(list []Bearing, want ...string) {
		t.Helper()
		got := Clashes(list, s)
		var all []string
		for _, c := range got {
			all = append(all, c.Key+" with "+strings.Join(c.With, " "))
		}
		if !slices.Equal(all, want) {
			t.Errorf("clashes are %q, not %q", all, want)
		}
	}
	is(ten())
	is(append(ten(), Bearing{Key: "11", Of: "harbour", From: "keep", Way: "n"}), "11 with 1")
	is(append(ten(), Bearing{Key: "11", Of: "harbour", From: "keep", Days: 9, By: Horse}), "11 with 1")
	is([]Bearing{{Key: "a", Of: "b", From: "a", Way: "n"}, {Key: "b", Of: "c", From: "b", Way: "n"}, {Key: "c", Of: "a", From: "c", Way: "n"}}, "c with a b")
	is([]Bearing{{Key: "a", Of: "b", From: "a", Way: "n"}, {Key: "b", Of: "b", From: "a", Way: "e"}}) // it lies north-east
	is([]Bearing{{Key: "a", Of: "b", From: "a", Near: true}, {Key: "b", Of: "c", From: "b", Near: true}, {Key: "c", Of: "c", From: "a", Days: 9, By: Horse}}, "c with a b")
	is([]Bearing{{Key: "c", Of: "c", From: "a", Days: 9, By: Horse}, {Key: "a", Of: "b", From: "a", Near: true}, {Key: "b", Of: "c", From: "b", Near: true}}, "b with c a")
}

func TestTravel(t *testing.T) {
	a, b := Point{0.2, 0.4}, Point{0.7, 0.4}
	w := Fold([]Edit{{Kind: EditSet, Width: 600}, {Kind: EditPlace, Of: []string{"a"}, At: &a}, {Kind: EditPlace, Of: []string{"b"}, At: &b}})
	trip := w.Travel(a, b, Foot)
	if trip.Days < 11 || trip.Days > 14 { // 300 km and what a road winds, at 30 a day
		t.Errorf("on foot it takes %.1f days", trip.Days)
	}
	if by := w.Travel(a, b, Ship); by.Can() {
		t.Error("a ship crosses dry land")
	}
	if m, _ := w.Measure(Bearing{Of: "b", From: "a", Days: 3, By: Foot}); m.Holds {
		t.Error("three days hold where the map has thirteen")
	}
	road := Edit{Kind: EditLine, Line: LineRoad, Points: []Point{a, b}}
	if with := w.with(road).Travel(a, b, Foot); with.Days >= trip.Days {
		t.Errorf("a road makes it %.1f days from %.1f", with.Days, trip.Days)
	}
	// A strait has to be sailed
	cut := Edit{Kind: EditBrush, Brush: BrushSea, Radius: 0.05, Points: []Point{{0.45, 0}, {0.45, Tall}}}
	over := w.with(cut)
	if by := over.Travel(a, b, Horse); by.Can() {
		t.Error("a horse crosses the sea")
	}
	if by := over.Travel(Point{0.4, 0.4}, Point{0.5, 0.4}, Ship); !by.Can() {
		t.Error("no ship crosses the strait")
	}
}

func (w *World) with(e Edit) *World {
	a, b := w.Places["a"], w.Places["b"]
	return Fold([]Edit{{Kind: EditSet, Width: w.Width}, {Kind: EditPlace, Of: []string{"a"}, At: &a}, {Kind: EditPlace, Of: []string{"b"}, At: &b}, e})
}

func TestKeepAPartAndDrawTheRest(t *testing.T) {
	keep := Circle{At: Point{0.5, 0.35}, Radius: 0.15}
	first := Edit{Kind: EditDraw, Shape: ShapeCoast, Seed: 3}
	road := Edit{ID: "in", Kind: EditLine, Line: LineRoad, Points: []Point{{0.45, 0.35}, {0.55, 0.35}}}
	away := Edit{ID: "out", Kind: EditLine, Line: LineRoad, Points: []Point{{0.1, 0.1}, {0.55, 0.35}}}
	before := Fold([]Edit{first, road, away})
	after := Fold([]Edit{first, road, away, {Kind: EditDraw, Shape: ShapeCoast, Seed: 4, Keep: []Circle{keep}}})
	same, changed := 0, 0
	for c := range cells {
		switch inside := at(c).far(keep.At) <= keep.Radius; {
		case inside && (before.height[c] > 0) != (after.height[c] > 0):
			t.Fatal("the part kept is not as it was")
		case inside:
			same++
		case before.height[c] != after.height[c]:
			changed++
		}
	}
	if same == 0 || changed < cells/2 {
		t.Errorf("%d kept, %d drawn again", same, changed)
	}
	if len(after.Lines) != 1 || after.Lines[0].ID != "in" {
		t.Errorf("the lines left are %v", after.Lines)
	}
}

func TestRiverByHand(t *testing.T) {
	from, to := Point{0.5, 0.35}, Point{0.95, 0.35}
	edits := []Edit{{Kind: EditBrush, Brush: BrushHills, Radius: 0.1, Points: []Point{{0.7, 0.35}}},
		{Kind: EditBrush, Brush: BrushSea, Radius: 0.08, Points: []Point{{1, 0}, {1, Tall}}}}
	if n := len(Fold(edits).rivers); n != 0 {
		t.Fatalf("%d rivers on a flat map", n)
	}
	w := Fold(append(edits, Edit{ID: "r", Kind: EditLine, Line: LineRiver, Points: []Point{from, to}}))
	found := false
	for _, r := range w.rivers {
		found = found || r[0] == from.cell()
	}
	if !found {
		t.Error("the river drawn by hand does not rise where it was begun")
	}
}

func TestReadersMapGivesNothingAway(t *testing.T) {
	a, b := Point{0.3, 0.3}, Point{0.6, 0.4}
	w := Fold([]Edit{{Kind: EditDraw, Shape: ShapeInland, Seed: 5, Places: map[string]Point{"a": a, "b": b}},
		{ID: "road", Kind: EditLine, Line: LineRoad, Name: "Smugglers' Way", Points: []Point{a, b}},
		{ID: "region", Kind: EditRegion, Name: "The Drowned Lands", At: &a}, {Kind: EditReader, Of: []string{"a"}, On: true}})
	svg := w.SVG(Print{Title: "A map", Places: []Named{{ID: "a", Title: "Tolland"}}, Reader: true})
	for _, secret := range []string{"Smuggler", "DROWNED", "Drowned"} {
		if strings.Contains(svg, secret) {
			t.Errorf("the reader's map has %q", secret)
		}
	}
	if !strings.Contains(svg, "Tolland") {
		t.Error("the place picked is not there")
	}
	if all := w.SVG(Print{Places: []Named{{ID: "a", Title: "A&<b>"}}}); !strings.Contains(all, "DROWNED LANDS") || !strings.Contains(all, "Smugglers&#39; Way") || strings.Contains(all, "<b>") {
		t.Error("the author's map lacks a name, or a title is not text")
	}
}

func TestEditsAreChecked(t *testing.T) {
	p := Point{0.5, 0.5}
	off := Point{0.5, 0.9}
	for _, e := range []Edit{{Kind: "paint"}, {Kind: EditDraw, Shape: "round"}, {Kind: EditBrush, Brush: BrushSea, Points: []Point{off}, Radius: 0.1}, {Kind: EditBrush, Brush: BrushSea, Points: []Point{p}},
		{Kind: EditLine, Line: LineRoad, Points: []Point{p}}, {Kind: EditRegion, At: &p}, {Kind: EditPlace, Of: []string{"a"}}, {Kind: EditRemove}, {Kind: EditSet, Style: "neon"}, {Kind: EditSet, Foot: -2},
		{Kind: EditBearing, Bearing: &Bearing{Of: "a", From: "a", Way: "n"}}, {Kind: EditBearing, Bearing: &Bearing{Of: "a", From: "b"}}} {
		if e.Check() == "" {
			t.Errorf("%+v is let through", e)
		}
	}
}

func BenchmarkFold(b *testing.B) {
	for b.Loop() {
		Fold([]Edit{{Kind: EditDraw, Shape: ShapeCoast, Seed: 3}}).SVG(Print{})
	}
}

func BenchmarkDraw(b *testing.B) {
	for b.Loop() {
		Draw(Drawing{Shape: ShapeCoast, Seed: 3, Speeds: Speeds{30, 50, 150}, Sites: sites(), Bearings: ten()})
	}
}
