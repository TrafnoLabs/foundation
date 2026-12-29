package worldmap

import (
	"encoding/base64"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the engine's fixture again")

// fixture is what the engine's own finding of ways is held to
// (frontend/engine/src/story/WorldMap.test.ts).
const fixture = "../../../../frontend/engine/src/story/testdata/map.json"

func TestSheet(t *testing.T) {
	a, b, c := Point{0.3, 0.3}, Point{0.6, 0.4}, Point{0.45, 0.6}
	w := Fold([]Edit{{Kind: EditDraw, Shape: ShapeInland, Seed: 5, Width: 500, Places: map[string]Point{"a": a, "b": b, "c": c}},
		{ID: "road", Kind: EditLine, Line: LineRoad, Name: "Smugglers' Way", Points: []Point{a, b}},
		{ID: "old", Kind: EditLine, Line: LineRoad, Name: "The old road", Points: []Point{b, c}},
		{ID: "region", Kind: EditRegion, Name: "The Drowned Lands", At: &a}, {Kind: EditReader, Of: []string{"old"}, On: true}})
	s := w.Sheet()
	raw, err := json.Marshal(s)
	if err != nil || len(raw) > 60_000 {
		t.Fatalf("%d bytes, %v", len(raw), err)
	}
	for _, secret := range []string{"Smuggler", "Drowned"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("a game gets %q", secret)
		}
	}
	if !strings.Contains(string(raw), "The old road") {
		t.Error("the road readers see is not there")
	}
	if land, err := base64.StdEncoding.DecodeString(s.Land); err != nil || len(land) != SheetW*SheetH {
		t.Errorf("the land is %d bytes, %v", len(land), err)
	}

	// As a reader's map has them, without the hidden road
	open := Fold([]Edit{{Kind: EditDraw, Shape: ShapeInland, Seed: 5, Width: 500, Places: map[string]Point{"a": a, "b": b, "c": c}},
		{ID: "old", Kind: EditLine, Line: LineRoad, Points: []Point{b, c}}})
	type way struct {
		From, To Point
		By       string
		Days     float64
	}
	var ways []way
	for _, p := range [][2]Point{{a, b}, {b, c}, {a, c}} {
		for _, by := range []string{Foot, Horse} {
			ways = append(ways, way{p[0], p[1], by, open.Travel(p[0], p[1], by).Days})
		}
	}
	out, _ := json.Marshal(map[string]any{"map": s, "ways": ways})
	if *update {
		if err := os.MkdirAll(filepath.Dir(fixture), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fixture, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if was, err := os.ReadFile(fixture); err != nil || strings.TrimSpace(string(was)) != string(out) {
		t.Errorf("the engine's fixture is another (%v): go test ./features/manuscript/worldmap -run TestSheet -update, then yarn test in frontend/engine", err)
	}
}
