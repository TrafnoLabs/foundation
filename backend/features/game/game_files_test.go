package game_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

type files = map[string]json.RawMessage

func (st *stack) files(id string) files {
	st.t.Helper()
	for _, projector := range []string{game.GamesProjector, game.PartsProjector, game.AreasProjector} {
		if err := st.p.Settle(st.t.Context(), 1, projector); err != nil {
			st.t.Fatal(err)
		}
	}
	w, err := game.ReadGame(st.t.Context(), st.p, 1, id)
	if err != nil || w == nil {
		st.t.Fatalf("no game %s: %v", id, err)
	}
	if w.Areas, err = game.AreasOf(st.t.Context(), st.p, 1, id); err != nil {
		st.t.Fatal(err)
	}
	return w.Paths()
}

func sampleFiles(t *testing.T) files {
	t.Helper()
	out, err := story.ReadPaths(os.DirFS("packages/sample"))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func same(t *testing.T, got, want files) {
	t.Helper()
	for path, v := range want {
		if string(got[path]) != string(v) && path != story.GameFile {
			t.Errorf("%s is\n%s\nnot\n%s", path, got[path], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d files, not %d", len(got), len(want))
	}
}

// A game made of files gives them back, and is changed by them in one
// commit; the same again commits nothing
func TestGameOfFiles(t *testing.T) {
	st := newStack(t)
	want := sampleFiles(t)
	res := st.ok("game.create", "", obj{"title": "The sample", "files": want})
	if res.Target != "sample" {
		t.Errorf("made as %q", res.Target)
	}
	same(t, st.files("sample"), want)
	st.refused("game.create", "", obj{"title": "Again", "files": want})

	// Nothing differs: nothing is written
	if c := story.Changes(st.files("sample"), want); len(c) != 1 || c[story.GameFile] == nil {
		// the title was given another
		t.Errorf("what differs is %v", c)
	}
	st.ok("game.putFiles", "sample", obj{"files": want, "whole": true})
	if c := story.Changes(st.files("sample"), want); len(c) != 0 {
		t.Errorf("what still differs is %v", c)
	}
	var g game.Game
	st.read(game.GamesProjector, "game.sample", 0, &g)
	before := g.Version
	st.ok("game.putFiles", "sample", obj{"files": want, "whole": true})
	if st.read(game.GamesProjector, "game.sample", 0, &g); g.Version != before {
		t.Errorf("the same files made version %d of %d", g.Version, before)
	}

	// A wrong file changes nothing and is named; so does what leaves the
	// game not whole, when it must be
	for _, c := range []struct {
		files obj
		whole bool
		says  string
	}{
		{obj{"items/rope.json": obj{"id": "rope", "title": "A rope"}, "items/mint.json": obj{"id": "mint", "titel": "Mint"}}, false, "items/mint.json"},
		{obj{"items/../rope.json": obj{"id": "rope"}}, false, "no such file"},
		{obj{"design/notes.json": obj{}}, false, "no such file"},
		{obj{"rules.json": nil}, true, "rules.json"},
		{obj{"areas/mill.json": nil}, true, "mill"},
	} {
		if r := st.refused("game.putFiles", "sample", obj{"files": c.files, "whole": c.whole}); !strings.Contains(r.Common.Message, c.says) {
			t.Errorf("%v: refused with %q", c.files, r.Common.Message)
		}
	}
	same(t, st.files("sample"), want)
	bad := sampleFiles(t)
	delete(bad, "play.json")
	bad[story.GameFile] = json.RawMessage(`{"id":"other","title":"Other","format":1}`)
	if r := st.refused("game.create", "", obj{"title": "Other", "files": bad}); !strings.Contains(r.Common.Message, "play.json") {
		t.Errorf("refused with %q", r.Common.Message)
	}
}

// An area's file is the area as it stands, and putting one there lays it
// out, whatever was done to games at random
func TestAreasOfFiles(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Mill", "from": "sample"})
	st.ok("game.layOutAreas", "mill", obj{})
	if c := story.Changes(st.files("mill"), sampleFiles(t)); len(c) != 1 {
		t.Errorf("only laid out, it differs in %v", c)
	}
	farm := st.ok("game.createArea", "", obj{"name": "Farm"}).Target
	rnd := rand.New(rand.NewPCG(393, 3))
	for round := range 6 {
		before := st.files("mill")
		// Somebody works on an area and on parts
		for range 5 {
			i := rnd.IntN(1000)
			switch rnd.IntN(4) {
			case 0:
				st.send(1, "game.placePiece", "mill_mill", obj{"piece": "tree", "x": rnd.IntN(6), "z": rnd.IntN(6), "rot": rnd.IntN(4)})
			case 1:
				st.send(1, "game.placeNpc", "mill_mill", obj{"name": fmt.Sprintf("N%d", i), "x": rnd.Float64() * 20, "z": rnd.Float64() * 20, "facing": rnd.Float64()})
			case 2:
				st.ok("game.putPart", "", obj{"game": "mill", "kind": "item", "id": fmt.Sprintf("thing%d", i), "value": obj{"title": "A thing <&> “quoted”"}})
			case 3:
				st.ok("game.linkDoor", "mill_mill", obj{"id": "sign", "area": []string{"", "mill_spare"}[i%2]})
			}
		}
		// Written, read into another game and written again: the same bytes
		after := st.files("mill")
		into := files{}
		for path, v := range after {
			into[path] = v
		}
		into[story.GameFile] = json.RawMessage(fmt.Sprintf(`{"id":"copy-%d","title":"Mill","format":1}`, round))
		copy := st.ok("game.create", "", obj{"title": "Mill", "files": into}).Target
		same(t, st.files(copy), after)
		st.ok("game.layOutAreas", copy, obj{})
		same(t, st.files(copy), after)
		// The files from before put it back as it was
		st.ok("game.putFiles", "mill", obj{"files": story.Changes(after, before), "whole": true})
		same(t, st.files("mill"), before)
	}
	// A door out of the game is in no file, and is not lost by them
	res := st.ok("game.linkDoor", "mill_mill", obj{"id": "sign", "area": farm})
	was := st.area("mill_mill", res.Seq)
	now := st.files("mill")
	var v story.Area
	_ = json.Unmarshal(now["areas/mill.json"], &v)
	v.Layout.People = v.Layout.People[:1]
	raw, _ := json.Marshal(v)
	res = st.ok("game.putFiles", "mill", obj{"files": files{"areas/mill.json": raw}})
	if a := st.area("mill_mill", res.Seq); a.Pieces["sign"].Link != farm || len(a.Npcs) != 1 || a.Version != was.Version+1 {
		t.Errorf("laid out anew: %+v", a)
	}
	// What does not fit names its file
	v.Layout.Width = 1
	raw, _ = json.Marshal(v)
	st.refused("game.putFiles", "mill", obj{"files": files{"areas/mill.json": raw}})
}
