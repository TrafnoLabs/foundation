package story_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game/story"
)

func TestMaps(t *testing.T) {
	more := map[string]string{
		"lore/ann.json":    `{"id":"ann","title":"Ann","kind":"person"}`,
		"lore/green.json":  `{"id":"green","title":"The green","kind":"place","text":"Where the fair is.","areas":["green"]}`,
		"lore/secret.json": `{"id":"secret","title":"The cellar","kind":"place","differs":"Under the green."}`,
	}
	good := `{"id":"world","title":"The county","width":120,"style":"ink","speeds":{"foot":30,"horse":50},"journeys":true,"horse":"apple","pins":{"green":{"at":[0.5,0.4]},"secret":{"at":[0.51,0.41]}},"lines":[{"line":"road","points":[[0.1,0.1],[0.5,0.4]]}],"regions":[{"name":"The fens","at":[0.2,0.2],"size":0.3}],"entry":"31","seen":"ab"}`
	with := func(m string) map[string]string {
		out := map[string]string{"maps/world.json": m}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	p, err := story.Load(files(with(good)))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ was, now, says string }{
		{`"title":"The county",`, ``, "it needs a title and a style"},
		{`"ink"`, `"crayon"`, "it needs a title and a style"},
		{`"width":120`, `"width":0`, "width is how many km"},
		{`"foot":30`, `"foot":0`, "speeds says"},
		{`"green":{"at":[0.5,0.4]}`, `"moon":{"at":[0.5,0.4]}`, `there is no lore "moon" to pin`},
		{`"at":[0.5,0.4]`, `"at":[0.5,0.9]`, `the pin of "green" is off the map`},
		{`"horse":"apple"`, `"horse":"pony"`, `there is no item "pony"`},
		{`"width"`, `"of":"moon","width"`, `there is no lore "moon"`},
		{`"width"`, `"land":"QUJD","width"`, "land is 6912 bytes in base64"},
		{`"line":"road"`, `"line":"canal"`, "a line is a river, a road or a border"},
	} {
		if _, err := story.Load(files(with(strings.Replace(good, c.was, c.now, 1)))); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s for %s\n got %v\nwant %s", c.now, c.was, err, c.says)
		}
	}
	twice := with(good)
	twice["maps/other.json"] = strings.Replace(strings.Replace(good, `"id":"world"`, `"id":"other"`, 1), `"entry":"31"`, `"entry":"32"`, 1)
	if _, err := story.Load(files(twice)); err == nil || !strings.Contains(err.Error(), "is a map of the same") {
		t.Errorf("two maps of the world: %v", err)
	}

	raw, _ := json.Marshal(p.Played())
	for _, not := range []string{"secret", "cellar", `"entry"`, `"seen"`} {
		if strings.Contains(string(raw), not) {
			t.Errorf("a player gets %q", not)
		}
	}
	if m := p.Played().Maps["world"]; m == nil || m.Pins["green"] == nil || !m.Journeys {
		t.Errorf("a player gets the map %+v", m)
	}
	if p.Maps["world"].Pins["secret"] == nil {
		t.Error("the game itself lost a pin")
	}
}
