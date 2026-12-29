package gamelore_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/game"
)

const quay = "mill_place_quay"

// quayside gives the story a harbour with a look of six lines, two of them
// heard and smelled, and the game an area of it.
func (st *stack) quayside() {
	st.t.Helper()
	say := entry(22, chronicle.TypeLook, "The harbour", "A quay along the water\nAn inn at the end of the quay\nWeather: fog in the morning\nWho is there: a net mender by the inn\nSounds: gulls\nSmells: tar\nNobody says, so whoever makes it may choose: how many boats")
	say.ParentID = 23
	place := entry(23, "place", "The harbour", "Where the boats come in.")
	st.bible = append(st.bible, place, say)
	st.linked()
	water := 0
	heights := make([][]int, 13)
	for z := range heights {
		heights[z] = make([]int, 17)
		for x := range heights[z] {
			if heights[z][x] = 12; x > 12 {
				heights[z][x] = -30
			}
		}
	}
	put := func(kind, id string, v obj) {
		st.ok(1, "", "game.putPart", "mill_"+kind+"_"+id, obj{"game": "mill", "kind": kind, "id": id, "value": v})
	}
	put("model", "boat", obj{"parts": []obj{{"shape": "box", "size": []any{3, 1, 1.4}, "color": "#806040"}}})
	st.ok(1, "", "game.putFiles", "mill", obj{"files": obj{"areas/quay.json": obj{"id": "quay", "title": "The quay", "layout": obj{"pieceSet": "farmland", "width": 16, "depth": 12, "land": obj{"water": water, "heights": heights}, "pieces": []obj{{"id": "oak", "piece": "tree", "x": 1, "z": 1}}}}}})
	st.ok(1, "", "game.layOutAreas", "mill", obj{})
	put("lore", "harbour", obj{"title": "The harbour", "kind": "place", "entry": "23", "areas": []any{"quay"}})
}

// laid is the area as the game has it.
func (st *stack) laid() string {
	st.t.Helper()
	w := st.open(1, "game.files", obj{"game": "mill"})
	var out string
	st.wait("the game's files", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		var g struct{ Files map[string]json.RawMessage }
		_ = json.Unmarshal(w.raw, &g)
		out = string(g.Files["maps/quay.json"])
		if out == "" {
			for path, raw := range g.Files {
				if strings.HasSuffix(path, "/quay.json") {
					out = string(raw)
				}
			}
		}
		return out != ""
	})
	return out
}

const plan1 = `{"buildings":[{"name":"The inn","piece":"farmhouse","at":[95,80],"faces":"south"}],"things":[{"name":"A boat","model":"boat","at":[60,40],"water":true},{"name":"A crane","model":"crane","at":[70,40]}],
 "ways":[{"from":"west","to":"The inn"}],"people":[],"woods":[],"air":[{"title":"Morning fog","from":5,"to":9,"sight":40}],"lacks":[]}`

// A place of six lines is laid out: what nobody can lay is lacking, a line
// fails its review, and the next try has it. It is used as one change beside
// what somebody put there meanwhile, and taken back as one.
func TestPlaceFromItsWords(t *testing.T) {
	st := newStack(t)
	st.quayside()
	st.model.make = func(n int) (string, error) {
		if n == 1 {
			return plan1, nil
		}
		return strings.Replace(plan1, `"people":[]`, `"people":[{"name":"The net mender","at":[90,75],"faces":"The inn"}]`, 1), nil
	}
	st.model.check = func(n int) (string, error) {
		if n == 1 {
			return found("there", "there", "there", "not there"), nil
		}
		return found("there", "there", "there", "there"), nil
	}
	of := obj{"game": "mill", "lore": "harbour", "area": "quay", "tries": 4}
	if q := st.must(1, "game.place.quote", of); q["model"] != "Hands 3" || q["most"] == "" || q["refused"] != nil {
		t.Fatalf("%v", q)
	}
	if q := st.must(1, "game.place.quote", obj{"game": "mill", "lore": "harbour", "area": "elsewhere"}); q["refused"] == nil {
		t.Fatal("an area the lore does not name is laid out")
	}
	w, other := st.open(1, "game.places", obj{"game": "mill"}), st.open(2, "game.places", obj{"game": "mill"})
	before := st.laid()
	st.must(1, "game.place.make", of)
	st.work("gamePlaceMake")
	l := st.lookOf(w, "quay", "drawing", 1)
	raw, _ := json.Marshal(l["rounds"])
	for _, has := range []string{`"what":"A crane","why":"the game has no model of it"`, `"what":"Sounds: gulls"`, `"what":"Smells: tar"`, `"title":"Morning fog"`, `"name":"The inn"`} {
		if !strings.Contains(string(raw), has) {
			t.Errorf("no %s in\n%s", has, raw)
		}
	}
	said := st.model.makes[0].Messages[0].Content
	for what, want := range map[string]bool{"4. Who is there: a net mender by the inn": true, "gulls": false, "tar\n": false, "how many boats": true, "~~~": true, "farmhouse: ": true, "boat: about 3.3 m across": true, "160 by": false, "160 m from west to east": true, "Tree (piece)": false} {
		if strings.Contains(said, what) != want {
			t.Errorf("%q: want %v in\n%s", what, want, said)
		}
	}
	st.drawOf(w, "quay", quay, 1)
	st.work("gamePlaceReview")
	if in := st.model.checks[0]; len(in.Messages[0].Images) != 1 || !strings.Contains(in.Messages[0].Content, "- The inn (Farmhouse) at [") || !strings.Contains(in.Messages[0].Content, "- A crane: ") {
		t.Fatalf("the check is told\n%s", in.Messages[0].Content)
	}
	st.work("gamePlaceMake")
	if in := st.model.makes[1]; !strings.Contains(in.Messages[0].Content, "Not there: Who is there: a net mender") || !strings.Contains(in.Messages[0].Content, `"piece":"farmhouse"`) {
		t.Fatalf("the second try is told\n%s", in.Messages[0].Content)
	}
	st.drawOf(w, "quay", quay, 2)
	st.work("gamePlaceReview")
	if l = st.lookOf(w, "quay", "ready", 2); l["best"] != 2.0 {
		t.Fatalf("%v", l)
	}
	raw, _ = json.Marshal(st.lookOf(other, "quay", "ready", 2))
	if s := string(raw); strings.Contains(s, "net mender") || strings.Contains(s, "gulls") || !strings.Contains(s, `"hidden":true`) {
		t.Fatalf("who may not read the story is shown\n%s", s)
	}
	if st.laid() != before {
		t.Fatal("the area changed before anybody said so")
	}
	var id string
	st.wait("the area", func() bool { id = st.areaID("quay"); return id != "" })
	st.ok(1, "", "game.placeNpc", id, obj{"id": "ada", "name": "Ada", "x": 30, "z": 30})
	st.wait("Ada", func() bool { return strings.Contains(st.laid(), "Ada") })
	st.must(1, "game.place.use", obj{"game": "mill", "area": "quay", "round": 2})
	st.wait("the place", func() bool { return strings.Contains(st.laid(), "The net mender") })
	if now := st.laid(); !strings.Contains(now, "Ada") || !strings.Contains(now, `"oak"`) || !strings.Contains(now, "farmhouse") || !strings.Contains(now, "Morning fog") {
		t.Fatalf("%s", now)
	}
	if used, _ := st.lookOf(w, "quay", "", 0)["used"].(obj); used["model"] != "quay" {
		t.Fatalf("%v", used)
	}
	st.must(1, "ops.undo", obj{"scope": "app:game_mill"})
	st.wait("it is taken back", func() bool {
		now := st.laid()
		return !strings.Contains(now, "net mender") && !strings.Contains(now, "farmhouse") && strings.Contains(now, "Ada")
	})
}

// What is nothing is said so to the next try, and a story closed to AI or a
// place switched off is never laid out.
func TestPlaceThatIsNone(t *testing.T) {
	st := newStack(t)
	st.quayside()
	st.model.make = func(n int) (string, error) {
		if n == 1 {
			return `{"buildings":[{"name":"The inn","piece":"palace","at":[50,50]}]}`, nil
		}
		return plan1, nil
	}
	w := st.open(1, "game.places", obj{"game": "mill"})
	st.must(1, "game.place.make", obj{"game": "mill", "lore": "harbour", "area": "quay", "tries": 2})
	st.work("gamePlaceMake")
	st.work("gamePlaceMake")
	if told := st.model.makes[1].Messages[0].Content; !strings.Contains(told, "nothing of it could be laid; The inn: there is no piece for it") {
		t.Fatalf("%s", told)
	}
	st.drawOf(w, "quay", quay, 2)
	st.ok(1, "", "game.look.stop", quay, obj{"run": st.lookOf(w, "quay", "reviewing", 2)["run"], "away": true})
	st.lookOf(w, "quay", "", 0)
}

func (st *stack) areaID(part string) string {
	st.t.Helper()
	areas, err := game.AreasOf(context.Background(), st.p, 1, "mill")
	if err != nil {
		st.t.Fatal(err)
	}
	return areas[part].ID
}
