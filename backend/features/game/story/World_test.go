package story_test

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// raft is a world alone: no steps, no rules, no play.
func raft(changes map[string]string) fstest.MapFS {
	all := map[string]string{
		"game.json":           `{"id":"raft","title":"Raft","format":1}`,
		"world.json":          `{"outpost":{"name":"Wren","title":"The jetty","contracts":["seen"]}}`,
		"blocks/tiller.json":  `{"id":"tiller","title":"Tiller","mass":20,"color":"#aa7744","does":"seat"}`,
		"blocks/log.json":     `{"id":"log","title":"Log","mass":80,"color":"#775533","cost":{"rope":1}}`,
		"designs/raft.json":   `{"id":"raft","title":"Raft","blockSize":1,"blocks":[{"type":"log","at":[0,0,0]},{"type":"tiller","at":[0,1,0]}]}`,
		"materials/reed.json": `{"id":"reed","title":"Reed","kind":"vein","order":1,"color":"#88aa44","found":{"moon":0.1}}`,
		"materials/rope.json": `{"id":"rope","title":"Rope","many":"ropes","kind":"part","order":2}`,
		"tools/knife.json":    `{"id":"knife","title":"Reed knife","line":"It cuts reeds.","digs":{"bite":1,"every":0.5,"power":1}}`,
		"recipes/knife.json":  `{"id":"knife","title":"Reed knife","at":"bench","order":1,"takes":{"reed":1},"tool":"knife"}`,
		"recipes/rope.json":   `{"id":"rope","title":"Rope","at":"forge","order":1,"takes":{"reed":1},"gives":{"rope":4},"load":"reed","seconds":20,"plain":true}`,
		"contracts/seen.json": `{"id":"seen","title":"Seen","skill":"piloting","xp":10,"needs":{"complete":true},"design":"raft"}`,
	}
	for name, v := range changes {
		all[name] = v
		if v == "" {
			delete(all, name)
		}
	}
	out := fstest.MapFS{}
	for name, v := range all {
		out[name] = &fstest.MapFile{Data: []byte(v)}
	}
	return out
}

func TestWorldAlone(t *testing.T) {
	p, err := story.Load(raft(nil))
	if err != nil {
		t.Fatal(err)
	}
	if p.Designs["raft"] == nil || p.Contracts["seen"] == nil || p.Rules != nil || p.Play != nil {
		t.Fatalf("%+v", p)
	}
	if _, err := story.Load(os.DirFS("../packages/salt")); err != nil {
		t.Fatal(err)
	}
	for says, change := range map[string]map[string]string{
		"designs/raft.json: blocks 0":     {"blocks/log.json": ""},
		"one block that is its seat":      {"designs/raft.json": `{"id":"raft","title":"Raft","blockSize":1,"blocks":[{"type":"log","at":[0,0,0]}]}`},
		"two blocks at":                   {"designs/raft.json": `{"id":"raft","title":"Raft","blockSize":1,"blocks":[{"type":"log","at":[0,0,0]},{"type":"tiller","at":[0,0,0]}]}`},
		"a building has no seat":          {"designs/raft.json": `{"id":"raft","title":"Raft","blockSize":1,"static":true,"blocks":[{"type":"tiller","at":[0,0,0]}]}`},
		"does not offer it":               {"world.json": `{"outpost":{"name":"Wren","title":"The jetty","contracts":[]}}`},
		"there is no contract":            {"contracts/seen.json": ""},
		"world.json: the file is missing": {"world.json": ""},
		"must be above 0":                 {"blocks/log.json": `{"id":"log","title":"Log","mass":80,"color":"#775533","cost":{"rope":0}}`},
		"contracts/seen.json: ":           {"contracts/seen.json": `{"id":"seen","title":"Seen","skill":"piloting","xp":10,"design":"barge"}`},
		"there is no such material":       {"recipes/rope.json": `{"id":"rope","title":"Rope","at":"forge","order":1,"takes":{"wax":1},"gives":{"rope":4},"load":"wax","seconds":20}`},
		"recipes/knife.json: ":            {"tools/knife.json": ""},
		"carries no ropes":                {"contracts/seen.json": `{"id":"seen","title":"Seen","skill":"piloting","xp":10,"needs":{"hold":{"rope":1}},"design":"raft"}`},
		"carries no Reed":                 {"contracts/seen.json": `{"id":"seen","title":"Seen","skill":"piloting","xp":10,"needs":{"hold":{"reed":1}},"design":"raft"}`},
		"materials/reed.json: ":           {"materials/reed.json": `{"id":"reed","title":"Reed","kind":"mud","order":1}`},
	} {
		if _, err := story.Load(raft(change)); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", says, err)
		}
	}
}

// A world may lead a player through a line of steps and say things its own
// way, without any story.
func TestWorldGoals(t *testing.T) {
	with := func(changes map[string]string) map[string]string {
		all := map[string]string{
			"world.json":              `{"goals":"start","outpost":{"name":"Wren","title":"The jetty","contracts":["seen"]}}`,
			"story/lines/start.json":  `{"id":"start","title":"On the water","steps":["reeds","raft"]}`,
			"story/steps/reeds.json":  `{"id":"reeds","title":"Cut reeds","how":"Hold the left button on them.","reached":"pack.reed + hold.reed > 0"}`,
			"story/steps/raft.json":   `{"id":"raft","title":"Build a raft","how":"Lay it out.","reached":"built.raft || handedIn['seen']"}`,
			"story/scenes/world.json": `{"id":"world","kind":"texts","title":"On foot","texts":{"ate":"You chew a reed."}}`,
		}
		for name, v := range changes {
			all[name] = v
		}
		return all
	}
	p, err := story.Load(raft(with(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.StepIDs()) != 0 {
		t.Errorf("a story could reach the goals %v", p.StepIDs())
	}
	step := func(rest string) map[string]string {
		return map[string]string{"story/steps/raft.json": `{"id":"raft","title":"Build a raft","how":"Lay it out."` + rest + `}`}
	}
	for says, change := range map[string]map[string]string{
		"there is no line":             {"story/lines/start.json": "", "story/steps/reeds.json": "", "story/steps/raft.json": ""},
		"nothing shows it":             {"story/lines/more.json": `{"id":"more","title":"More","steps":["more"]}`, "story/steps/more.json": `{"id":"more","title":"More","how":"Go on."}`},
		"only a step of the line":      {"world.json": `{"outpost":{"name":"Wren","title":"The jetty","contracts":["seen"]}}`},
		"so it needs reached":          step(""),
		"only looked at":               step(`,"reached":"built.raft","says":"Done."`),
		"a design \"barge\"":           step(`,"reached":"built.barge"`),
		"a contract \"unseen\"":        step(`,"reached":"handedIn.unseen"`),
		"a material \"tar\"":           step(`,"reached":"hold.tar > 1"`),
		"nothing called \"dark\"":      step(`,"reached":"dark"`),
		"the engine asks for no text ": {"story/scenes/world.json": `{"id":"world","kind":"texts","title":"On foot","texts":{"drank":"You drink."}}`},
		"no step \"raft\" for it":      {"story/scenes/end.json": `{"id":"end","kind":"pages","title":"End","lines":["Goodbye."],"step":"raft"}`},
	} {
		_, err := story.Load(raft(with(change)))
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", says, err)
		}
	}
}
