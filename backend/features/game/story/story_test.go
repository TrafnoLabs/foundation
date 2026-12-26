package story_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// What the server and the browser must agree on (Condition.test.ts reads the same file)
func TestConditions(t *testing.T) {
	raw, err := os.ReadFile("testdata/conditions.json")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		States map[string]story.State
		Cases  []struct {
			When  string
			Holds []string
		}
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	for _, c := range d.Cases {
		cond, err := story.Compile(c.When)
		if c.Holds == nil {
			if err == nil {
				t.Errorf("%q was not refused", c.When)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.When, err)
			continue
		}
		for name, s := range d.States {
			if got := cond.Holds(s); got != slices.Contains(c.Holds, name) {
				t.Errorf("%q of %s: %v", c.When, name, got)
			}
		}
	}
}

func files(changes map[string]string) fstest.MapFS {
	all := map[string]string{
		"game.json":                `{"id":"small","title":"Small","format":1}`,
		"story/lines/main.json":    `{"id":"main","title":"Main","main":true,"steps":["wake","walk","talk"]}`,
		"story/steps/wake.json":    `{"id":"wake","title":"Wake","how":"Open your eyes."}`,
		"story/steps/walk.json":    `{"id":"walk","title":"Walk","how":"Go out.","gives":{"apple":1}}`,
		"story/steps/talk.json":    `{"id":"talk","title":"Talk","how":"Say hello.","ready":"done.walk && items.apple >= 1","spends":{"apple":1}}`,
		"story/scenes/end.json":    `{"id":"end","kind":"captions","title":"End","every":7,"lines":["Goodbye."],"step":"talk"}`,
		"items/apple.json":         `{"id":"apple","title":"Apple"}`,
		"dialogues/baker.json":     `{"id":"baker","title":"Baker","description":"","speaker":"Baker","start":"a","nodes":{"a":{"text":"Hello","choices":[{"text":"Hello","end":true}]}},"reaches":"talk"}`,
		"dialogues/baker-two.json": `{"id":"baker-two","title":"Baker","description":"","speaker":"Baker","start":"a","nodes":{"a":{"text":"Again","choices":[{"text":"Yes","end":true}]}},"for":"baker","when":"done.talk"}`,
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

func TestLoad(t *testing.T) {
	p, err := story.Load(files(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.StepIDs(), []string{"wake", "walk", "talk"}) || p.Steps["walk"].Gives["apple"] != 1 {
		t.Fatalf("%+v", p)
	}
	side := `{"id":"aside","title":"Aside","steps":["rest"]}`
	p, err = story.Load(files(map[string]string{"story/lines/aside.json": side, "story/steps/rest.json": `{"id":"rest","title":"Rest","how":"Sit."}`}))
	if err != nil || !slices.Equal(p.StepIDs(), []string{"wake", "walk", "talk", "rest"}) {
		t.Fatalf("the main line comes first: %v %v", p, err)
	}
}

// A package with something wrong is refused, naming the file
func TestLoadRefuses(t *testing.T) {
	step := func(id, more string) string {
		return `{"id":"` + id + `","title":"A step","how":"Do it."` + more + `}`
	}
	for _, c := range []struct{ file, content, says string }{
		{"dialogues/baker.json", "", `dialogues/baker-two.json: there is no dialogue "baker"`},
		{"story/steps/walk.json", step("walk", `,"gives":{"pear":1}`), `story/steps/walk.json: there is no item "pear"`},
		{"story/steps/walk.json", step("walk", `,"ready":"items.pear > 0"`), `story/steps/walk.json: "items.pear > 0" reads an item "pear"`},
		{"story/steps/walk.json", step("walk", `,"ready":"!done.dance"`), `story/steps/walk.json: "!done.dance" reads a step "dance"`},
		{"story/steps/walk.json", step("walk", `,"ready":"done.walk"`), "story/steps/walk.json: the step waits for itself"},
		// wake waits for talk, which waits for walk, which follows wake
		{"story/steps/wake.json", step("wake", `,"ready":"done.talk"`), "the step waits for itself (talk, which waits for walk, which waits for wake, which waits for talk)"},
		{"story/steps/walk.json", step("walk", `,"ready":"now() > 1"`), `story/steps/walk.json: "now() > 1"`},
		{"story/steps/walk.json", step("walk", `,"speed":2`), `story/steps/walk.json: json: unknown field "speed"`},
		{"story/steps/walk.json", step("run", ""), `story/steps/walk.json: its id is "run"`},
		{"story/steps/walk.json", "", `story/lines/main.json: there is no step "walk"`},
		{"story/steps/hop.json", step("hop", ""), "story/steps/hop.json: the step is in no line"},
		{"story/steps/notes.txt", "x", "story/steps/notes.txt: only .json files"},
		{"story/lines/main.json", `{"id":"main","title":"Main","steps":["wake","walk","talk"]}`, "one line must be the main one"},
		{"story/scenes/end.json", `{"id":"end","kind":"captions","title":"End","every":7,"lines":["Goodbye."],"step":"leave"}`, `story/scenes/end.json: there is no step "leave"`},
		{"story/scenes/end.json", `{"id":"end","kind":"film","title":"End"}`, `story/scenes/end.json: there is no kind of scene "film"`},
		{"dialogues/baker.json", `{"id":"baker","title":"","description":"","speaker":"","start":"b","nodes":{}}`, `dialogues/baker.json: its start "b" is not a node`},
		{"items/apple.json", `{"id":"apple","title":"Apple","color":"red"}`, `items/apple.json: "red" is not a color`},
		{"game.json", `{"id":"small","title":"Small","format":2}`, "game.json: its format is 2"},
		{"game.json", "", "game.json: the file is missing"},
	} {
		_, err := story.Load(files(map[string]string{c.file: c.content}))
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s %s\n got %v\nwant %s", c.file, c.content, err, c.says)
		}
	}
}
