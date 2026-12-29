package gamelore_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// take asks for a map of the story as the game's, and gives why not.
func (st *stack) take(as uint64, branch, entry string, add ...obj) (string, story.Map, string) {
	st.t.Helper()
	for _, c := range live.Calls.All(st.reg) {
		if c.ID != gamelore.TakeMapCall {
			continue
		}
		raw, _ := json.Marshal(obj{"game": "mill", "branch": branch, "entry": entry, "add": add})
		var out struct {
			ID    string
			Value story.Map
		}
		if fail := c.Run(live.CallRun{ServiceArgs: user(as), Args: raw, Emit: func(_ string, data any) {
			r, _ := json.Marshal(data)
			_ = json.Unmarshal(r, &out)
		}}); fail != nil {
			return "", story.Map{}, fail.ErrorCode
		}
		return out.ID, out.Value, ""
	}
	st.t.Fatal("no such call")
	return "", story.Map{}, ""
}

func (st *stack) put(branch, id string, m story.Map) {
	st.t.Helper()
	target := "mill_map_" + id
	st.ok(1, branch, "game.putPart", target, obj{"game": "mill", "kind": "map", "id": id, "value": m})
}

func mapState(v gamelore.View, entry string) string {
	for _, m := range v.Maps {
		if m.Entry == entry {
			return m.State
		}
	}
	return ""
}

func TestTakeAMap(t *testing.T) {
	st := newStack(t)
	st.linked()
	st.ok(1, "", "game.putPart", "mill_lore_slip", part("slip", obj{"title": "The slip", "kind": "place", "text": "The ferry lands here.", "areas": []string{"mill"}, "entry": "12"}))
	st.ok(1, "", "game.putPart", "mill_lore_cairn", part("cairn", obj{"title": "The cairn", "kind": "place", "text": "Only the game has it."}))
	st.maps = []gamelore.StoryMap{{Entry: "31", Title: "The coast", Mark: "one", Places: map[string][2]float64{"12": {0.2, 0.3}, "11": {0.4, 0.4}},
		Value: story.Map{Width: 200, Style: "ink", Speeds: story.Speeds{Foot: 30, Horse: 50}}},
		{Entry: "32", Title: "The harbour", Of: "99", Mark: "x"}}
	w := st.watch(1, "")
	v := st.until(w, "the maps are offered", func(v gamelore.View) bool { return len(v.Maps) == 2 })
	if m := v.Maps[0]; m.State != gamelore.StateOut || len(m.Places) != 2 || m.Places[1].Title != "The slip" || m.Places[1].Lore != "slip" {
		t.Errorf("offered: %+v", m)
	}
	if _, _, code := st.take(2, "", "31"); code != "map_not_found" {
		t.Errorf("somebody who may not read the story: %q", code)
	}
	if _, _, code := st.take(1, "", "32"); code != "map_of_nothing" {
		t.Errorf("a map of a place the game has not: %q", code)
	}
	// Places put in together with it are on it from the start
	if id, m, code := st.take(1, "", "32", obj{"id": "harbour", "entry": "99"}); code != "" || id != "harbour" || m.Of != "harbour" {
		t.Errorf("with its place: %q %s %+v", code, id, m)
	}
	id, m, code := st.take(1, "", "31")
	if code != "" || id != "world" || len(m.Pins) != 2 || m.Pins["slip"].At != [2]float64{0.2, 0.3} || !m.Journeys || m.Seen != "one" {
		t.Fatalf("taken: %q %s %+v", code, id, m)
	}
	// The game says more of it
	m.Title, m.Style, m.Pins["cairn"] = "The shore", "plain", &story.Pin{At: [2]float64{0.7, 0.2}}
	st.put("", id, m)
	st.until(w, "it is the same", func(v gamelore.View) bool { return mapState(v, "31") == gamelore.StateSame })

	// The author moves one place and hides the other
	st.mapsChange(func() {
		st.maps[0].Mark, st.maps[0].Value.Width = "two", 300
		st.maps[0].Places = map[string][2]float64{"12": {0.25, 0.3}}
	})
	st.until(w, "it was changed", func(v gamelore.View) bool { return mapState(v, "31") == gamelore.StateChanged })
	_, m, _ = st.take(1, "", "31")
	if m.Title != "The shore" || m.Style != "plain" || m.Width != 300 || len(m.Pins) != 2 || m.Pins["slip"].At[0] != 0.25 || m.Pins["cairn"] == nil {
		t.Errorf("taken again: %+v %v", m, m.Pins)
	}
	st.mapsChange(func() { st.maps = nil })
	st.until(w, "it is gone", func(v gamelore.View) bool { return len(v.Maps) == 1 && v.Maps[0].State == gamelore.StateGone })

	// A model reads the map without its land, and nothing at all of a map or
	// a place that is switched off
	m.Land, m.Seen = strings.Repeat("A", story.MapW*story.MapH/3*4), "two"
	st.put("", id, m)
	said, _, err := st.tool(1, "game.readPart", obj{"game": "mill", "kind": "map", "id": id})
	st.says("read", said, []string{"The shore", "slip", "not shown here"}, []string{"AAAA"})
	if err != nil {
		t.Error(err)
	}
	off := map[uint64]bool{12: true}
	chronicle.SetSwitched(func(features.ServiceArgs) (map[uint64]bool, error) { return off, nil })
	t.Cleanup(func() { chronicle.SetSwitched(nil) })
	said, _, _ = st.tool(1, "game.readPart", obj{"game": "mill", "kind": "map", "id": id})
	st.says("a place off", said, []string{"cairn"}, []string{"slip"})
	off = map[uint64]bool{31: true}
	if said, _, err := st.tool(1, "game.readPart", obj{"game": "mill", "kind": "map", "id": id}); err == nil || strings.Contains(said, "shore") {
		t.Errorf("the map off: %v %s", err, said)
	}
	said, _, _ = st.tool(1, "game.describe", obj{"game": "mill"})
	st.says("described", said, nil, []string{`"world"`})

	// So does a program somebody connected, by the queries (forge 77g); a
	// person sees all of it
	for _, query := range []string{"game.parts", "game.files", "game.package"} {
		for _, switched := range []uint64{31, 12} {
			off = map[uint64]bool{switched: true}
			for _, model := range []bool{false, true} {
				args := user(1)
				if model {
					args.Ctx = dataclass.ForModel(args.Ctx)
				}
				v, _, fail := st.subs.Once(args, query, json.RawMessage(`{"game":"mill"}`))
				if fail != nil {
					t.Fatalf("%s: %s", query, fail.Message)
				}
				raw, _ := json.Marshal(v)
				secret := map[uint64]string{31: "The shore", 12: "The slip"}[switched]
				if strings.Contains(string(raw), secret) == model {
					t.Errorf("%s with %q off, to a model %v: %.3000s", query, secret, model, raw)
				}
			}
		}
	}
}
