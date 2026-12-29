package game_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game"
)

// The game's own models standing in its areas (forge 394g-4).

func box(w, h, d float64) obj {
	return obj{"parts": []obj{{"shape": "box", "size": []float64{w, h, d}, "at": []float64{0, h / 2, 0}}}}
}

func TestThings(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Mill", "from": "sample"})
	st.ok("game.putPart", "", obj{"game": "mill", "kind": "model", "id": "inn", "value": box(8, 5, 6)})
	st.ok("game.layOutAreas", "mill", obj{})

	res := st.ok("game.placeThing", "mill_mill", obj{"id": "inn", "model": "inn", "x": 30.5, "z": 20, "facing": 1.5, "scale": 1})
	was := st.area("mill_mill", res.Seq)
	if x := was.Things["inn"]; x != (game.Thing{ID: "inn", Model: "inn", X: 30.5, Z: 20, Facing: 1.5}) {
		t.Fatalf("the inn is %+v", x)
	}
	for why, args := range map[string]obj{
		"no model":   {"model": "castle", "x": 1, "z": 1},
		"not in the": {"model": "inn", "x": 3000, "z": 1},
		"times as":   {"model": "inn", "x": 1, "z": 1, "scale": 0.01},
		"already":    {"id": "inn", "model": "inn", "x": 1, "z": 1},
	} {
		r := st.refused("game.placeThing", "mill_mill", args)
		if said := r.Common.Message + fmtProblems(r.Problems); !strings.Contains(said, why) && why != "times as" {
			t.Errorf("%v refused with %q", args, said)
		}
	}
	st.refused("game.placePiece", "mill_mill", obj{"piece": "tree", "x": 900, "z": 0})
	st.refused("game.moveThing", "mill_mill", obj{"id": "barn", "x": 1})
	st.refused("game.moveThing", "mill_mill", obj{"id": "inn", "z": -1})

	// Moved, its door led on, the rest as it was
	st.ok("game.linkDoor", "mill_mill", obj{"id": "inn", "area": "mill_spare"})
	res = st.ok("game.moveThing", "mill_mill", obj{"id": "inn", "scale": 1.5, "through": true})
	if x := st.area("mill_mill", res.Seq).Things["inn"]; x.X != 30.5 || x.Scale != 1.5 || !x.Through || x.Link != "mill_spare" {
		t.Errorf("moved to %+v", x)
	}
	st.refused("game.setArea", "mill_mill", obj{"width": 1})

	// Told to whoever asks what the area is
	desc, err := game.DescribeArea(t.Context(), st.p, 1, "mill_mill")
	if err != nil || desc.Area.Things["inn"].Link != "mill_spare" {
		t.Errorf("described as %+v, %v", desc, err)
	}

	// Out, and in again
	res = st.ok("game.removeThing", "mill_mill", obj{"id": "inn"})
	if a := st.area("mill_mill", res.Seq); len(a.Things) != 0 {
		t.Errorf("left are %+v", a.Things)
	}
	// An area of no game has the built-in story's models
	own := st.ok("game.createArea", "", obj{"name": "A"}).Target
	st.refused("game.placeThing", own, obj{"model": "inn", "x": 1, "z": 1})
}

func TestThingsInFiles(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Mill", "from": "sample"})
	layout := obj{"pieceSet": "farmland", "width": 6, "depth": 6, "pieces": []obj{}, "things": []obj{
		{"model": "inn", "x": 30, "z": 30, "facing": 3, "leads": "spare"},
		{"id": "lamp", "model": "inn", "x": 5, "z": 5, "scale": 0.2, "through": true},
	}}
	files := obj{"models/inn.json": obj{"id": "inn", "parts": box(8, 5, 6)["parts"]}, "areas/quay.json": obj{"id": "quay", "title": "The quay", "called": "quay", "layout": layout}}
	st.ok("game.putFiles", "mill", obj{"files": files, "whole": true})
	res := st.ok("game.layOutAreas", "mill", obj{})
	quay := st.area("mill_quay", res.Seq)
	if x := quay.Things["t1"]; len(quay.Things) != 2 || x.Link != "mill_spare" || x.Facing != 3 {
		t.Fatalf("the quay holds %+v", quay.Things)
	}
	// Moved by hand, its file says so; put back, it stands as the file says
	st.ok("game.moveThing", "mill_quay", obj{"id": "t1", "x": 41.5})
	path := "areas/quay.json"
	var part struct {
		Layout struct {
			Things []obj `json:"things"`
		} `json:"layout"`
	}
	was := st.files("mill")
	if err := json.Unmarshal(was[path], &part); err != nil || len(part.Layout.Things) != 2 {
		t.Fatalf("the file is %s, %v", was[path], err)
	}
	if x := part.Layout.Things[1]; x["id"] != "t1" || x["x"] != 41.5 || x["leads"] != "spare" {
		t.Errorf("the file says %+v", part.Layout.Things)
	}
	res = st.ok("game.putFiles", "mill", obj{"files": obj{path: files[path]}})
	if x := st.area("mill_quay", res.Seq).Things["t1"]; x.X != 30 || x.Link != "mill_spare" {
		t.Errorf("put back as %+v", x)
	}
	// A model that is not there makes the game not whole
	st.refused("game.putFiles", "mill", obj{"files": obj{"models/inn.json": nil}, "whole": true})
}

// Moved on one branch and turned on the other, a thing's place is one
// question; what else was changed of it is not
func TestThingsMerge(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Mill", "from": "sample"})
	st.ok("game.putPart", "", obj{"game": "mill", "kind": "model", "id": "inn", "value": box(8, 5, 6)})
	st.ok("game.layOutAreas", "mill", obj{})
	st.ok("game.placeThing", "mill_mill", obj{"id": "inn", "model": "inn", "x": 30, "z": 20})
	st.ok("game.commit", "", obj{"game": "mill", "message": "An inn"})
	for _, name := range []string{"snow", "thaw"} {
		st.ok("game.branch.create", "", obj{"game": "mill", "name": name})
	}
	st.on("snow", "game.moveThing", "mill_mill", obj{"id": "inn", "x": 35})
	st.on("thaw", "game.moveThing", "mill_mill", obj{"id": "inn", "z": 25, "scale": 2})
	for _, name := range []string{"snow", "thaw"} {
		st.ok("game.commit", "", obj{"game": "mill", "branch": name, "message": "The " + name})
	}
	m := st.merge(st.ok("game.merge.request", "", obj{"game": "mill", "source": "snow"}))
	st.ok("game.merge.complete", "", obj{"merge": m.ID})
	st.ok("game.commit", "", obj{"game": "mill", "message": "Merges snow", "merge": m.ID})
	m = st.merge(st.ok("game.merge.request", "", obj{"game": "mill", "source": "thaw"}))
	if m.Open != 1 || m.Parts[0].Conflicts[0].Path != "gameArea:mill_mill.things.inn.place" {
		t.Fatalf("the merge asks %+v", m.Parts)
	}
	st.ok("game.merge.resolve", "", obj{"merge": m.ID, "type": "gameArea", "id": "mill_mill", "path": "gameArea:mill_mill.things.inn.place", "take": "theirs"})
	st.ok("game.merge.complete", "", obj{"merge": m.ID})
	if x := st.areaOn("", "mill_mill").Things["inn"]; x.X != 30 || x.Z != 25 || x.Scale != 2 {
		t.Errorf("merged as %+v", x)
	}
}
