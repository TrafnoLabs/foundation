package game_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// boats is a game of a world alone: a raft anyone builds, a hut to sleep in
// that a job opens, and that job.
func boats() files {
	f := files{}
	all := obj{
		story.GameFile:             obj{"id": "boats", "title": "Boats", "format": 1},
		"world.json":               obj{"outpost": obj{"name": "Wren", "title": "The jetty", "line": "Bring a raft.", "contracts": []any{"raft-seen"}}},
		"blocks/tiller.json":       obj{"id": "tiller", "title": "Tiller", "mass": 20, "color": "#aa7744", "does": "seat"},
		"blocks/log.json":          obj{"id": "log", "title": "Log", "mass": 80, "color": "#775533"},
		"blocks/hammock.json":      obj{"id": "hammock", "title": "Hammock", "mass": 5, "color": "#ddddcc"},
		"designs/raft.json":        obj{"id": "raft", "title": "Raft", "description": "Two logs.", "blockSize": 1, "blocks": []any{obj{"type": "log", "at": []any{0, 0, 0}}, obj{"type": "tiller", "at": []any{0, 1, 0}}}},
		"designs/hut.json":         obj{"id": "hut", "title": "Hut", "description": "A place to sleep.", "blockSize": 1, "static": true, "blocks": []any{obj{"type": "log", "at": []any{0, 0, 0}}, obj{"type": "hammock", "at": []any{0, 1, 0}}}, "opens": obj{"with": []any{"hut"}, "says": "show Wren a raft first"}, "can": obj{"bed": obj{"at": "hammock", "alone": true}}},
		"contracts/raft-seen.json": obj{"id": "raft-seen", "title": "A raft", "description": "Show a whole raft.", "skill": "piloting", "xp": 10, "needs": obj{"complete": true}, "design": "raft", "unlocks": "hut"},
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
	for world, design := range map[string]string{lake: "skiff", moon: "raft"} {
		if r := st.refused("game.startShip", "no", at(world, design)); !strings.Contains(r.Common.Message, "no ship design "+design) {
			t.Errorf("%s: %q", design, r.Common.Message)
		}
	}
	st.ok("game.startShip", "moon1", at(moon, "skiff"))
	if r := st.refused("game.startShip", "hut", at(lake, "hut")); !strings.Contains(r.Common.Message, "show Wren a raft first") {
		t.Errorf("a hut too soon: %q", r.Common.Message)
	}
	st.ok("game.startShip", "raft", at(lake, "raft"))
	st.ok("game.placeBlock", "raft", obj{"index": 0})
	if r := st.refused("game.handIn", "raft", obj{"contract": "first-flight"}); !strings.Contains(r.Common.Message, "no contract") {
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
	if r := st.refused("game.craft", "hut", obj{"item": "drill"}); !strings.Contains(r.Common.Message, "the hut has no field bench") {
		t.Errorf("crafting in a hut: %q", r.Common.Message)
	}
	st.ok("game.flyShip", "raft", obj{"x": 0, "y": 105, "z": 5, "q": []float64{0, 0, 0, 1}, "pilot": true})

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
// until what they are about is a game's too. Take one out as its turn
// comes; never add one.
var namesLeft = map[string][]string{
	"cmd-game-salvage": {"skiff"}, // the wrecks are skiffs
}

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
	for _, id := range []string{"bay", "pad", "tower", "shipyard"} {
		delete(names, id) // what a design can be, whatever it is called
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
