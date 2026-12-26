package game_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/live"
)

func (st *stack) area(id string, seq uint64) game.GameArea {
	st.t.Helper()
	var a game.GameArea
	if !st.read(game.AreasProjector, game.AreaType+"."+id, seq, &a) {
		st.t.Fatalf("there is no area %s", id)
	}
	return a
}

// A game's areas are laid out at once, its doors leading to each other;
// what is there already stays
func TestLayOutAreas(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Mill", "from": "sample"})
	res := st.ok("game.layOutAreas", "mill", obj{})
	mill := st.area("mill_mill", res.Seq)
	spare := st.area("mill_spare", res.Seq)
	if mill.Game != "mill" || mill.Part != "mill" || mill.Name != "The mill" || mill.Pieces["sign"].Link != "mill_spare" || len(mill.Npcs) != 2 {
		t.Fatalf("the mill is %+v", mill)
	}
	back := false
	for _, p := range spare.Pieces {
		back = back || p.Link == "mill_mill"
	}
	if !back {
		t.Errorf("no door leads back: %+v", spare.Pieces)
	}
	// Again makes nothing
	st.ok("game.layOutAreas", "mill", obj{})
	if n := st.area("mill_mill", 0).Version; n != mill.Version {
		t.Errorf("laid out again: version %d", n)
	}
	// One deleted is brought back as it was, and a door that leads nowhere led on
	st.ok("game.setArea", "mill_spare", obj{"name": "Under the eaves"})
	st.ok("game.deleteArea", "mill_spare", obj{})
	st.ok("game.linkDoor", "mill_mill", obj{"id": "sign", "area": ""})
	res = st.ok("game.layOutAreas", "mill", obj{})
	if a := st.area("mill_spare", res.Seq); a.Deleted || a.Name != "Under the eaves" {
		t.Errorf("brought back as %+v", a)
	}
	if a := st.area("mill_mill", res.Seq); a.Pieces["sign"].Link != "mill_spare" {
		t.Errorf("the sign leads to %q", a.Pieces["sign"].Link)
	}

	// An area made by hand is the game's where it says so
	st.ok("game.create", "", obj{"title": "Barn", "from": "sample"})
	hand := st.ok("game.createArea", "", obj{"name": "My mill", "game": "barn", "part": "mill"}).Target
	res = st.ok("game.layOutAreas", "barn", obj{})
	back = false
	for _, p := range st.area("barn_spare", res.Seq).Pieces {
		back = back || p.Link == hand
	}
	if !back {
		t.Error("no door leads to the area made by hand")
	}

	// What does not fit is said, by its area
	st.ok("game.create", "", obj{"title": "Shed", "from": "sample"})
	st.ok("game.changePart", "", obj{"game": "shed", "kind": "area", "id": "mill", "set": obj{"layout": obj{"width": 2}}})
	if r := st.refused("game.layOutAreas", "shed", obj{}); !strings.Contains(r.Common.Message, `area "mill"`) {
		t.Errorf("refused with %q", r.Common.Message)
	}
	st.ok("game.create", "", obj{"title": "Empty"})
	st.refused("game.layOutAreas", "empty", obj{})
	st.refused("game.layOutAreas", "nowhere", obj{})
}

func TestAreaInGame(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Mill", "from": "sample"})
	st.refused("game.createArea", "", obj{"name": "A", "game": "barn"})
	st.refused("game.createArea", "", obj{"name": "A", "part": "mill"})
	st.refused("game.createArea", "", obj{"name": "A", "game": "mill", "part": "cellar"})
	id := st.ok("game.createArea", "", obj{"name": "A"}).Target
	res := st.ok("game.setArea", id, obj{"game": "mill", "part": "mill"})
	if a := st.area(id, res.Seq); a.Game != "mill" || a.Part != "mill" {
		t.Fatalf("the area is %+v", a)
	}
	said := st.ok("game.putPart", "", obj{"game": "mill", "kind": "dialogue", "id": "baker", "value": obj{
		"title": "The baker", "speaker": "The baker", "start": "greet",
		"nodes": obj{"greet": obj{"text": "Bread?", "choices": []obj{{"text": "No.", "end": true}}}},
	}})
	st.whole("mill", said.Seq, "mill_dialogue_baker")
	// What people say is the game's there, the built-in story's elsewhere
	st.ok("game.placeNpc", id, obj{"name": "Tamsin", "x": 5, "z": 5, "dialogue": "miller"})
	st.ok("game.placeNpc", id, obj{"name": "The baker", "x": 5, "z": 5, "dialogue": "baker"})
	st.refused("game.placeNpc", id, obj{"name": "Nobody", "x": 5, "z": 5, "dialogue": "nobody"})
	res = st.ok("game.setArea", id, obj{"game": ""})
	if a := st.area(id, res.Seq); a.Game != "" || a.Part != "" {
		t.Fatalf("taken out, the area is %+v", a)
	}
	st.refused("game.placeNpc", id, obj{"name": "The baker", "x": 5, "z": 5, "dialogue": "baker"})
	st.ok("game.placeNpc", id, obj{"name": "Tamsin", "x": 5, "z": 5, "dialogue": "miller"})
}

// A game's own steps are reached in its areas, and what one gives is what
// the game said when it was reached
func TestPlaceInGame(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Mill"})
	st.ok("game.putPart", "", obj{"game": "mill", "kind": "item", "id": "rope", "value": obj{"title": "A rope"}})
	put := st.ok("game.changePart", "", obj{"game": "mill", "kind": "step", "id": "arrive", "set": obj{"gives": obj{"rope": 2}}})
	st.whole("mill", put.Seq, "mill_step_arrive")
	id := st.ok("game.createArea", "", obj{"name": "Yard", "game": "mill"}).Target
	other := st.ok("game.createArea", "", obj{"name": "Farm"}).Target
	at := func(step string) obj { return obj{"step": step, "area": id, "x": 5, "z": 5} }
	st.refused("game.reachStory", id, at("miller"))
	st.ok("game.reachStory", id, at("arrive"))
	change := st.ok("game.changePart", "", obj{"game": "mill", "kind": "step", "id": "arrive", "set": obj{"gives": obj{"rope": 9}}})
	st.whole("mill", change.Seq, "mill_step_arrive")
	res := st.ok("game.reachStory", id, at("arrive"))
	var p game.StoryPlace
	if !st.read(game.StoriesProjector, game.PackKey(id, 1), res.Seq, &p) || p.Items["rope"] != 2 || !p.Done["arrive"] {
		t.Fatalf("the place is %+v", p)
	}
	// The built-in story is still played where there is no game
	st.ok("game.reachStory", other, obj{"step": "miller", "area": other, "x": 5, "z": 5})
}

// A place saved before events said what a step gives keeps the step
func TestPlaceSavedBefore(t *testing.T) {
	st := newStack(t)
	for _, p := range live.Projectors.All(st.reg) {
		if p.ID != game.StoriesProjector {
			continue
		}
		out, err := p.Fold(live.Fold{Event: live.Event{Type: game.EventReached, UserID: 1, Data: json.RawMessage(`{"step":"fight","area":"a1","x":1,"z":2}`)}})
		var place game.StoryPlace
		if err != nil || json.Unmarshal(out, &place) != nil || !place.Done["fight"] || len(place.Items) != 0 {
			t.Fatalf("folded to %s, %v", out, err)
		}
		return
	}
	t.Fatal("there is no such projector")
}
