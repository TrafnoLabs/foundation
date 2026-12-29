package game

import (
	"encoding/base64"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game/ground"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// drawn is an area as letters, a row to a line: r road, W trees, # else.
func drawn(a GameArea, set *PieceSet) string {
	at, out := a.at(set), ""
	for z := range a.Depth {
		for x := range a.Width {
			l := "."
			if id, ok := at[[2]int{x, z}]; ok {
				p, _ := set.Piece(a.Pieces[id].Piece)
				l = "#"
				if p.Woods {
					l = "W"
				} else if _, _, e := Turned(p, 0); !p.Door && p.Size[0] == 1 && slices.Contains([]string{e.N[0], e.E[0], e.S[0], e.W[0]}, roadEdge) {
					l = "r"
				}
			}
			out += l
		}
		out += "\n"
	}
	return out
}

// whole fails unless every piece fits beside the others.
func whole(t *testing.T, a GameArea, set *PieceSet) {
	t.Helper()
	for id, pl := range a.Pieces {
		others := maps.Clone(a.Pieces)
		delete(others, id)
		if why := Fit(set, a.Width, a.Depth, others, pl); why != "" {
			t.Fatalf("%s: %s\n%s", id, why, drawn(a, set))
		}
	}
}

func mapWith(lines []story.MapLine, wood func(x, y int) bool) *story.Map {
	land, woods := make([]byte, story.MapW*story.MapH), make([]byte, story.MapW*story.MapH/8)
	for i := range land {
		land[i] = story.MapSea + 30
		if wood != nil && wood(i%story.MapW, i/story.MapW) {
			woods[i/8] |= 0x80 >> (i % 8)
		}
	}
	return &story.Map{Width: 40, Land: base64.StdEncoding.EncodeToString(land), Woods: base64.StdEncoding.EncodeToString(woods), Lines: lines}
}

func followed(a GameArea, set *PieceSet, m *story.Map) GameArea {
	at := [2]float64{0.5, 0.375}
	of, err := heightsAbout(m, at, 0.08)
	if err != nil {
		panic(err)
	}
	a.Land = ground.Begin(of, a.Width, a.Depth, set.Cell, ground.Usual, 7)
	a.followMap(set, m, at, 0.08, 7)
	return a
}

func TestFollowMap(t *testing.T) {
	set, _ := PieceSetOf("farmland")
	// 0.08 of the map under 16 cells: 0.005 a cell, the north-west corner at 0.46, 0.335
	in := func(x, z float64) [2]float64 { return [2]float64{0.46 + x*0.005, 0.335 + z*0.005} }
	m := mapWith([]story.MapLine{
		{Line: "road", Points: [][2]float64{in(-9, 4.5), in(8, 4.5), in(30, 11)}},
		{Line: "road", Points: [][2]float64{in(8.5, -5), in(8.5, 25)}},
		{Line: "river", Points: [][2]float64{in(3.5, -4), in(3.5, 9), in(12, 20)}},
		{Line: "border", Points: [][2]float64{in(0, 0), in(16, 16)}},
	}, func(x, y int) bool { return x >= 51 })
	a := followed(GameArea{Width: 16, Depth: 16, Npcs: map[string]Npc{"n": {ID: "n", X: 155, Z: 155}}}, set, m)
	whole(t, a, set)
	t.Logf("\n%s", drawn(a, set))
	at := a.at(set)
	road := func(x, z int, s byte) bool {
		pl, ok := a.Pieces[at[[2]int{x, z}]]
		p, _ := set.Piece(pl.Piece)
		return ok && boundary(p, pl)[side{x, z, s}] == roadEdge
	}
	// They come in and go out where they do on the map
	if !road(0, 4, 'w') || !road(8, 0, 'n') || !road(8, 15, 's') || !road(15, 6, 'e') && !road(15, 7, 'e') {
		t.Error("a road does not leave the area where it does on the map")
	}
	g := a.Ground(set)
	if !g.Walk(35, 45) || g.Walk(35, 15) {
		t.Error("the river is not deep, or the road has no ford")
	}
	if cut := g.Apart([]ground.Point{{X: 5, Z: 45}, {X: 85, Z: 5}, {X: 85, Z: 155}, {X: 155, Z: 65}}); len(cut) > 0 {
		t.Errorf("the ends %v of the roads are not reached", cut)
	}
	trees := 0
	for _, pl := range a.Pieces {
		if p, _ := set.Piece(pl.Piece); p.Woods {
			trees++
			if pl.X < 6 {
				t.Errorf("trees at %d, %d, where the map has none", pl.X, pl.Z)
			}
		}
	}
	if trees < 5 || at[[2]int{15, 15}] != "" {
		t.Errorf("%d trees, and %q where somebody stands", trees, at[[2]int{15, 15}])
	}
	// Followed again it is the same, with nothing left over
	if b := followed(a, set, m); !sameLay(a, b) {
		t.Errorf("followed again:\n%s", drawn(b, set))
	}
}

func TestFollowMapAboutAVillage(t *testing.T) {
	set, _ := PieceSetOf("farmland")
	r := rand.New(rand.NewPCG(1, 2))
	for n := range 300 {
		w, d := 6+r.IntN(20), 6+r.IntN(20)
		a := GameArea{Width: w, Depth: d, Pieces: map[string]Placement{}}
		for i, p := range []string{"yard", "farmhouse", "barn", "field", "grass", "tree", "grass", "road"} {
			pl := Placement{ID: fmt.Sprint("p", i), Piece: p, X: r.IntN(w), Z: r.IntN(d), Rot: r.IntN(4)}
			if Fit(set, w, d, a.Pieces, pl) == "" {
				a.Pieces[pl.ID] = pl
			}
		}
		stood := maps.Clone(a.Pieces)
		var lines []story.MapLine
		for i := range 5 {
			p, q := [2]float64{0.4 + r.Float64()*0.2, 0.3 + r.Float64()*0.15}, [2]float64{0.4 + r.Float64()*0.2, 0.3 + r.Float64()*0.15}
			lines = append(lines, story.MapLine{Line: []string{"road", "river"}[i/3], Points: [][2]float64{p, {0.5, 0.375}, q}})
		}
		a = followed(a, set, mapWith(lines, func(x, y int) bool { return math.Mod(float64(x+y), 5) < 3 }))
		whole(t, a, set)
		for id, pl := range stood {
			if p, _ := set.Piece(pl.Piece); !p.Bare && a.Pieces[id] != pl {
				t.Fatalf("%d: %s is gone", n, pl.Piece)
			}
		}
	}
}
