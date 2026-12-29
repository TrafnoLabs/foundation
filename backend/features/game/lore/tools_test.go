package gamelore_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// tool calls a tool as a chat round in a workspace does, and gives all a
// model would get of it: the answer, its passages and the error.
func (st *stack) tool(as uint64, name string, args obj) (string, tools.Result, error) {
	st.t.Helper()
	for _, t := range tools.Tools.All(st.reg) {
		if t.ID != name {
			continue
		}
		raw, _ := json.Marshal(args)
		a := user(as)
		a.Meta.Workspace.ID = "work"
		res, err := t.Run(tools.Call{ServiceArgs: a, ID: "c", Name: name, Args: raw})
		all, _ := json.Marshal(res.Content)
		said := string(all) + res.Summary
		for _, s := range res.Segments {
			said += "\n" + s.Title + "\n" + s.Text
		}
		if err != nil {
			said += err.Error()
		}
		return said, res, err
	}
	st.t.Fatalf("there is no tool %s", name)
	return "", tools.Result{}, nil
}

func (st *stack) says(what, said string, has []string, not []string) {
	st.t.Helper()
	for _, w := range has {
		if !strings.Contains(said, w) {
			st.t.Errorf("%s: no %q in %s", what, w, said)
		}
	}
	for _, w := range not {
		if strings.Contains(said, w) {
			st.t.Errorf("%s: %q is in %s", what, w, said)
		}
	}
}

// The sample as a game, without the lore it comes with: each test gives it its own
func (st *stack) mill() {
	st.t.Helper()
	st.ok(1, "", "game.create", "mill", obj{"title": "The mill", "from": "sample"})
	st.bare()
}

func (st *stack) bare() {
	st.t.Helper()
	files, err := filepath.Glob("../packages/sample/lore/*.json")
	if err != nil || len(files) == 0 {
		st.t.Fatalf("the sample's lore: %v %v", files, err)
	}
	for _, f := range files {
		st.ok(1, "", "game.removePart", "mill_lore_"+strings.TrimSuffix(filepath.Base(f), ".json"), obj{"game": "mill", "kind": "lore", "id": strings.TrimSuffix(filepath.Base(f), ".json")})
	}
}

func (st *stack) linked() {
	st.t.Helper()
	st.links = []chronicle.EntryLink{{FromID: 11, ToID: 12, Kind: "keeps", Note: "since the flood", Secret: true}}
	st.mill()
	st.ok(1, "", "game.lore.link", "mill", obj{"project": "harbour"})
	st.ok(1, "", "game.putPart", "mill_lore_mara", part("mara", obj{"title": "The ferrywoman", "kind": "person", "dialogues": []string{"miller"}, "differs": "She is deaf here.", "entry": "11"}))
	st.ok(1, "", "game.putPart", "mill_lore_wind", part("wind", obj{"title": "The wind", "kind": "rule", "text": "It never blows from the north."}))
}

func TestReadLore(t *testing.T) {
	st := newStack(t)
	st.linked()

	said, res, err := st.tool(1, gamelore.ReadTool, obj{"game": "mill"})
	if err != nil {
		t.Fatal(err)
	}
	st.says("the list", said, []string{"The ferrywoman (person, lore part mara, entry 11)", "The slip (place, entry 12, not in the game)", "The wind (rule, lore part wind)", `"count":3`}, []string{"Somebody proposed", "leftOut"})
	if at := res.Segments[0].Location; at.Entity != "docsPage" || at.RecordID != "harbour" {
		t.Errorf("the list does not say what story it drew on: %+v", at)
	}

	said, res, err = st.tool(1, gamelore.ReadTool, obj{"game": "mill", "find": "who keeps a ferry?"})
	if err != nil || len(res.Segments) == 0 || res.Segments[0].Location.EntryID != 11 || res.Segments[0].Location.Link != "workbench:msEntry/11" {
		t.Fatalf("the ferry: %v %+v", err, res.Segments)
	}
	st.says("found", said, []string{"She keeps the ferry.", "She is deaf here.", "Dialogues: miller", "Mara keeps The slip (since the flood) [a secret", "The player reads nothing of it."}, nil)

	_, res, err = st.tool(1, gamelore.ReadTool, obj{"game": "mill", "id": "wind"})
	if err != nil || len(res.Segments) != 1 || res.Segments[0].Location.Link != "workbench:gamePart/mill_lore_wind" {
		t.Errorf("the wind: %v %+v", err, res.Segments)
	}
	if _, _, err = st.tool(1, gamelore.ReadTool, obj{"game": "mill", "id": "nobody"}); err == nil || !strings.Contains(err.Error(), `no "nobody"`) {
		t.Errorf("somebody who is not there: %v", err)
	}

	// Who may not read the story gets the game's side alone
	said, _, _ = st.tool(2, gamelore.ReadTool, obj{"game": "mill", "find": "ferrywoman ferry slip"})
	st.says("Ben", said, []string{"She is deaf here.", "may not read"}, []string{"Mara", "keeps the ferry", "slip", "The harbour"})

	// Closed to AI, for its author too
	chronicle.SetProjectClosed(func(context.Context, uint64, string) (bool, error) { return true, nil })
	t.Cleanup(func() { chronicle.SetProjectClosed(nil) })
	for _, args := range []obj{{}, {"find": "Mara ferry slip"}, {"id": "11"}, {"id": "mara"}, {"id": "12"}} {
		args["game"] = "mill"
		said, _, _ = st.tool(1, gamelore.ReadTool, args)
		st.says("closed", said, nil, []string{"Mara", "keeps the ferry", "The slip", "Where the ferry lands", "The harbour", "since the flood"})
	}
	said, _, _ = st.tool(1, gamelore.ReadTool, obj{"game": "mill"})
	st.says("closed", said, []string{"closed to AI by its author", "The ferrywoman"}, nil)
	said, _, _ = st.tool(1, gamelore.CheckTool, obj{"game": "mill"})
	st.says("the check of a closed one", said, []string{"closed to AI"}, []string{"Mara", "The harbour"})
}

// What is switched off in the workspace is given to no model, on neither
// side, and the answer says that something was left out.
func TestLoreSwitchedOff(t *testing.T) {
	st := newStack(t)
	st.linked()
	off := map[uint64]bool{11: true, 12: true} // the slip, and Mara under it
	chronicle.SetSwitched(func(features.ServiceArgs) (map[uint64]bool, error) { return off, nil })
	t.Cleanup(func() { chronicle.SetSwitched(nil) })
	none := []string{"Mara", "ferrywoman", "deaf", "slip", "keeps the ferry", "since the flood"}
	for _, args := range []obj{{}, {"find": "Mara ferrywoman slip"}, {"id": "11"}, {"id": "mara"}, {"id": "12"}} {
		args["game"] = "mill"
		said, _, _ := st.tool(1, gamelore.ReadTool, args)
		st.says("off", said, nil, none)
		if args["id"] != nil && !strings.Contains(said, "switched off in this workspace") {
			t.Errorf("%v does not say why: %s", args["id"], said)
		}
	}
	said, _, _ := st.tool(1, gamelore.ReadTool, obj{"game": "mill"})
	st.says("off", said, []string{`"leftOut":2`, "The wind"}, nil)
	said, _, _ = st.tool(1, "game.describe", obj{"game": "mill"})
	st.says("described", said, []string{"1 lore or map parts", `"wind"`}, []string{`"mara"`})
	if said, _, err := st.tool(1, "game.readPart", obj{"game": "mill", "kind": "lore", "id": "mara"}); err == nil || strings.Contains(said, "deaf") {
		t.Errorf("the part itself: %v %s", err, said)
	}
	// Only Mara: the slip is told of without her
	off = map[uint64]bool{11: true}
	said, _, _ = st.tool(1, gamelore.ReadTool, obj{"game": "mill", "id": "12"})
	st.says("without her", said, []string{"Where the ferry lands."}, []string{"Mara", "since the flood"})
	// On again
	off = nil
	said, _, _ = st.tool(1, gamelore.ReadTool, obj{"game": "mill"})
	st.says("on", said, []string{"The ferrywoman", "The slip"}, []string{"leftOut"})
	// It cannot be told: nothing is given
	chronicle.SetSwitched(func(features.ServiceArgs) (map[uint64]bool, error) { return nil, context.DeadlineExceeded })
	if said, _, err := st.tool(1, gamelore.ReadTool, obj{"game": "mill"}); err == nil {
		t.Errorf("given all the same: %s", said)
	}
}

func TestCheckLore(t *testing.T) {
	st := newStack(t)
	st.links = nil
	st.ok(1, "", "game.create", "mill", obj{"title": "The mill", "from": "sample"})
	st.ok(1, "", "game.lore.link", "mill", obj{"project": "harbour"})
	put := func(id string, v obj) { t.Helper(); st.ok(1, "", "game.putPart", "mill_lore_"+id, part(id, v)) }
	found := func(what string, want ...string) {
		t.Helper()
		_, res, err := st.tool(1, gamelore.CheckTool, obj{"game": "mill"})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range res.Segments {
			got = strings.Split(strings.ReplaceAll(s.Text, "- ", ""), "\n")
		}
		if len(got) != len(want) {
			t.Fatalf("%s: found %q, want %q", what, got, want)
		}
		for i := range want {
			if !strings.Contains(got[i], want[i]) {
				t.Errorf("%s: found %q, want %q", what, got[i], want[i])
			}
		}
	}
	found("the sample as it comes")
	st.bare()
	found("a game with no lore")

	// Nothing of somebody; a society needs nothing, and one who is read of is there
	put("mara", obj{"title": "Mara", "kind": "person", "entry": "11"})
	put("guild", obj{"title": "The Guild", "kind": "society"})
	put("oren", obj{"title": "Oren", "kind": "person", "text": "He built the wheel."})
	found("nobody of the game", "Nothing of Mara is in the game")
	put("mara", obj{"title": "Mara", "kind": "person", "entry": "11", "dialogues": []string{"miller"}})
	found("she talks")

	// Named before she is known: from the start, and at a step before
	put("mara", obj{"title": "Mara", "kind": "person", "entry": "11", "text": "She rows.", "known": `done.fight`})
	put("oren", obj{"title": "Oren", "kind": "person", "text": "He built the wheel for Mara."})
	found("from the start", "What the player reads of Oren names Mara before")
	put("oren", obj{"title": "Oren", "kind": "person", "text": "He built the wheel for Mara.", "known": "done.shed"})
	found("too early", "of Oren names Mara")
	put("oren", obj{"title": "Oren", "kind": "person", "text": "He built the wheel for Mara.", "known": "done.road"})
	found("the fight comes before the road")
	put("oren", obj{"title": "Oren", "kind": "person", "text": "He built the wheel for Marabel.", "known": ""})
	found("another who begins alike")
	put("oren", obj{"title": "Oren", "kind": "person", "text": "He built the wheel for Mara, day by day.", "known": "done.fight and day > 1"})
	found("known at the same step")

	// Nearly a name, and not what begins a sentence, a plural or a name there is
	say := func(text string) {
		t.Helper()
		st.ok(1, "", "game.changePart", "mill_dialogue_miller", obj{"game": "mill", "kind": "dialogue", "id": "miller", "set": obj{"nodes": obj{"greet": obj{"text": text, "choices": []obj{{"text": "Yes.", "end": true}}}}}})
	}
	say("Ask Marah, or Mara's boy.")
	found("Marah", "“Marah” in the dialogue Tamsin is nearly Mara")
	for _, fine := range []string{"Marah. That is all.", "There are two Maras here.", "Ask Tamsin Reed or Mara.", "Ask Marcus.", "It was a marah."} {
		say(fine)
		found(fine)
	}
	// The page has the same
	w := st.watch(1, "")
	say("Ask Marah.")
	st.until(w, "the page names it", func(v gamelore.View) bool { return len(v.Notices) == 1 && v.Notices[0].Rule == gamelore.NoticeSpelled })
}
