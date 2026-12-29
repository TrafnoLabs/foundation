package game_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/ground"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// Land is shaped in strokes, taken back corner by corner, and tells of what
// it cuts off (forge 394g-2)
func TestAreaLand(t *testing.T) {
	st := newStack(t)
	id := st.ok("game.createArea", "", obj{"name": "Hill farm", "width": 20, "depth": 12}).Target
	st.ok("game.placePiece", id, obj{"id": "house", "piece": "farmhouse", "x": 2, "z": 2})
	st.ok("game.placePiece", id, obj{"id": "barn", "piece": "barn", "x": 6, "z": 2})
	res := st.ok("game.placeNpc", id, obj{"id": "tam", "name": "Tamsin", "x": 50, "z": 80})
	if a := st.area(id, res.Seq); a.Land != nil {
		t.Fatalf("an area nobody shaped has land %+v", a.Land)
	}
	// Flat ground is not a change to it
	st.ok("game.setLand", id, obj{"flat": true})
	if n := st.area(id, 0).Version; n != 4 {
		t.Errorf("making flat land flat made version %d", n)
	}
	res = st.ok("game.shapeLand", id, obj{"tool": "raise", "at": []any{[]any{15, 6}}, "reach": 4, "by": 12})
	a := st.area(id, res.Seq)
	if a.Land == nil || a.Land.Heights[6][15] != 120 || a.Land.Heights[6][2] != 0 {
		t.Fatalf("the hill is %+v", a.Land)
	}
	st.refused("game.shapeLand", id, obj{"tool": "raise", "at": []any{[]any{15, 6}}, "by": 500})
	st.refused("game.setLand", id, obj{"corners": []any{[]any{21, 0, 5}}})
	st.refused("game.setLand", id, obj{"land": obj{"heights": []any{[]any{1, 2}, []any{3}}}})

	// Buildings stand level, and a lake cuts one off
	set, _ := game.PieceSetOf("farmland")
	if cut := a.CutOff(set); len(cut) != 0 {
		t.Errorf("cut off by a hill nobody has to cross: %+v", cut)
	}
	var moat []any
	for x := 1; x <= 5; x++ {
		moat = append(moat, []any{x, 0, -30}, []any{x, 1, -30}, []any{x, 5, -30}, []any{x, 6, -30})
	}
	for z := 0; z <= 6; z++ {
		moat = append(moat, []any{0, z, -30}, []any{1, z, -30}, []any{5, z, -30})
	}
	st.ok("game.setLand", id, obj{"corners": moat, "water": -5})
	st.ok("game.movePiece", id, obj{"id": "barn", "x": 8})
	var tool *tools.Tool
	for _, x := range tools.Tools.All(st.reg) {
		if x.ID == "game.describeArea" {
			tool = &x
		}
	}
	res = st.ok("game.setArea", id, obj{"name": "Moated farm"})
	a = st.area(id, res.Seq)
	out, err := tool.Run(tools.Call{ServiceArgs: userArgs(1), Name: tool.ID, Args: json.RawMessage(`{"area":"` + id + `"}`)})
	if err != nil {
		t.Fatal(err)
	}
	said, _ := json.Marshal(out.Content["unreached"])
	if !strings.Contains(string(said), `"id":"house"`) || strings.Contains(string(said), "barn") {
		t.Errorf("cut off: %s", said)
	}

	// Smaller, it keeps what is past its edge until it is shaped again
	st.ok("game.setArea", id, obj{"width": 14})
	res = st.ok("game.setArea", id, obj{"width": 20})
	if b := st.area(id, res.Seq); !reflect.DeepEqual(b.Land, a.Land) {
		t.Error("the land did not come back with the area's size")
	}
	res = st.ok("game.setLand", id, obj{"flat": true})
	if b := st.area(id, res.Seq); b.Land != nil {
		t.Errorf("made flat it is %+v", b.Land)
	}

	// Indoors the floor is flat
	in := st.ok("game.createArea", "", obj{"name": "Kitchen", "width": 6, "depth": 5, "pieceSet": "kitchen"}).Target
	st.refused("game.shapeLand", in, obj{"tool": "raise", "at": []any{[]any{2, 2}}})
}

// An area begins as the land about its place on the game's map, the same
// each time, and leaves with it in the game's files
func TestLandFromMap(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Mill", "from": "sample"})
	st.ok("game.layOutAreas", "mill", obj{})
	r := st.refused("game.beginLand", "mill_mill", obj{})
	if r.Problems[0].Code != "area_not_on_map" {
		t.Errorf("without a map: %+v", r.Problems)
	}
	// Sea in the west, rising to the east
	land := make([]byte, story.MapW*story.MapH)
	for i := range land {
		land[i] = byte(min(254, max(10, story.MapSea+(i%story.MapW-40)*4)))
	}
	st.ok("game.putPart", "", obj{"game": "mill", "kind": "lore", "id": "the-mill", "value": obj{"title": "The mill", "kind": "place", "text": "By the shore.", "areas": []any{"mill"}}})
	put := st.ok("game.putPart", "", obj{"game": "mill", "kind": "map", "id": "world", "value": obj{
		"title": "The shore", "width": 40, "style": "ink", "speeds": obj{"foot": 25, "horse": 45},
		"land": base64.StdEncoding.EncodeToString(land), "pins": obj{"the-mill": obj{"at": []any{0.42, 0.3}}},
	}})
	st.whole("mill", put.Seq, "mill_map_world")
	res := st.ok("game.beginLand", "mill_mill", obj{})
	a := st.area("mill_mill", res.Seq)
	if a.Land == nil || a.Land.Water == nil {
		t.Fatalf("the shore is %+v", a.Land)
	}
	mean := func(l *ground.Land, x int) (sum int) {
		for _, row := range l.Heights {
			sum += row[x]
		}
		return sum
	}
	if w, e := mean(a.Land, 0), mean(a.Land, a.Width); w >= e || !slices.ContainsFunc(a.Land.Heights, func(row []int) bool { return slices.Min(row) < *a.Land.Water }) {
		t.Errorf("west %d, east %d: the sea is not in the west", w, e)
	}
	// What stands there keeps its feet dry, whatever the map says
	set, _ := game.PieceSetOf(a.PieceSet)
	for id, pl := range a.Pieces {
		p, _ := set.Piece(pl.Piece)
		w, d, _ := game.Turned(p, pl.Rot)
		for z := pl.Z; z <= pl.Z+d; z++ {
			for x := pl.X; x <= pl.X+w; x++ {
				if h := a.Land.Heights[z][x]; h <= *a.Land.Water {
					t.Errorf("%s stands in water: %d at %d, %d", id, h, x, z)
				}
			}
		}
	}
	st.ok("game.setLand", "mill_mill", obj{"flat": true})
	res = st.ok("game.beginLand", "mill_mill", obj{})
	if b := st.area("mill_mill", res.Seq); !reflect.DeepEqual(a.Land, b.Land) {
		t.Error("the same map, place and seed made other land")
	}
	res = st.ok("game.beginLand", "mill_mill", obj{"seed": 9})
	if b := st.area("mill_mill", res.Seq); reflect.DeepEqual(a.Land, b.Land) {
		t.Error("another seed made the same land")
	}

	// With its ways: a road through the village and a wood
	before := st.area("mill_mill", res.Seq)
	res = st.ok("game.putPart", "", obj{"game": "mill", "kind": "map", "id": "world", "value": obj{
		"title": "The shore", "width": 40, "style": "ink", "speeds": obj{"foot": 25, "horse": 45},
		"land": base64.StdEncoding.EncodeToString(land), "pins": obj{"the-mill": obj{"at": []any{0.42, 0.3}}},
		"woods": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{255}, story.MapW*story.MapH/8)),
		"lines": []any{obj{"line": "road", "points": []any{[]any{0.42, 0.1}, []any{0.42, 0.29}, []any{0.6, 0.31}}}},
	}})
	st.whole("mill", res.Seq, "mill_map_world")
	res = st.ok("game.beginLand", "mill_mill", obj{"ways": true})
	if b := st.area("mill_mill", res.Seq); len(b.Pieces) <= len(before.Pieces) || len(b.Npcs) != len(before.Npcs) || b.Pieces["sign"] != before.Pieces["sign"] {
		t.Errorf("the ways of the map: %+v", b.Pieces)
	}
	// As a file, a row of heights to a line, and back again as it was
	l := game.LayoutOf(a, func(string) string { return "" })
	raw, _ := json.Marshal(story.Area{ID: "mill", Title: "The mill", Layout: l})
	file, err := story.Write(raw)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(file), "\n"); n > 200+a.Depth {
		t.Errorf("the file has %d lines", n)
	}
	var back story.Area
	if err := json.Unmarshal(file, &back); err != nil || !reflect.DeepEqual(back.Layout.Land, a.Land) {
		t.Errorf("read back as other land: %v\n%s", err, file)
	}
}
