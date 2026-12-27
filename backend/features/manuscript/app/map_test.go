package manuscriptapp_test

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/manuscript/worldmap"
)

func (s *stack) atlas(as features.ServiceArgs, book string, more map[string]any) *story.AtlasView {
	s.t.Helper()
	params := map[string]any{"page": book}
	for k, v := range more {
		params[k] = v
	}
	return readStory[story.AtlasView](s, as, story.AtlasQuery, params)
}

// draw runs the tool that draws a map, and gives the map's id.
func (s *stack) draw(inputs cognition.Values) string {
	s.t.Helper()
	out := s.call("fn-manuscript-drawMap", inputs)
	id, _ := out["id"].(string)
	if why, _ := out["error"].(string); why != "" || id == "" {
		s.t.Fatalf("draw: %v", out)
	}
	return id
}

func change(as features.ServiceArgs, s *stack, m string, edits ...worldmap.Edit) bus.Result {
	return s.tryAs(as, "manuscript.map.edit", strconv.FormatUint(features.NewTSID(), 10), map[string]any{"map": m, "edits": edits})
}

func bearingStates(v *story.AtlasView) string {
	var out []string
	for _, b := range v.Bearings {
		out = append(out, b.State+": "+b.Text)
	}
	return strings.Join(out, "\n")
}

// A map drawn from nothing keeps to what the books say of their places, is
// changed by two people at once, and each takes back only what they did
// (forge 81b-5).
func TestTheMap(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "Salt", "volume": volumeID})
	one := s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "Tolland lay two days' ride north of Corrow. Ada left Corrow at dawn."})
	s.made("createSection", cognition.Values{"parent": book, "title": "Two", "markdown": "The Keep, three days' walk from Tolland, had no lamps lit. Ada sat down in it."})
	corrow := s.entry(book, "place", "Corrow", `{"kind":"city"}`)
	s.entry(book, "place", "Tolland", `{"kind":"city"}`)
	keep := s.entry(book, "place", "The Keep", `{"kind":"building"}`)
	hall := s.entry(book, "place", "The long hall", `{"kind":"building","located_in":"`+keep+`"}`)
	ada := s.entry(book, "character", "Ada", `{}`)

	v := s.atlas(s.args(), book, nil)
	if v == nil || v.Map != nil || len(v.Maps) != 0 || !v.Write || len(v.Bearings) != 2 || v.Bearings[0].State != "off" {
		t.Fatalf("with no map: %+v", v)
	}
	m := s.draw(cognition.Values{"project": book, "shape": "coast", "seed": 7.0})
	if m != book {
		t.Errorf("the map of the whole world is %s, not %s", m, book)
	}
	v = s.atlas(s.args(), book, map[string]any{"from": corrow, "to": keep, "who": ada})
	if got := bearingStates(v); got != "holds: Tolland: 2 days on horseback north of Corrow\nholds: The Keep: 3 days on foot from Tolland" {
		t.Errorf("what the books say:\n%s", got)
	}
	if v.Broken != 0 || len(v.Map.Places) != 3 || len(v.Off) != 1 || v.Off[0].ID != hall || v.Off[0].Here || v.Off[0].In != "The Keep" || !strings.HasPrefix(v.Map.SVG, "<svg") || v.Map.Title != "Salt" {
		t.Errorf("the map: %d broken, places %+v, off %+v", v.Broken, v.Map.Places, v.Off)
	}
	if len(v.Trips) != 3 || !v.Trips[0].Can() || v.Trips[0].Days <= v.Trips[1].Days || !strings.Contains(v.Trips[0].Text, "day") {
		t.Errorf("from Corrow to the Keep: %+v", v.Trips)
	}
	if v.Walk == nil || len(v.Walk.Stops) != 2 || v.Walk.Stops[0].Place.ID != corrow || v.Walk.Stops[1].Place.ID != keep || v.Walk.Lost != 0 {
		t.Errorf("Ada's path: %+v", v.Walk)
	}
	if again := s.call("fn-manuscript-drawMap", cognition.Values{"project": book}); !strings.Contains(again["error"].(string), "there is a map of it already") {
		t.Errorf("a second map of the world: %v", again)
	}

	// Two people; who may only read it changes nothing
	bea, cem := person(77), person(78)
	s.share(77, docs.RoleMember, book)
	s.share(78, docs.RoleGuest, book)
	until(t, "Bea reads the map", func() bool { v := s.atlas(bea, book, nil); return v != nil && v.Map != nil && v.Write })
	at := worldmap.Point{0.1, 0.1}
	if res := change(cem, s, m, worldmap.Edit{Kind: worldmap.EditPlace, Of: []string{keep}, At: &at}); res.Common.Code < 300 {
		t.Error("a reader changed the map")
	}
	if v := s.atlas(cem, book, nil); v == nil || v.Map == nil || v.Write {
		t.Errorf("a reader sees %+v", v)
	}
	if res := change(bea, s, m, worldmap.Edit{Kind: worldmap.EditRegion, Name: "The Marches", At: &at}); res.Common.Code >= 300 {
		t.Fatalf("Bea names a region: %+v", res)
	}
	far := worldmap.Point{0.95, 0.72}
	if res := change(s.args(), s, m, worldmap.Edit{Kind: worldmap.EditPlace, Of: []string{keep}, At: &far}); res.Common.Code >= 300 {
		t.Fatalf("moving the Keep: %+v", res)
	}
	mine, hers := s.atlas(s.args(), book, nil), s.atlas(bea, book, nil)
	if len(mine.Map.Regions) != 1 || mine.Broken != 1 || mine.Bearings[0].State != "broken" || !strings.HasPrefix(mine.Bearings[0].Why, "The map has it") {
		t.Errorf("after both: %d regions, %s", len(mine.Map.Regions), bearingStates(mine))
	}
	if mine.Map.Undo == "" || hers.Map.Undo == "" || mine.Map.Undo == hers.Map.Undo || mine.Map.Redo != "" {
		t.Errorf("undo is %q and %q, redo %q", mine.Map.Undo, hers.Map.Undo, mine.Map.Redo)
	}
	// The journey the text tells of is not the map's, which checking says
	travel := func() []story.Notice {
		return slices.DeleteFunc(s.findings(book).Notices, func(n story.Notice) bool { return n.Kind != "travel" })
	}
	if n := travel(); len(n) != 1 || !strings.Contains(n[0].Message, "three days' walk from Tolland") || !strings.Contains(n[0].Message, "the map has it") || n[0].In.Title != "Two" {
		t.Errorf("notices: %+v", n)
	}
	if res := s.tryAs(bea, "manuscript.map.undo", mine.Map.Undo, map[string]any{}); res.Common.Code < 300 {
		t.Error("Bea took back what is not hers")
	}
	s.do("manuscript.map.undo", mine.Map.Undo, map[string]any{})
	v = s.atlas(s.args(), book, nil)
	if v.Broken != 0 || len(v.Map.Regions) != 1 || v.Map.Undo != "" || v.Map.Redo != mine.Map.Undo || len(travel()) != 0 {
		t.Errorf("after undo: %s, %+v", bearingStates(v), v.Map.Regions)
	}
	s.do("manuscript.map.undo", v.Map.Redo, map[string]any{"redo": true})
	if v = s.atlas(s.args(), book, nil); v.Broken != 1 || v.Map.Redo != "" {
		t.Errorf("after redo: %s", bearingStates(v))
	}

	// Left out on the map, it is no notice either
	if res := change(s.args(), s, m, worldmap.Edit{Kind: worldmap.EditDrop, Of: []string{v.Bearings[0].Key}, On: true}); res.Common.Code >= 300 {
		t.Fatal(res)
	}
	if v = s.atlas(s.args(), book, nil); v.Broken != 0 || !strings.Contains(bearingStates(v), "dropped: The Keep") || len(travel()) != 0 {
		t.Errorf("after leaving it out: %s", bearingStates(v))
	}

	// Drawn again, land and all, with a part of it kept, the places in it stay
	put := func() worldmap.Point {
		v := s.atlas(s.args(), book, nil)
		return v.Map.Places[slices.IndexFunc(v.Map.Places, func(p story.OnMap) bool { return p.ID == corrow })].At
	}
	was := put()
	s.draw(cognition.Values{"project": book, "map": m, "shape": "island", "seed": 3.0, "keep": []any{map[string]any{"at": []any{was[0], was[1]}, "radius": 0.08}}})
	if now := put(); now != was {
		t.Errorf("Corrow was at %v and is at %v", was, now)
	}

	if v = s.atlas(s.args(), book, nil); v.Broken != 0 {
		t.Errorf("drawn again: %s", bearingStates(v))
	}
	// A map inside the map, of the Keep; what is in it goes on that
	inner := s.draw(cognition.Values{"project": book, "place": keep, "shape": "inland"})
	v = s.atlas(s.args(), book, map[string]any{"map": inner})
	if inner != book+"_"+keep || v.Map.ID != inner || len(v.Map.Places) != 1 || v.Map.Places[0].ID != hall || v.Map.Label != "Salt › The Keep" || len(v.Maps) != 2 {
		t.Errorf("inside the Keep: %+v", v.Map)
	}
	if v = s.atlas(s.args(), book, nil); v.Map.Places[slices.IndexFunc(v.Map.Places, func(p story.OnMap) bool { return p.ID == keep })].Inside != inner {
		t.Error("the Keep does not lead to its map")
	}

	// The reader's map has only what was chosen
	if v = s.atlas(s.args(), book, map[string]any{"reader": true}); strings.Contains(v.Map.SVG, "Corrow") || len(v.Map.Places) != 0 || !strings.Contains(v.Map.SVG, "Salt") {
		t.Error("the reader's map shows what was not chosen")
	}
	change(s.args(), s, m, worldmap.Edit{Kind: worldmap.EditReader, Of: []string{corrow}, On: true})
	if v = s.atlas(s.args(), book, map[string]any{"reader": true}); !strings.Contains(v.Map.SVG, "Corrow") || strings.Contains(v.Map.SVG, "Tolland") || strings.Contains(v.Map.SVG, "Marches") {
		t.Error("the reader's map does not show what was chosen")
	}

	// What a check is told of the ways between the places of a scene
	n, _ := cognition.CatalogOf(s.reg).Type(story.SceneToCheckID)
	out, _, err := n.Run(&cognition.Exec{ServiceArgs: s.args()}, cognition.Values{"page": one})
	raw, _ := json.Marshal(out["input"])
	if err != nil || !strings.Contains(string(raw), `"map":["Corrow to Tolland: about`) {
		t.Errorf("a check is told %v (%v)", out["input"].(map[string]any)["map"], err)
	}

	for _, bad := range []worldmap.Edit{{Kind: "burn"}, {Kind: worldmap.EditPlace, Of: []string{keep}, At: &worldmap.Point{2, 0}}, {Kind: worldmap.EditSet, Style: "neon"}} {
		if res := change(s.args(), s, m, bad); res.Common.Code < 300 {
			t.Errorf("%+v was kept", bad)
		}
	}

	// It goes to the trash and back with its page, and for good with it
	s.do("docs.page.trash", book, map[string]any{})
	until(t, "the map is in the trash too", func() bool { return s.record("msMap", m)["trashed"] == true })
	s.do("docs.page.restore", book, map[string]any{})
	until(t, "the map is back", func() bool { return s.record("msMap", m)["trashed"] == false })
}

// Two sentences that cannot both be so are found without a map, with both.
func TestPlacesThatCannotBe(t *testing.T) {
	s := newStack(t)
	book := s.made("createBook", cognition.Values{"title": "Salt", "volume": volumeID})
	s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "Tolland lay two days' ride north of Corrow."})
	s.made("createSection", cognition.Values{"parent": book, "title": "Two", "markdown": "Tolland lay south of Corrow, as everyone knew."})
	s.entry(book, "place", "Corrow", `{}`)
	s.entry(book, "place", "Tolland", `{}`)
	v := s.findings(book)
	if len(v.Notices) != 1 || v.Open != 1 {
		t.Fatalf("notices: %+v", v.Notices)
	}
	n := v.Notices[0]
	if n.Kind != "places" || n.In.Title != "Two" || n.At.Title != "One" || len(n.Says) != 2 || !strings.Contains(n.Message, "south of Corrow") || !strings.Contains(n.Message, "north of Corrow") {
		t.Errorf("it says %+v", n)
	}
	s.do("manuscript.book.notice", book, map[string]any{"key": n.Key, "meant": true})
	if v = s.findings(book); v.Open != 0 || v.Notices[0].State != story.Meant {
		t.Errorf("once meant: %+v", v.Notices)
	}
	if a := s.atlas(s.args(), book, nil); !strings.HasPrefix(bearingStates(a), "clash: Tolland: south of Corrow") || len(a.Bearings[0].With) != 1 || a.Bearings[0].With[0].Scene.Title != "One" {
		t.Errorf("on the map's page: %s", bearingStates(a))
	}
}
