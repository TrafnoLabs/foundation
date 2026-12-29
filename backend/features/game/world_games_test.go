package game_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// boats is a game of a world alone: a raft anyone builds, a hut to sleep in
// that a job opens, and that job.
func boats() files {
	f := files{}
	all := obj{
		story.GameFile: obj{"id": "boats", "title": "Boats", "format": 1},
		"world.json": obj{"outpost": obj{"name": "Wren", "title": "The jetty", "line": "Bring a raft.", "contracts": []any{"raft-seen"}},
			// a small planet on the other side, and wrecked rafts
			"planet": obj{"at": []any{0, 0, -1500}, "radius": 60, "hills": 4, "soil": 1, "air": 30, "color": "#446688"},
			"wrecks": obj{"design": "raft", "count": 1, "near": 10, "far": 20, "work": 2, "gives": obj{"amber": 0.5}, "finds": []any{obj{"block": 1, "manual": "gaff", "says": "A drawing of a gaff."}}},
			"crop":   obj{"title": "reeds", "ripe": 1, "apart": 3, "food": 2},
			"herd":   obj{"title": "heron", "groups": 1, "each": 2, "food": 1, "back": 3600}},
		"blocks/tiller.json":       obj{"id": "tiller", "title": "Tiller", "mass": 20, "color": "#aa7744", "does": "seat"},
		"blocks/log.json":          obj{"id": "log", "title": "Log", "mass": 80, "color": "#775533"},
		"blocks/hammock.json":      obj{"id": "hammock", "title": "Hammock", "mass": 5, "color": "#ddddcc"},
		"designs/raft.json":        obj{"id": "raft", "title": "Raft", "description": "Two logs.", "blockSize": 1, "blocks": []any{obj{"type": "log", "at": []any{0, 0, 0}}, obj{"type": "tiller", "at": []any{0, 1, 0}}}},
		"designs/hut.json":         obj{"id": "hut", "title": "Hut", "description": "A place to sleep.", "blockSize": 1, "static": true, "blocks": []any{obj{"type": "log", "at": []any{0, 0, 0}}, obj{"type": "hammock", "at": []any{0, 1, 0}}}, "opens": obj{"with": []any{"hut"}, "says": "show Wren a raft first"}, "can": obj{"bed": obj{"at": "hammock", "alone": true}}},
		"contracts/raft-seen.json": obj{"id": "raft-seen", "title": "A raft", "description": "Show a whole raft.", "skill": "piloting", "xp": 10, "needs": obj{"complete": true}, "design": "raft", "unlocks": "hut"},
		"blocks/stump.json":        obj{"id": "stump", "title": "Stump", "mass": 60, "color": "#665544"},
		"designs/shed.json":        obj{"id": "shed", "title": "Shed", "description": "A stump to work at.", "blockSize": 1, "static": true, "blocks": []any{obj{"type": "stump", "at": []any{0, 0, 0}}}, "can": obj{"bench": obj{"at": "stump", "alone": true}}},
		"materials/amber.json":     obj{"id": "amber", "title": "amber", "kind": "vein", "order": 1, "color": "#ffaa22", "found": obj{"moon": 0.1}},
		"tools/hook.json":          obj{"id": "hook", "title": "amber hook", "line": "digs a little deeper", "digs": obj{"power": 2, "bite": 2, "every": 0.3}},
		"recipes/hook.json":        obj{"id": "hook", "title": "amber hook", "at": "bench", "order": 1, "tool": "hook", "takes": obj{"amber": 0.5}},
		"tools/gaff.json":          obj{"id": "gaff", "title": "gaff", "line": "reaches further", "digs": obj{"power": 3, "bite": 3, "every": 0.3}},
		"recipes/gaff.json":        obj{"id": "gaff", "title": "gaff", "at": "bench", "order": 2, "tool": "gaff", "manual": "gaff", "takes": obj{"amber": 0.5}},
	}
	for path, v := range all {
		raw, _ := json.Marshal(v)
		f[path] = raw
	}
	return f
}

// The worlds of two games on one server each have their own ships, blocks
// and jobs, and a world of no game has the built-in ones
func TestWorldsOfGames(t *testing.T) {
	t.Parallel()
	st := newStack(t)
	made := st.ok("game.create", "", obj{"title": "Boats", "files": boats()})
	st.whole(made.Target, made.Seq, made.Target+"_block_tiller")
	st.files("boats") // every part has arrived
	st.refused("game.createWorld", "", obj{"name": "Lost", "game": "nowhere"})
	lake := st.ok("game.createWorld", "", obj{"name": "Lake", "game": "boats"}).Target
	res := st.ok("game.createWorld", "", obj{"name": "Moon"})
	moon := res.Target
	var w game.World
	st.read(game.WorldsProjector, game.WorldType+"."+moon, res.Seq, &w)

	at := func(world, design string) obj {
		return obj{"world": world, "design": design, "x": 0, "y": 104, "z": 5, "q": []float64{0, 0, 0, 1}}
	}
	for world, design := range map[string]string{lake: "gnat", moon: "raft"} {
		if r := st.refused("game.startShip", "no", at(world, design)); !strings.Contains(r.Common.Message, "no ship design "+design) {
			t.Errorf("%s: %q", design, r.Common.Message)
		}
	}
	st.ok("game.startShip", "moon1", at(moon, "gnat"))
	if r := st.refused("game.startShip", "hut", at(lake, "hut")); !strings.Contains(r.Common.Message, "show Wren a raft first") {
		t.Errorf("a hut too soon: %q", r.Common.Message)
	}
	st.ok("game.startShip", "raft", at(lake, "raft"))
	st.ok("game.placeBlock", "raft", obj{"index": 0})
	if r := st.refused("game.handIn", "raft", obj{"contract": "whole-gnat"}); !strings.Contains(r.Common.Message, "no contract") {
		t.Errorf("another game's contract: %q", r.Common.Message)
	}
	if r := st.refused("game.handIn", "raft", obj{"contract": "raft-seen"}); !strings.Contains(r.Common.Message, "1 blocks") {
		t.Errorf("half a raft: %q", r.Common.Message)
	}
	if r := st.refused("game.flyShip", "raft", obj{"x": 0, "y": 105, "z": 5, "q": []float64{0, 0, 0, 1}, "pilot": true}); !strings.Contains(r.Common.Message, "cockpit") {
		t.Errorf("flying without a seat: %q", r.Common.Message)
	}
	st.ok("game.placeBlock", "raft", obj{"index": 1})
	st.refused("game.placeBlock", "raft", obj{"index": 2})
	st.ok("game.handIn", "raft", obj{"contract": "raft-seen"})
	st.ok("game.startShip", "hut", at(lake, "hut"))
	if r := st.refused("game.sleep", "hut", obj{}); !strings.Contains(r.Common.Message, "the hut's bed") {
		t.Errorf("no hammock yet: %q", r.Common.Message)
	}
	st.ok("game.placeBlock", "hut", obj{"index": 1})
	st.ok("game.sleep", "hut", obj{})
	if r := st.refused("game.craft", "hut", obj{"item": "pick"}); !strings.Contains(r.Common.Message, "the hut has no field bench") {
		t.Errorf("crafting in a hut: %q", r.Common.Message)
	}
	st.ok("game.flyShip", "raft", obj{"x": 0, "y": 105, "z": 5, "q": []float64{0, 0, 0, 1}, "pilot": true})

	// What is dug and made is the game's own too
	st.ok("game.startShip", "shed", at(lake, "shed"))
	st.ok("game.placeBlock", "shed", obj{"index": 0})
	if r := st.refused("game.craft", "shed", obj{"item": "pick"}); !strings.Contains(r.Common.Message, "does not know pick") {
		t.Errorf("another game's tool: %q", r.Common.Message)
	}
	dug := st.ok("game.editTerrain", lake, obj{"kind": "dig", "x": 0, "y": 200, "z": 0, "radius": 1.5, "took": obj{"dust": 0, "rock": 0.5, "ore": 0, "minerals": obj{"amber": 0.75}}})
	var pack packed
	st.read(game.PacksProjector, game.PackKey(lake, 1), dug.Seq, &pack)
	hook := st.ok("game.craft", "shed", obj{"item": "hook"})
	pack = packed{}
	if !st.read(game.PacksProjector, game.PackKey(lake, 1), hook.Seq, &pack) || pack.Minerals["amber"] != 0.25 {
		t.Errorf("after the hook: %+v", pack)
	}
	var who game.Player
	if !st.read(game.PlayersProjector, game.PackKey(lake, 1), hook.Seq, &who) || !who.Tools["hook"] {
		t.Errorf("no hook: %+v", who)
	}

	// So are the wrecks on its moon and the planet beside it
	for _, c := range []struct {
		command string
		args    obj
		says    string
	}{
		{"game.salvage", obj{"wreck": "k1", "index": 0, "x": 0, "y": 105, "z": 0}, "no wreck k1"},
		{"game.salvage", obj{"wreck": "k0", "index": 2, "x": 0, "y": 105, "z": 0}, "0 to 1"},
		{"game.salvage", obj{"wreck": "k0", "index": 1, "x": 0, "y": 0, "z": -1500}, "on the moon"},
		{"game.plant", obj{"x": 1600, "y": 141, "z": 0}, "planet with air"},
		{"game.forage", obj{"kind": "fish", "x": 0, "y": 62, "z": -1500}, "nothing to fish"},
		{"game.forage", obj{"kind": "hunt", "animal": "g02", "x": 0, "y": 62, "z": -1500}, "no heron g02"},
		{"game.downDrone", obj{"surge": 1, "drone": 0}, "nothing comes down"},
		{"game.standAt", obj{"x": 1600, "y": 141, "z": 0}, "too far"},
	} {
		if r := st.refused(c.command, lake, c.args); !strings.Contains(r.Common.Message, c.says) {
			t.Errorf("%s: %q", c.command, r.Common.Message)
		}
	}
	torn := st.ok("game.salvage", lake, obj{"wreck": "k0", "index": 1, "x": 0, "y": 105, "z": 0})
	pack = packed{}
	if !st.read(game.PacksProjector, game.PackKey(lake, 1), torn.Seq, &pack) || pack.Minerals["amber"] != 0.75 {
		t.Errorf("after the wreck: %+v", pack)
	}
	who = game.Player{}
	if !st.read(game.PlayersProjector, game.PackKey(lake, 1), torn.Seq, &who) || !who.Manuals["gaff"] {
		t.Errorf("no drawing: %+v", who)
	}
	st.ok("game.putPart", "", obj{"game": "boats", "kind": "lore", "id": "reeds", "value": obj{"id": "reeds", "title": "The reeds", "kind": "object", "text": "They grow back."}})
	for _, args := range []obj{{"knows": obj{"lore": []string{"reeds", "heron"}}}, {"knows": obj{"read": []string{"reeds"}}, "needs": obj{"air": 90, "fed": 80, "health": 100}}, {}} {
		args["x"], args["y"], args["z"] = 0, 62, -1500
		stood := st.ok("game.standAt", lake, args)
		who = game.Player{}
		st.read(game.PlayersProjector, game.PackKey(lake, 1), stood.Seq, &who)
	}
	if who.Knows == nil || len(who.Knows.Lore) != 1 || !who.Knows.Lore["reeds"] || !who.Knows.Read["reeds"] || who.Needs.Air != 90 || !who.Tools["hook"] {
		t.Errorf("what they know: %+v, %+v", who.Knows, who)
	}
	st.ok("game.forage", lake, obj{"kind": "hunt", "animal": "g01", "x": 0, "y": 62, "z": -1500})
	st.ok("game.plant", lake, obj{"x": 0, "y": 61, "z": -1500})
	time.Sleep(1100 * time.Millisecond) // reeds are quick
	cut := st.ok("game.harvest", lake, obj{"crop": "c0"})
	pack = packed{}
	if !st.read(game.PacksProjector, game.PackKey(lake, 1), cut.Seq, &pack) || pack.Food != 3 {
		t.Errorf("after the harvest: %+v", pack)
	}

	// A design being worked on, with a block there is not yet, breaks nothing
	put := st.ok("game.changePart", "", obj{"game": "boats", "kind": "design", "id": "raft", "set": obj{"blocks": []any{obj{"type": "plank", "at": []any{0, 0, 0}}, obj{"type": "tiller", "at": []any{0, 1, 0}}}}})
	st.whole("boats", put.Seq, "boats_design_raft")
	st.ok("game.startShip", "raft2", at(lake, "raft"))
}

// A world is put in a game and taken out of it
func TestWorldInGame(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Boats", "files": boats()})
	id := st.ok("game.createWorld", "", obj{"name": "Lake"}).Target
	game1 := func(seq uint64) string {
		var w game.World
		st.read(game.WorldsProjector, game.WorldType+"."+id, seq, &w)
		return w.Game
	}
	if g := game1(st.ok("game.setWorld", id, obj{"game": "boats"}).Seq); g != "boats" {
		t.Errorf("in %q", g)
	}
	st.refused("game.setWorld", id, obj{"game": "nowhere"})
	if g := game1(st.ok("game.setWorld", id, obj{"name": "The lake"}).Seq); g != "boats" {
		t.Errorf("renaming took it to %q", g)
	}
	if g := game1(st.ok("game.setWorld", id, obj{"game": ""}).Seq); g != "" {
		t.Errorf("still in %q", g)
	}
}

// namesLeft are the names of the built-in world that a graph may still say,
// until what they are about is a game's too: none is left. Never add one.
var namesLeft = map[string][]string{}

// The rules ask what a design can do, never which it is
func TestGraphsNameNoDesign(t *testing.T) {
	words := regexp.MustCompile(`[a-zA-Z-]+`)
	names := map[string]bool{}
	for id := range game.BuiltIn().Contracts {
		names[id] = true
	}
	for id := range game.BuiltIn().Designs {
		names[id] = true
	}
	for _, id := range []string{"yard"} {
		delete(names, id) // what a building with arms is, whatever it is called
	}
	entries, err := fs.Glob(os.DirFS("graphs"), "*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range entries {
		raw, err := os.ReadFile("graphs/" + file)
		if err != nil {
			t.Fatal(err)
		}
		id, said := strings.TrimSuffix(file, ".json"), []string{}
		for _, word := range words.FindAllString(string(raw), -1) {
			if names[word] && !slices.Contains(said, word) {
				said = append(said, word)
			}
		}
		slices.Sort(said)
		if !slices.Equal(said, append([]string{}, namesLeft[id]...)) {
			t.Errorf("%s names %v; namesLeft allows %v", id, said, namesLeft[id])
		}
	}
}
