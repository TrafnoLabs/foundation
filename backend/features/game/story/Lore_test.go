package story_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// Lore goes through a file and back; what is wrong with it is refused by
// the name of its file (forge 394b-1)
func TestLore(t *testing.T) {
	good := `{"id":"ann","title":"Ann","kind":"person","text":"She bakes.","known":"done.walk","differs":"Older here.","dialogues":["baker"],"areas":["green"],"places":["pump"],"items":["apple"],"models":["post"],"entry":"12","seen":"ab"}`
	p, err := story.Load(files(map[string]string{"lore/ann.json": good, "lore/bell.json": `{"id":"bell","title":"The bell","kind":"object","differs":"It is cracked.","entry":"13"}`}))
	if err != nil {
		t.Fatal(err)
	}
	if l := p.Lore["ann"]; l == nil || l.Known != "done.walk" || l.Dialogues[0] != "baker" {
		t.Errorf("Ann is %+v", l)
	}
	for _, c := range []struct{ file, content, says string }{
		{"lore/ann.json", `{"id":"ann","kind":"person"}`, "lore/ann.json: it needs a title and a kind"},
		{"lore/ann.json", `{"id":"ann","title":"Ann","kind":"dragon"}`, "lore/ann.json: it needs a title and a kind"},
		{"lore/ann.json", `{"id":"ann","title":"Ann","kind":"person","known":"done.walk"}`, "lore/ann.json: known says when"},
		{"lore/ann.json", `{"id":"ann","title":"Ann","kind":"person","text":"Bakes.","known":"done.dance"}`, `lore/ann.json: "done.dance" reads a step "dance"`},
		{"lore/ann.json", `{"id":"ann","title":"Ann","kind":"person","dialogues":["smith"]}`, `lore/ann.json: there is no dialogue "smith"`},
		{"lore/ann.json", `{"id":"ann","title":"Ann","kind":"person","areas":["moon"]}`, `lore/ann.json: there is no area "moon"`},
	} {
		if _, err := story.Load(files(map[string]string{c.file: c.content})); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s\n got %v\nwant %s", c.content, err, c.says)
		}
	}
	// the lore of a world waits for its goals, which nothing of a story can
	if salt, err := story.Load(os.DirFS("../packages/salt")); err != nil || salt.Lore["gnat"] == nil || salt.Lore["gnat"].Known != "done.build" || salt.Steps["build"].Reached == "" {
		t.Errorf("lore that waits for a goal: %v", err)
	}
	twice := map[string]string{"lore/ann.json": good, "lore/anne.json": strings.Replace(good, `"id":"ann"`, `"id":"anne"`, 1)}
	if _, err := story.Load(files(twice)); err == nil || !strings.Contains(err.Error(), "lore/anne.json: lore/ann.json is the same entry") {
		t.Errorf("two parts for one entry: %v", err)
	}

	// A player gets the words that are for them, and nothing else
	played := p.Played()
	raw, _ := json.Marshal(played)
	for _, not := range []string{"Older here", "cracked", "The bell", `"entry"`, `"seen"`} {
		if strings.Contains(string(raw), not) {
			t.Errorf("a player gets %q", not)
		}
	}
	if played.Lore["ann"] == nil || played.Lore["ann"].Text != "She bakes." {
		t.Errorf("a player gets of Ann %+v", played.Lore["ann"])
	}
	if p.Lore["ann"].Differs == "" || p.Lore["bell"] == nil {
		t.Error("the game itself lost what a player does not get")
	}
}
