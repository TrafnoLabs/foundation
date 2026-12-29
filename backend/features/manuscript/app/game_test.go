package manuscriptapp_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/ai/quote"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/gittest"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
	gamelooks "github.com/SgtFlame/foundation/backend/features/game/looks"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	gamerepo "github.com/SgtFlame/foundation/backend/features/game/repo"
	gamestory "github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/manuscript/worldmap"
	textpicture "github.com/SgtFlame/foundation/backend/features/text/picture"
)

type obj = map[string]any

// priced are the settings a look's calls are priced by.
type priced struct{}

func (priced) Resolved(_ features.ServiceArgs, section string) (json.RawMessage, error) {
	switch section {
	case aisettings.ModelsID:
		return json.RawMessage(`{"models":[{"id":"m","title":"Hands","model":"m","kind":"chat","pricing":{"currency":"USD","inputPerMTok":1,"outputPerMTok":4}}]}`), nil
	case aisettings.LevelsID:
		return json.RawMessage(`{"levels":[{"id":"standard","modelRef":"m","default":true}]}`), nil
	}
	return json.RawMessage(`{}`), nil
}

// gameWorld is what Game Builder needs beside Story Desk, and the git host a
// game is kept in.
type gameWorld struct {
	*stack
	kept   gamefiles.Store
	repo   gamerepo.Deps
	host   adapter.Session
	runner *jobs.Runner
	starts sync.Once
}

func newGameWorld(t *testing.T) *gameWorld {
	w := &gameWorld{}
	var branchDeps branches.Deps
	outbox := func(args features.ServiceArgs, area live.Area) error {
		w.starts.Do(func() {
			w.runner = jobs.New(w.jobs, jobs.Options{Name: "games", Discover: 200 * time.Millisecond})
			t.Cleanup(w.runner.Close)
		})
		return w.runner.Outbox(args, area)
	}
	w.stack = newStack(t, func(s *stack, reg *extensions.Registry) {
		store := func() ops.Store { return s.data.Projections.(ops.Store) }
		game.ContributeAccess(reg)
		game.Contribute(reg, func() game.Deps { return game.Deps{Store: store(), Outbox: outbox} })
		lore := func() gamelore.Deps {
			return gamelore.Deps{Store: store(), Changes: s.changes, Look: story.LookInWords,
				Bible: func(args features.ServiceArgs, project string) chronicleservice.BibleResponse {
					return s.entries.Bible(chronicleservice.BibleArgs{ServiceArgs: args, Scope: chronicle.ScopeProject + project})
				},
				Title: func(_ features.ServiceArgs, project string) string {
					return str(s.record("docsPage", project)["title"])
				},
				Maps: func(args features.ServiceArgs, project string) ([]gamelore.StoryMap, error) {
					maps, err := story.ReaderMaps(args, s.story(), project)
					out := make([]gamelore.StoryMap, len(maps))
					for i, m := range maps {
						out[i] = gamelore.StoryMap{Entry: m.Entry, Title: m.Title, Of: m.Of, Mark: m.Mark, Places: map[string][2]float64{}}
						for id, at := range m.Places {
							out[i].Places[id] = at
						}
						raw, _ := json.Marshal(m.Sheet)
						_ = json.Unmarshal(raw, &out[i].Value)
					}
					return out, err
				}}
		}
		gamelore.Contribute(reg, lore)
		err := gamelooks.Contribute(reg, func() gamelooks.Deps {
			return gamelooks.Deps{Lore: lore(), Bus: func() *bus.Bus { return s.bus }, Files: func() gamefiles.Store { return w.kept },
				Engine: func() *engine.Engine { return s.eng }, Resize: textpicture.InProcess, Outbox: outbox,
				Quoter: quote.Quoter{
					Config: func() config.Reader { return priced{} },
					Graph:  func(a features.ServiceArgs, id string) (cognition.Graph, bool) { return s.eng.Graph(a, id) },
					Price: func(_ context.Context, _ features.Principal, m aisettings.Model, tk aisettings.Tokens, calls int) (credits.Quote, error) {
						return credits.Quote{Price: m.Pricing.CostMicros(tk) * int64(calls)}, nil
					},
				}}
		})
		if err != nil {
			t.Fatal(err)
		}
	})
	js := func(context.Context, uint64) (jetstream.JetStream, error) { return w.js, nil }
	w.kept = gamefiles.Store{JetStreamFor: js, Look: gamefiles.InProcess}
	branchDeps = branches.Deps{Projections: w.p}
	server := gittest.New(w.files)
	var err error
	w.host, err = server.Impl().Open(adapter.Context{Context: context.Background(), Args: w.args(), Connection: "host"}, adapter.Connection{ID: "host", Type: gittest.TypeID, Tenant: 1, Settings: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	w.repo = gamerepo.Deps{Store: w.p, Send: w.bus.Execute, Kept: w.kept, Files: w.files,
		MayUse:  func(features.ServiceArgs, string) bool { return true },
		States:  branches.StatesOf(w.reg, func() branches.Deps { return branchDeps }),
		Changes: branches.ChangesOf(w.reg, func() branches.Deps { return branchDeps }),
		Name:    func(features.ServiceArgs, uint64) string { return "Ann" },
		Call: func(args features.ServiceArgs, c connectors.Call) (json.RawMessage, *connectors.Error) {
			raw, err := w.host.Call(adapter.Context{Context: args.Context(), Args: args, Contract: c.Contract, Operation: c.Operation, Connection: c.Connection}, c.Operation, c.Args)
			if e, ok := err.(*connectors.Error); ok {
				return nil, e
			} else if err != nil {
				return nil, connectors.Errorf(connectors.CodeUnavailable, "%v", err)
			}
			return raw, nil
		}}
	return w
}

// press makes one of Game Builder's calls as somebody.
func (w *gameWorld) press(as features.ServiceArgs, id string, args obj) (obj, string) {
	w.t.Helper()
	raw, failed := w.lookCall(as, id, args)
	var out obj
	_ = json.Unmarshal(raw, &out)
	return out, failed
}

func (w *gameWorld) must(id string, args obj) obj {
	w.t.Helper()
	out, failed := w.press(w.args(), id, args)
	if failed != "" {
		w.t.Fatalf("%s: %s", id, failed)
	}
	return out
}

// once reads one of Game Builder's queries as somebody.
func (w *gameWorld) once(as features.ServiceArgs, query string, params obj, to any) string {
	w.t.Helper()
	raw, _ := json.Marshal(params)
	v, _, failed := w.subs.Once(as, query, raw)
	if failed != nil {
		return failed.ErrorCode
	}
	raw, _ = json.Marshal(v)
	if err := json.Unmarshal(raw, to); err != nil {
		w.t.Fatal(err)
	}
	return ""
}

func (w *gameWorld) gameFiles(id string) map[string]json.RawMessage {
	w.t.Helper()
	var g struct{ Files map[string]json.RawMessage }
	if failed := w.once(w.args(), "game.files", obj{"game": id}, &g); failed != "" {
		w.t.Fatal(failed)
	}
	return g.Files
}

// making is how far the making of a model or a place is.
func (w *gameWorld) making(as features.ServiceArgs, query, id, of string) obj {
	w.t.Helper()
	var all map[string]obj
	if failed := w.once(as, query, obj{"game": id}, &all); failed != "" {
		w.t.Fatal(failed)
	}
	return all[of]
}

// approved makes a model of a look, or a place of its words, draws it as a
// browser does, has it looked at, and takes it into the game.
func (w *gameWorld) approved(query, of, target, call string, args, use obj) {
	w.t.Helper()
	w.must(call+".make", args)
	id := str(args["game"])
	step := func(want string) (l obj) {
		w.t.Helper()
		until(w.t, of+" is "+want, func() bool { l = w.making(w.args(), query, id, of); return l["step"] == want })
		return l
	}
	l := step("drawing")
	var b bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 8, 8))
	img.Set(3, 3, color.White)
	_ = png.Encode(&b, img)
	kept, err := w.kept.Put(w.args().Ctx, features.LocalTenantID, &b)
	if err != nil {
		w.t.Fatal(err)
	}
	w.do("game.look.drawn", target, obj{"run": l["run"], "round": 1, "picture": kept.SHA256})
	step("ready")
	w.must(call+".use", use)
}

// inRepository is every file of the repository, by path.
func (w *gameWorld) inRepository(repository string) map[string]string {
	w.t.Helper()
	call := func(op string, args obj, to any) {
		w.t.Helper()
		args["repository"], args["ref"] = repository, "main"
		raw, _ := json.Marshal(args)
		out, e := w.repo.Call(w.args(), connectors.Call{Contract: git.RepoRef, Operation: op, Connection: "host", Args: raw})
		if e != nil {
			w.t.Fatal(op, e)
		}
		if err := json.Unmarshal(out, to); err != nil {
			w.t.Fatal(err)
		}
	}
	out := map[string]string{}
	cursor := ""
	for {
		var tree git.Tree
		args := obj{"recursive": true}
		if cursor != "" {
			args["cursor"] = cursor
		}
		call("readTree", args, &tree)
		for _, e := range tree.Entries {
			if e.Kind != "file" {
				continue
			}
			var f git.File
			call("readFile", obj{"path": e.Path}, &f)
			out[e.Path] = f.Content
			if raw, err := base64.StdEncoding.DecodeString(f.Content); err == nil {
				out[e.Path] += string(raw)
			}
		}
		if cursor = tree.Next; cursor == "" {
			return out
		}
	}
}

// Words that stand in one place of the story each, which nobody puts into
// the game.
const (
	wordOfNotes = "Vellacott"    // what only the author's notes say
	wordHidden  = "Brindlemoor"  // a place the readers' map does not show
	wordOfScene = "Quillfeather" // what is only told in a scene
)

// The harbour's own files, but for its lore, its map, its models and what is
// laid out from the story: a walk along the quay in four steps.
var harbourGame = map[string]any{
	"rules.json": nil, // the sample's
	"play.json":  obj{"begins": obj{"step": "arrive", "until": "oona"}},
	"areas/slip.json": obj{"id": "slip", "title": "The slip", "start": true, "layout": obj{"pieceSet": "farmland", "width": 16, "depth": 12, "pieces": []obj{
		{"id": "post", "piece": "signpost", "x": 1, "z": 0, "leads": "inn"}, {"id": "oak", "piece": "tree", "x": 1, "z": 1}},
		"people": []obj{{"name": "Oona Fell", "kind": "wife", "dialogue": "oona", "x": 40, "z": 40}}}},
	"areas/inn.json": obj{"id": "inn", "title": "The Eel Pot", "called": "eel pot", "layout": obj{"pieceSet": "farmland", "width": 5, "depth": 5, "pieces": []obj{
		{"id": "house", "piece": "farmhouse", "x": 2, "z": 1}, {"id": "back", "piece": "signpost", "x": 0, "z": 0, "leads": "slip"}},
		"people": []obj{{"name": "Tam", "kind": "wife", "dialogue": "tam", "x": 15, "z": 35}}}},
	"places/bell.json":        obj{"id": "bell", "area": "slip", "at": obj{"piece": "tree"}, "reach": 4, "does": []obj{{"step": "bell"}}},
	"dialogues/oona.json":     obj{"id": "oona", "title": "Oona", "speaker": "Oona Fell", "start": "a", "reaches": "oona", "nodes": obj{"a": obj{"text": "Tam is at the inn. Fetch him, would you?", "choices": []obj{{"text": "I will.", "end": true}}}}},
	"dialogues/tam.json":      obj{"id": "tam", "title": "Tam", "speaker": "Tam", "start": "a", "reaches": "tam", "nodes": obj{"a": obj{"text": "Ring for her, and she comes.", "choices": []obj{{"text": "So I ring.", "end": true}}}}},
	"story/lines/main.json":   obj{"id": "main", "main": true, "title": "Across", "steps": []string{"arrive", "oona", "tam", "bell"}},
	"story/steps/arrive.json": obj{"id": "arrive", "title": "Come to the slip", "how": "Click the ground."},
	"story/steps/oona.json":   obj{"id": "oona", "title": "Talk to Oona", "how": "Click Oona Fell."},
	"story/steps/tam.json":    obj{"id": "tam", "title": "Find Tam", "how": "Go to the inn by the signpost."},
	"story/steps/bell.json":   obj{"id": "bell", "title": "Ring the bell", "how": "Walk up to the oak by the slip.", "says": "Across the water, the ferry stirs."},
}

// A small invented story becomes the world of a small game (forge 394i-1):
// its bible, how its people and places look, its map and a harbour laid out
// from its words. The game is told to its end with its lore learned on the
// way, and nothing of the story is in it, in its repository or in what a
// player gets that nobody put there.
func TestAStoryBecomesAGame(t *testing.T) {
	w := newGameWorld(t)
	w.runTriggers()
	w.rooms()

	// The story: two chapters, a bible with notes of its author's, a map
	book := w.made("createBook", cognition.Values{"title": "The Last Ferry", "volume": volumeID})
	w.made("createSection", cognition.Values{"parent": book, "title": "The slip", "markdown": "Oona Fell came down to the Slip with the lantern. She was broad in the shoulder, with a white plait down to her belt. The " + wordOfScene + " had not run since spring."})
	w.made("createSection", cognition.Values{"parent": book, "title": "High water", "markdown": "Tam sat in The Eel Pot, a day's walk north of the Slip, and counted what was owed. Nobody spoke of " + wordHidden + "."})
	note := func(entry, notes string) {
		t.Helper()
		id, _ := strconv.ParseUint(entry, 10, 64)
		e := w.entries.Get(chronicleservice.GetArgs{ServiceArgs: w.args(), ID: id}).Entry
		if c := w.entries.Update(chronicleservice.UpdateArgs{ServiceArgs: w.args(), ID: id, EntryInput: chronicleservice.EntryInput{Type: e.Type, Title: e.Title, Scope: e.Scope, Fields: json.RawMessage(e.Fields), ShortSummary: e.ShortSummary, FullContext: notes}}).Common; c.Code != http.StatusOK {
			t.Fatal(c)
		}
	}
	bible := map[string]string{
		"oona": w.entry(book, "character", "Oona Fell", `{}`), "tam": w.entry(book, "character", "Tam", `{}`), "warden": w.entry(book, "character", "The warden", `{}`),
		"slip": w.entry(book, "place", "The Slip", `{"kind":"other"}`), "inn": w.entry(book, "place", "The Eel Pot", `{"kind":"building"}`),
		"guild": w.entry(book, "society", "The rope guild", `{}`), "toll": w.entry(book, chronicle.TypeWorldRule, "The toll", `{}`),
	}
	hidden := w.entry(book, "place", wordHidden, `{"kind":"other"}`)
	for _, e := range []string{"oona", "slip", "toll"} {
		note(bible[e], "Only for me: it was "+wordOfNotes+" all along.")
	}
	lines := func(entry string, says ...string) {
		all := []any{}
		for _, l := range says {
			all = append(all, obj{"text": l})
		}
		w.look(entry, obj{"lines": all})
	}
	lines(bible["oona"], "Broad in the shoulder", "A white plait down to her belt")
	lines(bible["slip"], "A long quay beside the water", "An inn with a lamp over its door", "A net mender by the inn")
	world := w.draw(cognition.Values{"project": book, "shape": "coast", "seed": 7.0})
	v := w.atlas(w.args(), book, nil)
	if !slices.ContainsFunc(v.Map.Places, func(p story.OnMap) bool { return p.ID == hidden }) {
		t.Fatalf("%s is not on the author's map, so hiding it tests nothing: %+v", wordHidden, v.Map.Places)
	}
	if res := change(w.args(), w.stack, world, worldmap.Edit{Kind: worldmap.EditReader, Of: []string{bible["slip"], bible["inn"]}, On: true}); res.Common.Code >= 300 {
		t.Fatal(res)
	}

	// Two people make the game; Ben may not read the book
	ann, ben := w.args(), person(78)
	maker := authz.CustomRole{TenantID: features.LocalTenantID, Name: "Game maker", Permissions: `["game.read","game.write"]`, Revision: 1}
	if err := w.pol.DB().Create(&maker).Error; err != nil {
		t.Fatal(err)
	}
	w.pol.Changed()
	if _, err := w.pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: 78, RoleID: maker.ID, Resource: game.Resource(ann.Principal), By: owner}); err != nil {
		t.Fatal(err)
	}
	w.pol.Changed()
	const id = "ferry"
	target := func(kind, part string) string { return id + "_" + kind + "_" + part }
	w.do("game.create", id, obj{"title": "The ferry"})
	w.do("game.lore.link", id, obj{"project": book})
	files := obj{}
	for path, v := range harbourGame {
		files[path] = v
	}
	rules, err := os.ReadFile("../../game/packages/sample/rules.json")
	if err != nil {
		t.Fatal(err)
	}
	files["rules.json"] = json.RawMessage(rules)
	w.do("game.putFiles", id, obj{"files": files})
	w.do("game.layOutAreas", id, obj{})
	put := func(kind, part string, value any) {
		t.Helper()
		w.do("game.putPart", target(kind, part), obj{"game": id, "kind": kind, "id": part, "value": value})
	}
	lore := func(part, title, kind, text, known string, more obj) {
		t.Helper()
		value := obj{"id": part, "title": title, "kind": kind, "entry": bible[part]}
		if text != "" {
			value["text"] = text
		}
		if known != "" {
			value["known"] = known
		}
		for k, v := range more {
			value[k] = v
		}
		put("lore", part, value)
	}
	lore("slip", "The slip", "place", "Where the ferry lands.", "", obj{"areas": []string{"slip"}})
	lore("oona", "Oona Fell", "person", "She has kept the ferry for thirty years.", "done.oona", obj{"dialogues": []string{"oona"}, "differs": "In the game she is not told why he left."})
	lore("tam", "Tam", "person", "He counts who crosses.", "done.tam", obj{"dialogues": []string{"tam"}})
	lore("inn", "The Eel Pot", "place", "One room, one lamp.", "done.oona", obj{"areas": []string{"inn"}})
	lore("guild", "The rope guild", "society", "They keep the rope whole.", "done.tam", nil)
	lore("toll", "The toll", "rule", "Nobody crosses twice on one coin.", "done.bell", nil)
	// Ben says one thing of the game's own better
	if res := w.tryAs(ben, "game.changePart", target("lore", "tam"), obj{"game": id, "kind": "lore", "id": "tam", "set": obj{"text": "He counts who crosses, and who does not."}}); res.Common.Code >= 300 {
		t.Fatal(res)
	}
	lore("warden", "The warden", "person", "", "", nil) // for who makes the game

	// How she looks, and the harbour as the story says it, on a model that
	// answers what it is told to
	hands := func(a chatservice.CompleteArgs) (string, bool) {
		said := a.System
		for _, m := range a.Messages {
			said += m.Content
		}
		switch {
		case strings.HasPrefix(a.System, "You check"):
			return `{"lines":[{"n":1,"is":"there","why":"so"},{"n":2,"is":"there","why":"so"},{"n":3,"is":"there","why":"so"}]}`, true
		case strings.Contains(said, "A white plait"):
			return `{"parts":[{"what":"body","shape":"cylinder","size":[0.3,0.4,1.4],"at":[0,0.7,0],"color":"#40506a"},{"what":"plait","shape":"cylinder","size":[0.05,0.05,0.8],"at":[0,1.1,-0.35],"color":"#f0f0ea"}]}`, true
		}
		return `{"buildings":[{"name":"The inn","piece":"farmhouse","at":[95,80],"faces":"south"}],"things":[],"ways":[{"from":"west","to":"The inn"}],"people":[{"name":"The net mender","at":[90,75],"faces":"The inn"}],"woods":[],"air":[],"lacks":[]}`, true
	}
	w.chat.mu.Lock()
	w.chat.answers, w.chat.asked = hands, nil
	w.chat.mu.Unlock()
	w.approved("game.looks", "oona", target("look", "oona"), "game.look", obj{"game": id, "lore": "oona", "tries": 1}, obj{"game": id, "lore": "oona", "round": 1})
	if raw, _ := json.Marshal(w.making(ben, "game.looks", id, "oona")); strings.Contains(string(raw), "plait") {
		t.Errorf("who may not read the book is shown %s", raw)
	}

	// The map as its readers have it, land under the slip from it, and what
	// the story says of the place laid out on that
	mapEntry := ""
	until(t, "the map can be taken", func() bool {
		var view gamelore.View
		_ = w.once(ann, gamelore.Query, obj{"game": id}, &view)
		if len(view.Maps) == 1 {
			mapEntry = view.Maps[0].Entry
		}
		return mapEntry != ""
	})
	var benSees gamelore.View
	if _ = w.once(ben, gamelore.Query, obj{"game": id}, &benSees); len(benSees.Maps) > 0 || len(benSees.Entries) > 0 {
		t.Errorf("who may not read the book sees of it %+v", benSees)
	}
	taken := w.must(gamelore.TakeMapCall, obj{"game": id, "entry": mapEntry})
	put("map", str(taken["id"]), taken["value"])
	area := ""
	until(t, "the slip is laid out", func() bool {
		areas, _ := game.AreasOf(ann.Ctx, w.p, features.LocalTenantID, id)
		area = areas["slip"].ID
		return area != ""
	})
	w.do("game.beginLand", area, obj{"ways": true})
	w.approved("game.places", "slip", target("place", "slip"), "game.place", obj{"game": id, "lore": "slip", "area": "slip", "tries": 1}, obj{"game": id, "area": "slip", "round": 1})

	// The game is whole, and says what the story says only where it was put
	all := w.gameFiles(id)
	tree := fstest.MapFS{}
	for path, raw := range all {
		tree[path] = &fstest.MapFile{Data: raw}
	}
	p, err := gamestory.Load(tree)
	if err != nil {
		t.Fatalf("the game is not whole: %v", err)
	}
	laid := string(all["areas/slip.json"])
	for _, has := range []string{"The net mender", "farmhouse", `"land"`, "Oona Fell"} {
		if !strings.Contains(laid, has) {
			t.Errorf("no %s along the harbour:\n%s", has, laid)
		}
	}
	if m := p.Maps["world"]; m == nil || len(m.Pins) != 2 || m.Pins["slip"] == nil || m.Pins["inn"] == nil {
		t.Errorf("the map: %+v", m)
	}
	if !slices.Contains(p.Lore["oona"].Models, "oona") || p.Models["oona"] == nil {
		t.Errorf("Oona has no model: %+v", p.Lore["oona"])
	}

	// Told to its end, its lore is learned step by step
	told := p.Played()
	done := map[string]bool{}
	learned := func() string {
		var out []string
		for _, part := range told.ToldLore() {
			c, err := gamestory.Compile(told.Lore[part].Known)
			if told.Lore[part].Known == "" || err == nil && c.Holds(gamestory.State{Done: done}) {
				out = append(out, part)
			}
		}
		return strings.Join(out, " ")
	}
	if !strings.Contains(told.Lore["tam"].Text, "and who does not") {
		t.Errorf("what Ben wrote: %q", told.Lore["tam"].Text)
	}
	want := []string{"slip", "inn oona slip", "guild inn oona slip tam", "guild inn oona slip tam toll"}
	for i, step := range told.Lines["main"].Steps {
		done[step] = true
		if got := learned(); got != want[i] {
			t.Errorf("after %s the player knows %q, not %q", step, got, want[i])
		}
	}

	// Nothing nobody put there: the game, its repository, what a player gets
	const repository = "tester/ferry"
	raw, _ := json.Marshal(obj{"account": "tester", "name": "ferry", "key": "k"})
	if _, e := w.repo.Call(ann, connectors.Call{Contract: git.HostingRef, Operation: "createRepository", Connection: "host", Args: raw}); e != nil {
		t.Fatal(e)
	}
	if _, err := gamerepo.Link(ann, w.repo, gamerepo.LinkArgs{Game: id, Connection: "host", Repository: repository}); err != nil {
		t.Fatal(err)
	}
	if status, err := gamerepo.Sync(ann, w.repo, id, live.Main, ""); err != nil || status != gamerepo.SyncWritten {
		t.Fatal(status, err)
	}
	player, _ := json.Marshal(told)
	places := map[string]string{"what a player gets": string(player)}
	for path, raw := range all {
		places["the game's "+path] = string(raw)
	}
	kept := w.inRepository(repository)
	if len(kept) < len(all) || !strings.Contains(kept["lore/oona.json"], "thirty years") {
		t.Errorf("the repository holds %d files of %d, so looking there tests nothing", len(kept), len(all))
	}
	for path, text := range kept {
		places["the repository's "+path] = text
	}
	for where, text := range places {
		for _, word := range []string{wordOfNotes, wordHidden, wordOfScene} {
			if strings.Contains(text, word) {
				t.Errorf("%s has %q, which nobody put there", where, word)
			}
		}
	}
	for _, not := range []string{"why he left", `"entry"`, "The warden", mapEntry, bible["oona"]} {
		if strings.Contains(string(player), not) {
			t.Errorf("a player gets %q, which is for who makes the game", not)
		}
	}
	asked := w.chat.calls()
	if len(asked) != 4 {
		t.Errorf("a model was asked %d times, not 4", len(asked))
	}
	for i, a := range asked {
		raw, _ := json.Marshal(a.Messages)
		for _, word := range []string{wordOfNotes, wordHidden, wordOfScene} {
			if strings.Contains(a.System+string(raw), word) {
				t.Errorf("call %d told a model %q", i+1, word)
			}
		}
	}

	// Closed to AI, the story makes nothing more, and no model hears of it
	if out := w.call("fn-manuscript-setAi", cognition.Values{"page": book, "ai": "off"}); str(out["error"]) != "" {
		t.Fatal(out)
	}
	for call, args := range map[string]obj{"game.look.make": {"game": id, "lore": "oona", "tries": 1}, "game.place.make": {"game": id, "lore": "slip", "area": "slip", "tries": 1}} {
		if out, failed := w.press(ann, call, args); failed == "" {
			t.Errorf("%s of a story closed to AI: %v", call, out)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if n := len(w.chat.calls()); n != len(asked) {
		t.Errorf("a model was asked %d times of a story closed to AI", n-len(asked))
	}
}
