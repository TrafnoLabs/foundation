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
		Worlds map[string]story.WorldState
		Goals  []struct {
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
	for _, c := range d.Goals {
		goal, err := story.CompileGoal(c.When)
		if (err != nil) != (c.Holds == nil) {
			t.Errorf("%q: %v", c.When, err)
		}
		if err != nil {
			continue
		}
		for name, s := range d.Worlds {
			if got := goal.Holds(s); got != slices.Contains(c.Holds, name) {
				t.Errorf("%q of %s: %v", c.When, name, got)
			}
		}
	}
}

const rules = `{"clock":{"secondsPerHour":60,"firstNight":0,"startHour":8,"dawn":6,"dusk":20,"wake":7},"moons":{"greater":{"period":30,"offset":0,"dark":0.1,"full":0.9},"lesser":{"period":13,"offset":0,"dark":0.1,"full":0.9},"none":{"greater":0.1,"lesser":0.1}},"hum":{"breathIn":4,"breathOut":6,"chill":40,"hunger":15,"hungerMinutes":25,"chillFadeMinutes":15,"pool":{"dark":1,"base":2,"greater":2,"lesser":1,"most":5}},"body":{"hum":0,"chill":0,"hunger":0},"reading":{"plain":0.2,"still":0.5,"moon":0.5,"clear":0.5},"senses":{"focus":1.5,"most":3}}`

func files(changes map[string]string) fstest.MapFS {
	all := map[string]string{
		"game.json":                `{"id":"small","title":"Small","format":1}`,
		"story/lines/main.json":    `{"id":"main","title":"Main","main":true,"steps":["wake","walk","talk"]}`,
		"story/steps/wake.json":    `{"id":"wake","title":"Wake","how":"Open your eyes."}`,
		"story/steps/walk.json":    `{"id":"walk","title":"Walk","how":"Go out.","gives":{"apple":1}}`,
		"story/steps/talk.json":    `{"id":"talk","title":"Talk","how":"Say hello.","ready":"done.walk && items.apple >= 1","spends":{"apple":1}}`,
		"story/scenes/end.json":    `{"id":"end","kind":"captions","title":"End","every":7,"lines":["Goodbye."],"step":"talk"}`,
		"rules.json":               rules,
		"play.json":                `{"begins":{"step":"wake","until":"talk"},"herbal":{"lists":[{"at":"orchard"}]},"raider":"wolf"}`,
		"creatures/wolf.json":      `{"id":"wolf","title":"Wolf","color":"#555555","hp":3,"speed":4,"reach":1,"clawEvery":2,"claw":5,"tell":0.5}`,
		"items/apple.json":         `{"id":"apple","title":"Apple","gathered":{"at":"orchard","order":1}}`,
		"areas/green.json":         `{"id":"green","title":"The green","start":true,"layout":{"pieceSet":"farmland","width":4,"depth":4,"pieces":[{"piece":"barn","x":1,"z":1}],"people":[{"name":"Baker","x":2,"z":2,"dialogue":"baker"}]}}`,
		"areas/shop.json":          `{"id":"shop","title":"The shop","inside":true,"with":"baker"}`,
		"places/pump.json":         `{"id":"pump","area":"green","at":{"middle":true},"reach":2,"does":[{"step":"walk"}]}`,
		"places/lane.json":         `{"id":"lane","area":"green","at":{"middle":true,"to":{"edge":"north","in":2}}}`,
		"places/orchard.json":      `{"id":"orchard","area":"green","at":{"each":["tree"]},"reach":2,"gather":{"step":"walk","says":"{herb}.","model":"post"}}`,
		"props/post.json":          `{"id":"post","place":"pump","model":"post","when":"done.wake"}`,
		"models/post.json":         `{"id":"post","parts":[{"shape":"box","size":[1,2,1],"color":"#5b4330"}]}`,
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
		{"game.json", `{"id":"small","title":"Small","format":1,"cards":{}}`, "game.json: json: unknown field"},
		{"rules.json", "", "rules.json: the file is missing"},
		{"rules.json", strings.Replace(rules, `"dawn":6`, `"dawn":21`, 1), "rules.json: a clock needs"},
		{"rules.json", strings.Replace(rules, `"period":13`, `"period":0`, 1), "rules.json: the lesser moon needs a period"},
		{"rules.json", strings.Replace(rules, `"most":5`, `"most":50`, 1), "rules.json: the hum needs"},
		{"rules.json", strings.Replace(rules, `"focus":1.5`, `"focus":0`, 1), "rules.json: senses need"},
		{"story/steps/walk.json", step("walk", `,"teaches":{"juggling":1}`), "story/steps/walk.json: it can teach blade, polearm or reading"},
		{"story/scenes/end.json", `{"id":"end","kind":"captions","title":"End","every":7,"lines":["Goodbye."],"texts":{"a":"b"},"step":"talk"}`, "story/scenes/end.json: it holds something that does not belong to a scene of the kind captions"},
		{"story/scenes/end.json", `{"id":"end","kind":"pages","title":"End","lines":["A dream."]}`, `story/scenes/end.json: there is no step ""`},
		{"story/scenes/end.json", `{"id":"end","kind":"reading","title":"End","step":"talk"}`, "story/scenes/end.json: a reading needs"},
		{"items/apple.json", `{"id":"apple","title":"Apple","effect":{"chill":-1}}`, "items/apple.json: an effect cannot be below nothing"},
		{"items/apple.json", `{"id":"apple","title":"Apple","effect":{"hum":1,"when":"moon > 1"}}`, `items/apple.json: "moon > 1"`},
		{"cards/ace.json", `{"id":"ace","title":"Ace","meaning":"One."}`, "cards/ace.json: it needs its order"},
		{"dishes/pie.json", `{"id":"pie","title":"Pie","line":"Hot.","herb":"apple","also":["pear"],"order":1}`, `dishes/pie.json: there is no item "pear"`},
		{"dishes/pie.json", `{"id":"pie","title":"Pie","line":"Hot.","herb":"apple","dream":"end","order":1}`, `dishes/pie.json: there are no pages "end"`},
		{"journal/notes/baker.json", `{"id":"baker","kind":"rumour","title":"Baker","text":"Bakes.","step":"talk","order":1}`, "journal/notes/baker.json: a note needs"},
		{"journal/links/who.json", `{"id":"who","of":["baker","bread"],"text":"So."}`, `journal/links/who.json: there is no note "baker"`},
		{"wards/talk.json", `{"id":"talk","at":"roof","lacks":[{"item":"apple","says":"No."}],"order":1}`, `wards/talk.json: there is no place "roof"`},
		{"wards/hop.json", `{"id":"hop","at":"pump","lacks":[{"item":"apple","says":"No."}],"order":1}`, `wards/hop.json: there is no step "hop"`},
		{"wards/talk.json", `{"id":"talk","at":"pump","lacks":[],"order":1}`, "wards/talk.json: a ward needs what is said"},
		{"wards/walk.json", `{"id":"walk","at":"pump","lacks":[{"item":"apple","says":"No."}],"order":1}`, `wards/walk.json: the step "walk" must spend "apple"`},
		{"wards/talk.json", `{"id":"talk","at":"pump","lacks":[{"item":"apple","says":"No."}],"gathers":[{"item":"apple","place":"pump","spot":"a","says":"One.","model":"pear"}],"order":1}`, `wards/talk.json: there is no model "pear"`},
		{"wards/talk.json", `{"id":"talk","at":"pump","lacks":[{"item":"apple","says":"No."}],"gathers":[{"item":"apple","place":"pump","spot":"a","says":"One.","model":"post","sense":"bread"}],"order":1}`, `wards/talk.json: there is no sense "bread"`},
		{"senses/bread.json", `{"id":"bread","sense":"taste","text":"Bread","from":"the shop","range":9}`, `senses/bread.json: "taste" is neither`},
		{"senses/bread.json", `{"id":"bread","sense":"smell","text":"Bread","from":"the shop","range":9,"step":"eat","order":1}`, `senses/bread.json: there is no step "eat"`},
		{"finds/crumb.json", `{"id":"crumb","step":"walk","title":"A crumb","text":"Small.","place":"lane","model":"post","along":2,"order":1,"sense":{"sense":"smell","text":"Bread","from":"the lane","range":5}}`, "finds/crumb.json: along a road is from 0"},
		{"finds/crumb.json", `{"id":"crumb","step":"walk","title":"A crumb","text":"Small.","place":"lane","model":"crumb","order":1,"sense":{"sense":"smell","text":"Bread","from":"the lane","range":5}}`, `finds/crumb.json: there is no model "crumb"`},
		{"finds/crumb.json", `{"id":"crumb","step":"walk","title":"A crumb","text":"Small.","place":"pump","model":"post","along":0.5,"order":1,"sense":{"sense":"smell","text":"Bread","from":"the lane","range":5}}`, `finds/crumb.json: the place "pump" has no road`},
		{"finds/crumb.json", `{"id":"crumb","step":"walk","title":"A crumb","text":"Small.","place":"pump","model":"post","last":true,"order":1,"sense":{"sense":"smell","text":"Bread","from":"the lane","range":5}}`, "finds/crumb.json: something to look at needs"},
		{"areas/green.json", "", "areas: the story must begin in one of them"},
		{"areas/shop.json", `{"id":"shop","title":"The shop"}`, "areas/shop.json: it says nothing it is known by"},
		{"areas/shop.json", `{"id":"shop","title":"The shop","start":true}`, `areas/shop.json: the story begins in "green" already`},
		{"areas/shop.json", `{"id":"shop","title":"The shop","with":"smith"}`, `areas/shop.json: there is no dialogue "smith"`},
		{"areas/shop.json", `{"id":"shop","title":"The shop","inside":true,"layout":{"pieceSet":"kitchen","width":2,"depth":2,"pieces":[{"piece":"door","x":2,"z":0}]}}`, `areas/shop.json: a piece "door" at 2, 0`},
		{"areas/shop.json", `{"id":"shop","title":"The shop","inside":true,"layout":{"pieceSet":"kitchen","width":2,"depth":2,"pieces":[{"piece":"door","x":1,"z":0,"leads":"moon"}]}}`, `areas/shop.json: there is no area "moon"`},
		{"places/pump.json", `{"id":"pump","area":"green","at":{"middle":true,"all":true}}`, "places/pump.json: a place is found one way"},
		{"places/pump.json", `{"id":"pump","area":"green","at":{"open":3}}`, "places/pump.json: how the place is found"},
		{"places/pump.json", `{"id":"pump","area":"green","at":{"middle":true},"does":[{"step":"walk"}]}`, "places/pump.json: a place where something happens needs its reach"},
		{"places/pump.json", `{"id":"pump","area":"green","at":{"middle":true},"reach":2,"does":[{"scene":"film"}]}`, `places/pump.json: there are no captions or pages "film"`},
		{"places/pump.json", `{"id":"pump","area":"green","at":{"middle":true},"reach":2,"does":[{"step":"walk","scene":"end"}]}`, "a step or a scene, one of the two"},
		{"places/pump.json", `{"id":"pump","area":"green","at":{"middle":true},"says":[{"on":"enter","text":"Full {lesser}."}]}`, "places/pump.json: a text with {lesser}"},
		{"places/orchard.json", `{"id":"orchard","area":"green","at":{"each":["tree"]}}`, "places/orchard.json: things are gathered"},
		{"items/apple.json", `{"id":"apple","title":"Apple","gathered":{"at":"pump","order":1}}`, `items/apple.json: there is no place "pump" where things are gathered`},
		{"props/post.json", `{"id":"post","place":"hill","model":"post"}`, `props/post.json: there is no place "hill"`},
		{"props/post.json", `{"id":"post","place":"orchard","model":"post"}`, `props/post.json: "orchard" is not one spot`},
		{"props/post.json", `{"id":"post","place":"pump","model":"post","along":[0,1]}`, "props/post.json: along needs a place with a road"},
		{"props/post.json", `{"id":"post","place":"pump","model":"post","trail":{"to":"lane","every":0,"from":0,"until":0}}`, "props/post.json: a trail has something every"},
		{"models/post.json", `{"id":"post","parts":[{"shape":"box","size":[1,2]}]}`, "models/post.json: a box has a size of 3 to 3 numbers"},
		{"models/post.json", `{"id":"post","parts":[{"shape":"ball","size":[1,100000,4]}]}`, "models/post.json: a ball's size is from 0"},
		{"models/post.json", `{"id":"post","parts":[{"shape":"ball","size":[1,200,4]}]}`, "models/post.json: a ball is cut into 2 to 64"},
		{"models/post.json", `{"id":"post","parts":[{"shape":"dog"}]}`, `models/post.json: there is no shape "dog"`},
		{"models/post.json", `{"id":"post","parts":[{"shape":"ashes","color":"grey"}]}`, `models/post.json: "grey" is not a color`},
		{"models/post.json", `{"id":"post","parts":[{"shape":"ashes","parts":[{"shape":"ashes"}]}]}`, "models/post.json: a part is a shape, holds parts or shows a file"},
		{"models/post.json", `{"id":"post","parts":` + strings.Repeat(`[{"parts":`, 7) + `[{"shape":"ashes"}]` + strings.Repeat(`}]`, 7) + `}`, "within parts 7 deep"},
		{"companions/dog.json", `{"id":"dog","name":"Dog","title":"a dog","dialogue":"dog","step":"walk","color":"#111111","polearm":1,"reach":1,"every":1,"speed":1,"kill":"Bite.","futile":"Bark."}`, `companions/dog.json: there is no dialogue "dog"`},
		{"nights/long.json", `{"id":"long","title":"Long","hour":25}`, "nights/long.json: a night needs"},
		{"nights/long.json", `{"id":"long","title":"Long","hour":22,"holds":"talk","far":"No.","come":"Yes.","lost":"Oh.","here":true}`, "nights/long.json: a night needs what is said far"},
		{"nights/long.json", `{"id":"long","title":"Long","hour":22,"holds":"dance","far":"No.","come":"Yes.","lost":"Oh."}`, `nights/long.json: there is no step "dance"`},
		{"play.json", "", "play.json: the file is missing"},
		{"play.json", `{"road":{"from":"wake"},"raider":"wolf"}`, "play.json: road needs the step it reaches"},
		{"play.json", `{"notes":{"step":"wake"}}`, "play.json: notes reaches no step"},
		{"play.json", `{"road":{"step":"dance"}}`, `play.json: there is no step "dance"`},
		{"play.json", `{"road":{"step":"walk","until":"talk"}}`, "play.json: only begins has an until"},
		{"play.json", `{"herbal":{"lists":[{"at":"pump"}]}}`, `play.json: nothing is gathered at "pump"`},
		{"play.json", `{"rest":{"step":"walk"}}`, "play.json: resting draws a day's card"},
		{"play.json", `{"raider":"bear"}`, `play.json: there is no creature "bear"`},
		{"play.json", `{"greets":{"when":"done.dance","says":"Hello."}}`, `play.json: "done.dance" reads a step "dance"`},
		{"creatures/wolf.json", `{"id":"wolf","title":"Wolf","color":"#555555","hp":3}`, "creatures/wolf.json: a creature needs"},
		{"story/steps/walk.json", step("walk", `,"then":{"step":"dance"}`), `story/steps/walk.json: there is no other step "dance"`},
		{"story/steps/walk.json", step("walk", `,"then":{"step":"talk","sound":"bark"}`), "story/steps/walk.json: what follows comes some seconds after it, with one of the engine's sounds (howl)"},
		{"story/scenes/hello.json", `{"id":"hello","kind":"texts","title":"Hello","texts":{"a":"b"}}`, `story/scenes/hello.json: the engine asks for no texts called "hello"`},
		{"story/scenes/light.json", `{"id":"light","kind":"texts","title":"Light","texts":{"noon":"Noon."}}`, `story/scenes/light.json: the engine asks for no text "noon" here; it asks for clock, clockNight, dawn, dusk`},
		{"story/scenes/light.json", `{"id":"light","kind":"texts","title":"Light","texts":{"dawn":"{who} wakes."}}`, `story/scenes/light.json: the text "dawn" cannot say {who}`},
	} {
		_, err := story.Load(files(map[string]string{c.file: c.content}))
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s %s\n got %v\nwant %s", c.file, c.content, err, c.says)
		}
	}
}

// Two of a kind cannot have one place in its order, nor two wards one spot
func TestLoadRefusesTwoInOnePlace(t *testing.T) {
	card := func(id string) string {
		return `{"id":"` + id + `","title":"A card","meaning":"Something.","order":1}`
	}
	ward := func(id, order string) string {
		return `{"id":"` + id + `","at":"pump","lacks":[{"item":"apple","says":"No."}],"gathers":[{"item":"apple","place":"pump","spot":"brook","says":"One.","model":"post"}],"order":` + order + `}`
	}
	for _, c := range []struct {
		files map[string]string
		says  string
	}{
		{map[string]string{"cards/ace.json": card("ace"), "cards/king.json": card("king")}, `cards/king.json: "ace" has the order 1 already`},
		{map[string]string{"wards/talk.json": ward("talk", "1"), "wards/walk.json": ward("walk", "2"), "story/steps/walk.json": `{"id":"walk","title":"Walk","how":"Go out.","spends":{"apple":1}}`}, `wards/walk.json: the spot "brook" is the ward "talk"'s`},
	} {
		if _, err := story.Load(files(c.files)); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("got %v\nwant %s", err, c.says)
		}
	}
}
