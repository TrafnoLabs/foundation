package game

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game/ground"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// harbour is an area of 16 by 12 cells whose last four columns are sea.
func harbour() GameArea {
	a := GameArea{ID: "a1", PieceSet: "farmland", Width: 16, Depth: 12, Pieces: map[string]Placement{}}
	water := 0
	l := (*ground.Land)(nil).Fitted(16, 12)
	l.Water = &water
	for _, row := range l.Heights {
		for x := range row {
			row[x] = 12
			if x > 12 {
				row[x] = -30
			} else if x == 12 {
				row[x] = 4
			}
		}
	}
	a.Land = l
	return a
}

var quay = Palette{Models: map[string]float64{"boat": 3, "crate": 0.6}, Dialogues: map[string]bool{"keeper": true}, Areas: map[string]string{"taproom": "a2"}}

func planOf() Plan {
	return Plan{
		Buildings: []PlanBuilding{
			{Name: "The inn", Piece: "farmhouse", At: []float64{90, 40}, Faces: "south", Leads: "taproom"}, // in the water
			{Name: "The net store", Piece: "barn", At: []float64{40, 45}},
			{Name: "The lighthouse", Piece: "lighthouse", At: []float64{95, 5}},
		},
		Ways:   []PlanWay{{From: "west", To: "The inn"}, {From: "The net store", To: "The inn"}, {From: "nowhere", To: "moon"}},
		Things: []PlanThing{{Name: "A boat", Model: "boat", At: []float64{60, 60}, Water: true, Faces: "The inn"}, {Name: "Crates", Model: "crate", At: []float64{68, 50}}, {Name: "A crane", Model: "crane", At: []float64{75, 50}}},
		People: []PlanPerson{{Name: "The innkeeper", At: []float64{100, 50}, Faces: "The inn", Dialogue: "keeper"}, {Name: "A fisher", At: []float64{100, 50}, Faces: "east", Dialogue: "nets"}},
		Woods:  []PlanWood{{At: []float64{15, 15}, Reach: 15, Thick: 0.8}},
		Air:    []story.Air{{Title: "Morning fog", From: ptr(5.0), To: ptr(9.0), Sight: 40}, {Title: "Bad", Falls: "frogs"}},
		Lacks:  []Lack{{"The smell of tar", "the game has no smells"}, {}},
	}
}

func ptr[T any](v T) *T { return &v }

func TestArrangeAPlace(t *testing.T) {
	set, _ := PieceSetOf("farmland")
	a := harbour()
	a.Pieces["well"] = Placement{ID: "well", Piece: "yard", X: 5, Z: 8}
	a.Pieces["map1"] = Placement{ID: "map1", Piece: "tree", X: 9, Z: 4}
	a.Npcs = map[string]Npc{"n1": {ID: "n1", Name: "Somebody", X: 85, Z: 45}}
	got := Arrange(a, set, quay, planOf(), 7)
	whole(t, got.Area, set)
	if wrong := LayoutWrong(got.Area, set); wrong != nil {
		t.Fatalf("%v\n%s", wrong, drawn(got.Area, set))
	}
	if got.Area.Pieces["well"] != a.Pieces["well"] || got.Area.Npcs["n1"] != a.Npcs["n1"] || len(a.Pieces) != 2 {
		t.Error("what was there did not stay")
	}
	where := map[string]Laid{}
	for _, l := range got.Laid {
		where[l.Name] = l
	}
	for _, name := range []string{"The inn", "The net store", "A boat", "Crates", "The innkeeper", "A fisher"} {
		if where[name].ID == "" {
			t.Errorf("%s is not there: %v", name, got.Lacks)
		}
	}
	inn := got.Area.Pieces[where["The inn"].ID]
	if inn.Link != "a2" || inn.X+2 > 12 || inn.X < 7 || where["The inn"].Moved == 0 {
		t.Errorf("the inn is at %+v, moved %v", inn, where["The inn"].Moved)
	}
	g := got.Area.Ground(set)
	if b := got.Area.Things[where["A boat"].ID]; got.Area.under(g, b.X, b.Z) < 0.3 {
		t.Errorf("the boat is on land: %+v", b)
	}
	if n := got.Area.Npcs[where["The innkeeper"].ID]; n.Dialogue != "keeper" || got.Area.under(g, n.X, n.Z) > 0 {
		t.Errorf("%+v", n)
	}
	var lacks []string
	for _, l := range got.Lacks {
		lacks = append(lacks, l.What)
	}
	slices.Sort(lacks)
	if s := strings.Join(lacks, "|"); s != "A crane|A way nowhere to moon|Bad|The lighthouse|The smell of tar|What A fisher says" {
		t.Error(s)
	}
	if len(got.Area.Air) != 1 || !strings.Contains(drawn(got.Area, set), "W") {
		t.Errorf("%+v\n%s", got.Area.Air, drawn(got.Area, set))
	}
	// Both ways come to the inn, one from the west edge
	pic := strings.Split(drawn(got.Area, set), "\n")
	if !slices.ContainsFunc(pic, func(row string) bool { return strings.HasPrefix(row, "r") }) {
		t.Errorf("no road comes in from the west:\n%s", strings.Join(pic, "\n"))
	}

	// The same again, and what was laid before gives way to it
	if again := Arrange(a, set, quay, planOf(), 7); !sameLay(got.Area, again.Area) {
		t.Error("the same plan came out otherwise")
	}
	over := Arrange(got.Area, set, quay, Plan{People: []PlanPerson{{Name: "One", At: []float64{50, 50}}}}, 7)
	if ids := slices.Sorted(maps.Keys(over.Area.Pieces)); len(ids) != 2 || len(over.Area.Npcs) != 2 {
		t.Errorf("%v %v", ids, over.Area.Npcs)
	}
}

func TestLayoutWrong(t *testing.T) {
	set, _ := PieceSetOf("farmland")
	lay := func(change func(a *GameArea)) string {
		a := harbour()
		a.Npcs = map[string]Npc{}
		a.Pieces["made1"] = Placement{ID: "made1", Piece: "farmhouse", X: 4, Z: 4}
		change(&a)
		return strings.Join(LayoutWrong(a, set), "; ")
	}
	for what, c := range map[string]struct {
		change func(a *GameArea)
		says   string
	}{
		"right":        {func(*GameArea) {}, ""},
		"in the water": {func(a *GameArea) { a.Npcs["made2"] = Npc{ID: "made2", Name: "The fisher", X: 145, Z: 20} }, "The fisher stands in the water"},
		"in a house":   {func(a *GameArea) { a.Npcs["made2"] = Npc{ID: "made2", Name: "The fisher", X: 50, Z: 50} }, "The fisher stands inside the Farmhouse"},
		"door on a wall": {func(a *GameArea) {
			a.Pieces["made2"] = Placement{ID: "made2", Piece: "barn", X: 5, Z: 6, Rot: 1}
			a.Pieces["made1"] = Placement{ID: "made1", Piece: "farmhouse", X: 4, Z: 10}
		}, "the door of the Farmhouse at cell 4, 10 cannot be reached"},
		"house in the water": {func(a *GameArea) { a.Pieces["made2"] = Placement{ID: "made2", Piece: "barn", X: 13, Z: 4, Rot: 1} }, "stands in the water"},
		"by hand":            {func(a *GameArea) { a.Npcs["n2"] = Npc{ID: "n2", Name: "A swimmer", X: 145, Z: 20} }, ""},
	} {
		if got := lay(c.change); c.says == "" && got != "" || !strings.Contains(got, c.says) {
			t.Errorf("%s: %q", what, got)
		}
	}
}

func TestArrangeARoom(t *testing.T) {
	set, _ := PieceSetOf("kitchen")
	a := GameArea{ID: "a2", PieceSet: "kitchen", Width: 6, Depth: 5, Pieces: map[string]Placement{"out": {ID: "out", Piece: "door", X: 2, Z: 4}}}
	got := Arrange(a, set, quay, Plan{
		Buildings: []PlanBuilding{{Name: "Hearth", Piece: "hearth", At: []float64{50, 30}}, {Name: "Table", Piece: "table", At: []float64{50, 50}}, {Name: "Bench", Piece: "bench", At: []float64{50, 50}}},
		Ways:      []PlanWay{{From: "Hearth", To: "Table"}},
		People:    []PlanPerson{{Name: "The cook", At: []float64{50, 10}, Faces: "Table"}},
		Things:    []PlanThing{{Name: "Crate", Model: "crate", At: []float64{95, 95}}},
	}, 1)
	if wrong := LayoutWrong(got.Area, set); wrong != nil || len(got.Laid) != 5 || len(got.Lacks) != 1 {
		t.Errorf("%v %+v %+v", wrong, got.Laid, got.Lacks)
	}
	whole(t, got.Area, set)
}
