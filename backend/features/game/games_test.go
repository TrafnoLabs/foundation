package game_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

type obj = map[string]any

func (st *stack) whole(id string, seq uint64, key string) *game.WholeGame {
	st.t.Helper()
	var any map[string]any
	st.read(game.PartsProjector, game.PartType+"."+key, seq, &any)
	w, err := game.ReadGame(context.Background(), st.p, 1, id)
	if err != nil {
		st.t.Fatal(err)
	}
	return w
}

// A game made from the sample is the sample, under its own name
func TestGameFromPackage(t *testing.T) {
	st := newStack(t)
	res := st.ok("game.create", "", obj{"title": "The Miller's 2nd Shed!", "from": "sample"})
	if res.Target != "the-millers-2nd-shed" {
		t.Fatalf("its id is %s", res.Target)
	}
	w := st.whole(res.Target, res.Seq, res.Target+"_model_sprig")
	made, err := w.Build()
	if err != nil {
		t.Fatal(err)
	}
	sample := packageOf(t, "sample")
	sample.ID, sample.Title, sample.Description = made.ID, made.Title, made.Description
	if !reflect.DeepEqual(made, sample) {
		t.Error("it is not the sample")
	}
	// A second of the same title gets an id of its own
	if again := st.ok("game.create", "", obj{"title": "The Miller's 2nd Shed!"}); again.Target != "the-millers-2nd-shed-2" {
		t.Errorf("the second is %s", again.Target)
	}
	st.refused("game.create", res.Target, obj{"title": "Another"})
	st.refused("game.create", "", obj{"title": "Another", "from": "../sample"})
	st.refused("game.create", "Mill_house", obj{"title": "Another"})
	st.refused("game.create", "", obj{"title": " "})
}

func packageOf(t *testing.T, id string) *story.Package {
	p, err := story.Load(os.DirFS("packages/" + id))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGameParts(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Mill"})
	item := func(id string, value obj) obj {
		return obj{"game": "mill", "kind": "item", "id": id, "value": value}
	}
	res := st.ok("game.putPart", "", item("rope", obj{"title": "A rope"}))
	if res.Target != "mill_item_rope" {
		t.Fatalf("the part is %s", res.Target)
	}
	// The same again is no change
	if again := st.ok("game.putPart", "", item("rope", obj{"id": "rope", "title": "A rope", "mends": false})); again.Seq > res.Seq {
		t.Error("a part put as it was is a change")
	}
	for name, args := range map[string]obj{
		"a field nobody knows": item("rope", obj{"tilte": "A rope"}),
		"a wrong type":         item("rope", obj{"title": 7}),
		"another's id":         item("rope", obj{"id": "string", "title": "A rope"}),
		"no such id":           item("a rope", obj{"title": "A rope"}),
		"no id":                {"game": "mill", "kind": "item", "value": obj{"title": "A rope"}},
		"an id of the one":     {"game": "mill", "kind": "play", "id": "play", "value": obj{}},
		"no such kind":         {"game": "mill", "kind": "weapon", "id": "rope", "value": obj{}},
		"no such game":         {"game": "barn", "kind": "item", "id": "rope", "value": obj{"title": "A rope"}},
		"too much":             item("rope", obj{"title": strings.Repeat("rope ", game.MaxPart/5+1)}),
	} {
		if res := st.send(1, "game.putPart", "", args); res.Common.Code < 300 {
			t.Errorf("%s is taken", name)
		}
	}
	st.refused("game.putPart", "mill_item_string", item("rope", obj{"title": "A rope"}))
	st.refused("game.changePart", "", obj{"game": "mill", "kind": "item", "id": "string", "set": obj{"title": "A string"}})
	st.refused("game.removePart", "", obj{"game": "mill", "kind": "item", "id": "string"})

	// Two people change two fields: both are there
	st.ok("game.changePart", "", obj{"game": "mill", "kind": "item", "id": "rope", "set": obj{"note": "Tarred"}})
	res = st.send(2, "game.changePart", "", obj{"game": "mill", "kind": "item", "id": "rope", "set": obj{"color": "#aabbcc"}})
	var p game.Part
	st.read(game.PartsProjector, "gamePart.mill_item_rope", res.Seq, &p)
	if string(p.Value) != `{"color":"#aabbcc","id":"rope","note":"Tarred","title":"A rope"}` {
		t.Errorf("the rope is %s", p.Value)
	}
	st.refused("game.changePart", "", obj{"game": "mill", "kind": "item", "id": "rope", "set": obj{"id": "string"}})

	// A deleted game takes no change and is brought back as it was
	st.ok("game.delete", "mill", obj{})
	st.refused("game.putPart", "", item("rope", obj{"title": "Rope"}))
	st.refused("game.create", "mill", obj{"title": "Mill"})
	res = st.ok("game.restore", "mill", obj{})
	st.refused("game.restore", "mill", obj{})
	var g game.Game
	st.read(game.GamesProjector, "game.mill", res.Seq, &g)
	if g.Deleted || g.Title != "Mill" {
		t.Errorf("brought back as %+v", g)
	}
}

// Who follows a game's package keeps the last whole one while the game is
// not, and game.check says what is wrong meanwhile
func TestGameFollowed(t *testing.T) {
	st := newStack(t)
	st.ok("game.create", "", obj{"title": "Mill"})
	pack := st.follow("game.package", obj{"game": "mill"})
	check := st.follow("game.check", obj{"game": "mill"})
	steps := st.follow("game.parts", obj{"game": "mill", "kind": "step"})
	gone := st.follow("game.check", obj{"game": "barn"})
	gone.until("no game", func(v any) bool { return v == nil })
	check.until("whole", func(v any) bool { return at(v, "ok") == true })
	pack.until("the blank story", func(v any) bool { return at(v, "steps", "arrive", "title") == "Arrive" })

	st.ok("game.changePart", "", obj{"game": "mill", "kind": "line", "id": "main", "set": obj{"steps": []string{"arrive", "leave"}}})
	check.until("a step missing", func(v any) bool {
		m, _ := at(v, "message").(string)
		return at(v, "ok") == false && at(v, "file") == "story/lines/main.json" && strings.Contains(m, "leave")
	})
	if n := len(at(pack.value(), "lines", "main", "steps").([]any)); n != 1 {
		t.Errorf("a player got a story that is not whole, of %d steps", n)
	}
	st.ok("game.putPart", "", obj{"game": "mill", "kind": "step", "id": "leave", "value": obj{"title": "Leave", "how": "Go."}})
	check.until("whole again", func(v any) bool { return at(v, "ok") == true })
	pack.until("the longer story", func(v any) bool { return at(v, "steps", "leave", "title") == "Leave" })
	steps.until("both steps", func(v any) bool { return at(v, "step/leave", "value", "how") == "Go." && at(v, "line/main") == nil })
	st.ok("game.removePart", "", obj{"game": "mill", "kind": "step", "id": "leave"})
	steps.until("one step", func(v any) bool { return at(v, "step/leave") == nil && at(v, "step/arrive") != nil })
	st.ok("game.delete", "mill", obj{})
	check.until("gone", func(v any) bool { return v == nil })
	st.ok("game.restore", "mill", obj{})
	check.until("back", func(v any) bool { return at(v, "ok") == false })
}

// What a form over a part is made from
func TestPartKindsQuery(t *testing.T) {
	st := newStack(t)
	st.follow("game.partKinds", obj{}).until("a dialogue's schema", func(v any) bool {
		for _, k := range v.([]any) {
			if at(k, "kind") == "dialogue" {
				return at(k, "schema", "properties", "reaches", "of") == "step" && at(k, "example", "speaker") != nil
			}
		}
		return false
	})
}

// What a model reads before it changes a game
func TestGameTools(t *testing.T) {
	st := newStack(t)
	res := st.ok("game.create", "", obj{"title": "Mill", "from": "sample"})
	st.whole("mill", res.Seq, "mill_model_sprig")
	call := func(id string, args obj) (tools.Result, error) {
		raw, _ := json.Marshal(args)
		for _, tool := range tools.Tools.All(st.reg) {
			if tool.ID == id {
				return tool.Run(tools.Call{ServiceArgs: userArgs(1), Args: raw})
			}
		}
		t.Fatalf("no tool %s", id)
		return tools.Result{}, nil
	}
	r, err := call("game.describe", obj{"game": "mill"})
	if err != nil || at(r.Content, "check", "ok") != true || len(at(r.Content, "parts", "step").([]any)) != 13 {
		t.Errorf("described as %v, %v", r.Content, err)
	}
	if r, err = call("game.describe", obj{}); err != nil || len(at(r.Content, "games").([]any)) != 1 {
		t.Errorf("the games are %v, %v", r.Content, err)
	}
	if r, err = call("game.readPart", obj{"game": "mill", "kind": "dialogue", "id": "miller"}); err != nil || at(r.Content, "value", "speaker") != "Tamsin Reed" {
		t.Errorf("read %v, %v", r.Content, err)
	}
	for _, args := range []obj{{"game": "mill", "kind": "dialogue", "id": "smith"}, {"game": "mill", "kind": "dialogue"}, {"game": "*", "kind": "play"}, {"game": "barn", "kind": "play"}, {"game": "barn"}} {
		if _, err := call("game.readPart", args); err == nil {
			t.Errorf("%v is read", args)
		}
	}
	if r, err = call("game.partKinds", obj{}); err != nil || len(at(r.Content, "kinds").([]any)) != len(story.Kinds) {
		t.Errorf("the kinds are %v, %v", r.Content, err)
	}
	if r, err = call("game.partKinds", obj{"kind": "item"}); err != nil || at(r.Content, "example", "title") == nil || at(r.Content, "fields") == nil {
		t.Errorf("an item is %v, %v", r.Content, err)
	}
}

func at(v any, path ...string) any {
	for _, k := range path {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

// followed is what a subscriber to a query holds.
type followed struct {
	t    *testing.T
	mu   sync.Mutex
	data any
	has  bool
	err  error
}

func (f *followed) Snapshot(v any, _ live.Position) {
	raw, _ := json.Marshal(v)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data, f.has = nil, true
	_ = json.Unmarshal(raw, &f.data)
}

func (f *followed) Change(d live.Delta, _ live.Position) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data = live.Apply(f.data, d)
}

func (f *followed) Failed(resp features.ServiceResponse) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = errors.New(resp.Message)
}

func (f *followed) value() any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.data
}

func (f *followed) until(what string, holds func(v any) bool) {
	f.t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		f.mu.Lock()
		data, has, err := f.data, f.has, f.err
		f.mu.Unlock()
		if has && holds(data) {
			return
		}
		if err != nil || time.Now().After(end) {
			f.t.Fatalf("%s did not come: %v, %v", what, data, err)
		}
	}
}

func (st *stack) follow(query string, params any) *followed {
	st.t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	st.t.Cleanup(stop)
	args := userArgs(1)
	args.Ctx = ctx
	raw, _ := json.Marshal(params)
	f := &followed{t: st.t}
	if fail := subscribe.New(st.p, st.reg).Open(subscribe.OpenArgs{ServiceArgs: args, Query: query, Params: raw, Sink: f}); fail != nil {
		st.t.Fatalf("%s: %s", query, fail.Message)
	}
	return f
}
