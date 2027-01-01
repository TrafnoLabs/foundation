package game_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game"
)

// An area's light and weather (forge 394g-5).

func TestAir(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Mill", "from": "sample"})
	st.ok("game.layOutAreas", "mill", obj{})
	fog := obj{"title": "Morning fog", "from": 22, "to": 10, "sight": 35, "sky": "#c9d2d6", "light": "#ffe9cf", "bright": 0}
	storm := obj{"when": "hour > 3 && !dark", "falls": "rain", "much": 0.9, "wind": 14, "windFrom": "southwest", "lies": 0.4}
	res := st.ok("game.setAir", "mill_mill", obj{"air": []obj{storm, fog}})
	a := st.area("mill_mill", res.Seq)
	if len(a.Air) != 2 || a.Air[0].WindFrom != "southwest" || *a.Air[0].Lies != 0.4 || *a.Air[1].From != 22 || *a.Air[1].Bright != 0 {
		t.Fatalf("the air is %+v", a.Air)
	}
	for why, air := range map[string]obj{
		"begins and ends":     {"from": 5, "to": 5},
		"needs the hour":      {"from": 5},
		"a color":             {"sky": "grey"},
		"at most 1":           {"lies": 2},
		"say what falls":      {"much": 0.5},
		"has no place":        {"when": "done.storm; 1"},
		"nothing a condition": {"when": "weather.bad"},
	} {
		r := st.refused("game.setAir", "mill_mill", obj{"air": []obj{air}})
		if said := r.Common.Message + fmtProblems(r.Problems); !strings.Contains(said, why) && why != "nothing a condition" {
			t.Errorf("%v refused with %q", air, said)
		}
	}
	// No weather comes into a room, though its light may change
	st.refused("game.setAir", "mill_spare", obj{"air": []obj{{"falls": "snow"}}})
	st.refused("game.setAir", "mill_spare", obj{"air": []obj{{"lies": 0.5}}})
	st.ok("game.setAir", "mill_spare", obj{"air": []obj{{"from": 6, "to": 8, "bright": 1.4}}})

	desc, err := game.DescribeArea(t.Context(), st.p, 1, "mill_mill")
	if err != nil || len(desc.Area.Air) != 2 {
		t.Errorf("described as %+v, %v", desc, err)
	}

	// In the area's file, and out of it again
	path := "areas/mill.json"
	var file struct {
		Layout map[string]json.RawMessage `json:"layout"`
	}
	was := st.files("mill")[path]
	if err := json.Unmarshal(was, &file); err != nil || !strings.Contains(string(file.Layout["air"]), "Morning fog") {
		t.Fatalf("the file is %s, %v", was, err)
	}
	res = st.ok("game.setAir", "mill_mill", obj{"air": []obj{}})
	if a := st.area("mill_mill", res.Seq); a.Air != nil {
		t.Errorf("left is %+v", a.Air)
	}
	res = st.ok("game.putFiles", "mill", obj{"files": obj{path: was}, "whole": true})
	if a := st.area("mill_mill", res.Seq); len(a.Air) != 2 {
		t.Errorf("put back as %+v", a.Air)
	}
	// A step no file of the game has makes it not whole
	st.refused("game.putFiles", "mill", obj{"files": obj{path: json.RawMessage(strings.Replace(string(was), "hour > 3", "done.nothing", 1))}, "whole": true})
}

// Weather changed on two branches is one question, whichever entry it was
func TestAirMerge(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Mill", "from": "sample"})
	st.ok("game.layOutAreas", "mill", obj{})
	st.ok("game.setAir", "mill_mill", obj{"air": []obj{{"falls": "rain"}}})
	st.ok("game.commit", "", obj{"game": "mill", "message": "Rain"})
	for name, air := range map[string]obj{"snow": {"falls": "snow"}, "thaw": {"falls": "rain", "much": 0.2}} {
		st.ok("game.branch.create", "", obj{"game": "mill", "name": name})
		st.on(name, "game.setAir", "mill_mill", obj{"air": []obj{air}})
		st.ok("game.commit", "", obj{"game": "mill", "branch": name, "message": "The " + name})
	}
	m := st.merge(st.ok("game.merge.request", "", obj{"game": "mill", "source": "snow"}))
	st.ok("game.merge.complete", "", obj{"merge": m.ID})
	st.ok("game.commit", "", obj{"game": "mill", "message": "Merges snow", "merge": m.ID})
	m = st.merge(st.ok("game.merge.request", "", obj{"game": "mill", "source": "thaw"}))
	if m.Open != 1 || m.Parts[0].Conflicts[0].Path != "gameArea:mill_mill.air" {
		t.Fatalf("the merge asks %+v", m.Parts)
	}
	st.ok("game.merge.resolve", "", obj{"merge": m.ID, "type": "gameArea", "id": "mill_mill", "path": "gameArea:mill_mill.air", "take": "theirs"})
	st.ok("game.merge.complete", "", obj{"merge": m.ID})
	if a := st.areaOn("", "mill_mill").Air; len(a) != 1 || a[0].Falls != "rain" || *a[0].Much != 0.2 {
		t.Errorf("merged as %+v", a)
	}
}
