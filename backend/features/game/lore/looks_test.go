package gamelore_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/ai/images"
	"github.com/SgtFlame/foundation/backend/features/ai/quote"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	chatimpl "github.com/SgtFlame/foundation/backend/features/ai/services/chatservice/impl"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
	gamelooks "github.com/SgtFlame/foundation/backend/features/game/looks"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/text/picture"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

// modelling is what models are made of looks with (forge 394f-2): the
// stand-in for a model that makes and looks, and the jobs that wait.
type modelling struct {
	cfg   settings
	eng   *engine.Engine
	p     *project.Projections
	files gamefiles.Store
	model *hands
	brush *brush
	cx    connectors.Deps
	made  recordsfiles.Files
	queue []live.Job
	left  int64 // credits left; negative: no credits here
}

type settings map[string]string

func (s settings) Resolved(_ features.ServiceArgs, section string) (json.RawMessage, error) {
	if s[section] == "" {
		return json.RawMessage(`{}`), nil
	}
	return json.RawMessage(s[section]), nil
}

// hands stand in for the model.
type hands struct {
	mu            sync.Mutex
	makes, checks []chatservice.ChatInput
	make, check   func(time int) (string, error)
}

func (h *hands) ChatModel() string { return "hands" }

func (h *hands) Complete(_ context.Context, in chatservice.ChatInput) (chatservice.ChatOutput, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	say, at := h.make, len(h.makes)+1
	if strings.HasPrefix(in.System, "You check") {
		say, at = h.check, len(h.checks)+1
		h.checks = append(h.checks, in)
	} else {
		h.makes = append(h.makes, in)
	}
	text, err := say(at)
	return chatservice.ChatOutput{Content: text, FinishReason: "stop", Usage: chatservice.Usage{InputTokens: 2000, OutputTokens: 1000}}, err
}

func (h *hands) Stream(ctx context.Context, in chatservice.ChatInput, _ func(chatservice.Delta) error) (chatservice.ChatOutput, error) {
	return h.Complete(ctx, in)
}

const priced = `{"models": [{"id": "m", "title": "Hands 3", "model": "m", "kind": "chat", "pricing": {"currency": "USD", "inputPerMTok": 1, "outputPerMTok": 4}},
 {"id": "b", "title": "Brush 2", "model": "brush", "kind": "image", "pricing": {"currency": "USD", "inputPerMTok": 0, "outputPerMTok": 30}}]}`

func (st *stack) modeller(reg *extensions.Registry, lore func() gamelore.Deps, p func() *project.Projections) {
	st.left = -1
	st.model = &hands{
		make: func(n int) (string, error) {
			return fmt.Sprintf(`{"parts":[{"what":"hull","shape":"box","size":[2,0.4,%d],"at":[0,0.2,0],"color":"8a6a42"}]}`, 3+n), nil
		},
		check: func(int) (string, error) { return found("there", "there"), nil },
	}
	st.cfg = settings{aisettings.ModelsID: priced, aisettings.LevelsID: `{"levels":[{"id":"standard","modelRef":"m","default":true}]}`, aisettings.PolicyID: `{}`}
	st.files = gamefiles.Store{
		JetStreamFor: func(context.Context, uint64) (jetstream.JetStream, error) { return p().JetStream(), nil },
		Look:         gamefiles.InProcess,
	}
	chat := chatimpl.New(chatimpl.WithProvider(st.model), chatimpl.WithConfig(st.cfg))
	toolsnodes.Contribute(reg, func() toolsnodes.Deps { return toolsnodes.Deps{Chat: chat, Registry: reg, Config: st.cfg} })
	images.Contribute(reg)
	images.ContributeNodes(reg, func() connectors.Deps { return st.cx })
	err := gamelooks.Contribute(reg, func() gamelooks.Deps {
		return gamelooks.Deps{
			Lore: lore(), Bus: func() *bus.Bus { return st.bus }, Files: func() gamefiles.Store { return st.files },
			Quoter: quote.Quoter{
				Config: func() config.Reader { return st.cfg },
				Graph:  func(a features.ServiceArgs, id string) (cognition.Graph, bool) { return st.eng.Graph(a, id) },
				Price: func(_ context.Context, _ features.Principal, m aisettings.Model, tk aisettings.Tokens, calls int) (credits.Quote, error) {
					return credits.Quote{Price: m.Pricing.CostMicros(tk) * int64(calls), Credits: st.left >= 0, Left: max(0, st.left)}, nil
				},
			},
			ImageModel: func() string { return "brush" }, Records: func() recordsfiles.Files { return st.made }, Engine: func() *engine.Engine { return st.eng }, Resize: picture.InProcess,
			Outbox: func(args features.ServiceArgs, area live.Area) error {
				return p().FollowNew(context.Background(), args.Principal.TenantID, area, "test_jobs", "The jobs of commits, for the test.", []string{live.StreamSubjects(args.Principal.TenantID, area)}, func(e live.Event) error {
					st.mu.Lock()
					defer st.mu.Unlock()
					st.queue = append(st.queue, e.Jobs...)
					return nil
				})
			},
		}
	})
	if err != nil {
		st.t.Fatal(err)
	}
}

// found is a check's answer, line by line.
func found(is ...string) string {
	lines := []obj{}
	for i, s := range is {
		if s != "" {
			lines = append(lines, obj{"n": i + 1, "is": s, "why": "as seen " + s})
		}
	}
	raw, _ := json.Marshal(obj{"lines": lines})
	return string(raw)
}

// call is one of the page's calls, and its result.
func (st *stack) call(as uint64, id string, args obj) (obj, error) {
	st.t.Helper()
	raw, _ := json.Marshal(args)
	for _, c := range live.Calls.All(st.reg) {
		if c.ID != id {
			continue
		}
		var out obj
		fail := c.Run(live.CallRun{ServiceArgs: user(as), Args: raw, Emit: func(_ string, v any) {
			raw, _ := json.Marshal(v)
			_ = json.Unmarshal(raw, &out)
		}})
		if fail != nil {
			return nil, errors.New(fail.Message)
		}
		return out, nil
	}
	st.t.Fatalf("no call %s", id)
	return nil, nil
}

func (st *stack) must(as uint64, id string, args obj) obj {
	st.t.Helper()
	out, err := st.call(as, id, args)
	if err != nil {
		st.t.Fatalf("%s: %v", id, err)
	}
	return out
}

// work runs the one job that waits, with its tries.
func (st *stack) work(graph string) {
	st.t.Helper()
	var j live.Job
	st.wait("a job", func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		if len(st.queue) == 0 {
			return false
		}
		j, st.queue = st.queue[0], st.queue[1:]
		return true
	})
	if j.Graph != graph {
		st.t.Fatalf("the job is %s, not %s", j.Graph, graph)
	}
	var in cognition.Values
	_ = json.Unmarshal(j.Inputs, &in)
	for try := 1; try <= 3; try++ {
		ctx := jobs.WithInfo(context.Background(), jobs.Info{ID: j.ID, Attempt: try})
		_, err := st.eng.Run(engine.RunArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: j.As.In(1)}, GraphID: j.Graph, Event: "event.call", Inputs: in})
		if err == nil {
			return
		}
		var f *jobs.Failure
		if !errors.As(err, &f) || !f.Retryable {
			st.t.Fatalf("job %s: %v", j.ID, err)
		}
	}
	st.t.Fatalf("job %s gave up", j.ID)
}

func (st *stack) wait(what string, ok func() bool) {
	st.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	st.t.Fatalf("waited too long: %s", what)
}

func (st *stack) idle(why string) {
	st.t.Helper()
	time.Sleep(150 * time.Millisecond)
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.queue) > 0 {
		st.t.Fatalf("%s, and a job waits: %+v", why, st.queue)
	}
}

// look is the making of Mara's model once it is as is says.
func (st *stack) look(w *watch, step string, rounds int) obj {
	st.t.Helper()
	return st.lookOf(w, "mara", step, rounds)
}

func (st *stack) lookOf(w *watch, of, step string, rounds int) obj {
	st.t.Helper()
	var out obj
	st.wait(fmt.Sprintf("step %q with %d rounds", step, rounds), func() bool {
		w.mu.Lock()
		raw := w.raw
		w.mu.Unlock()
		var all map[string]obj
		_ = json.Unmarshal(raw, &all)
		out = all[of]
		n, _ := out["rounds"].([]any)
		s, _ := out["step"].(string)
		return out != nil && s == step && len(n) == rounds
	})
	return out
}

// draw does what a browser does with a model that waits for it.
func (st *stack) draw(w *watch, round int) {
	st.t.Helper()
	st.drawOf(w, "mara", mara, round)
}

func (st *stack) drawOf(w *watch, of, target string, round int) {
	st.t.Helper()
	l := st.lookOf(w, of, "drawing", round)
	var b bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 8, 8))
	img.Set(round, 0, color.White)
	_ = png.Encode(&b, img)
	kept, err := st.files.Put(context.Background(), 1, &b)
	if err != nil {
		st.t.Fatal(err)
	}
	st.ok(1, "", "game.look.drawn", target, obj{"run": l["run"], "round": round, "picture": kept.SHA256})
}

// looked links a game to its story, whose Mara has a look of two lines that
// can be seen.
func (st *stack) looked() {
	st.t.Helper()
	say := entry(21, chronicle.TypeLook, "Mara", "A red coat to the knee\nOne arm\nVoice: low\nNobody says, so whoever makes it may choose: her hair")
	say.ParentID = 11
	st.bible = append(st.bible, say)
	st.linked()
}

const mara = "mill_look_mara"

// A line is missing at first and there the second time; a third try is not
// paid for. What was made is used as one change, and taken back as one.
func TestModelOfALook(t *testing.T) {
	st := newStack(t)
	st.looked()
	st.model.check = func(n int) (string, error) {
		if n == 1 {
			return found("there", "not there"), nil
		}
		return found("there", "there"), nil
	}
	of := obj{"game": "mill", "lore": "mara", "tries": 4}
	if q := st.must(1, "game.look.quote", of); q["model"] != "Hands 3" || q["most"] == "" || q["refused"] != nil {
		t.Fatalf("%v", q)
	}
	w := st.open(1, "game.looks", obj{"game": "mill"})
	other := st.open(2, "game.looks", obj{"game": "mill"})
	st.must(1, "game.look.make", of)
	if _, err := st.call(1, "game.look.make", of); err == nil {
		t.Fatal("two are made at once")
	}
	st.work("gameLookMake")
	st.look(w, "drawing", 1)
	st.idle("no browser has drawn it")
	if len(st.model.checks) != 0 {
		t.Fatal("a model was asked about a picture nobody has drawn")
	}
	said := st.model.makes[0].Messages[0].Content
	for what, want := range map[string]bool{"A red coat to the knee": true, "One arm": true, "low": false, "her hair": true, "She is deaf here.": true, "The model as it is": false} {
		if strings.Contains(said, want2(what)) != want {
			t.Errorf("%q: want %v in\n%s", what, want, said)
		}
	}
	st.draw(w, 1)
	st.work("gameLookReview")
	if in := st.model.checks[0]; len(in.Messages[0].Images) != 1 || len(in.Tools) != 0 {
		t.Fatalf("the check sees %d pictures and has %d tools", len(in.Messages[0].Images), len(in.Tools))
	}
	st.work("gameLookMake")
	if in := st.model.makes[1]; !strings.Contains(in.Messages[0].Content, "Not there: One arm (as seen not there)") || !strings.Contains(in.Messages[0].Content, `"size":[2,0.4,4]`) || len(in.Messages[0].Images) != 1 {
		t.Fatalf("the second try is told\n%s", in.Messages[0].Content)
	}
	st.draw(w, 2)
	st.work("gameLookReview")
	l := st.look(w, "ready", 2)
	st.idle("every line is there")
	if l["best"] != 2.0 || l["why"] != nil || l["cost"] == "" {
		t.Fatalf("%v", l)
	}
	raw, _ := json.Marshal(st.look(other, "ready", 2))
	if s := string(raw); strings.Contains(s, "red coat") || strings.Contains(s, "as seen") || !strings.Contains(s, `"hidden":true`) {
		t.Fatalf("who may not read the story is shown\n%s", s)
	}
	// Nothing of the game has changed until now
	if st.has("model/mara") {
		t.Fatal("the model is in the game before anybody said so")
	}
	if got := st.must(1, "game.look.use", obj{"game": "mill", "lore": "mara", "round": 2}); got["model"] != "mara" {
		t.Fatalf("%v", got)
	}
	st.wait("the model", func() bool { return st.has("model/mara") })
	if used, _ := st.look(w, "", 0)["used"].(obj); used["model"] != "mara" || len(used["lines"].([]any)) != 2 {
		t.Fatalf("%v", used)
	}
	if _, err := st.call(1, "game.look.use", obj{"game": "mill", "lore": "mara", "round": 2}); err == nil {
		t.Fatal("used twice")
	}
	if names := st.models(); names != `["mara"]` {
		t.Fatalf("the lore names %s", names)
	}
	st.must(1, "ops.undo", obj{"scope": "app:game_mill"})
	st.wait("both are taken back", func() bool { return !st.has("model/mara") && st.models() == "null" })
}

func want2(s string) string {
	if s == "low" {
		return "Voice"
	}
	return s
}

// What nobody could make better, or what was made badly, ends after the
// tries that were agreed to, with the best of them first.
func TestLookEndsWhenTheTriesAreUsedUp(t *testing.T) {
	st := newStack(t)
	st.looked()
	st.model.make = func(n int) (string, error) {
		if n == 2 {
			return `{"parts":[{"what":"hull","shape":"blob","size":[2],"at":[0,0,0],"color":"#8a6a42"}]}`, nil
		}
		return `{"parts":[{"what":"hull","shape":"box","size":[2,1,1],"at":[0,0.5,0],"color":"#8a6a42"}]}`, nil
	}
	st.model.check = func(n int) (string, error) {
		return []string{found("not there", "there"), found("not there", "not there")}[n-1], nil
	}
	w := st.open(1, "game.looks", obj{"game": "mill"})
	st.must(1, "game.look.make", obj{"game": "mill", "lore": "mara", "tries": 3, "note": "a taller mast"})
	if !st.modelTold(0, "a taller mast") {
		t.Fatal("the note is not told")
	}
	st.draw(w, 1)
	st.work("gameLookReview")
	st.work("gameLookMake") // which is no model, so nothing is drawn of it
	st.work("gameLookMake")
	if !strings.Contains(st.model.makes[2].Messages[0].Content, "What was made before could not be used") {
		t.Fatalf("the third try is not told what was wrong:\n%s", st.model.makes[2].Messages[0].Content)
	}
	st.draw(w, 3)
	st.work("gameLookReview")
	l := st.look(w, "ready", 3)
	st.idle("the tries are used up")
	if l["why"] != "tries" || l["best"] != 1.0 {
		t.Fatalf("why %v best %v", l["why"], l["best"])
	}
	// A person says the coat is there after all, and wants the arm looked at
	st.ok(1, "", "game.look.tick", mara, obj{"run": l["run"], "round": 1, "line": 0, "is": "there"})
	st.must(1, "game.look.make", obj{"game": "mill", "lore": "mara", "tries": 1, "round": 1})
	st.work("gameLookMake")
	if told := st.model.makes[3].Messages[0].Content; strings.Contains(told, "Not there: A red coat") || !strings.Contains(told, "The model as it is") {
		t.Fatalf("a person's word is not heard:\n%s", told)
	}
	l = st.look(w, "drawing", 1)
	st.ok(1, "", "game.look.stop", mara, obj{"run": l["run"]})
	st.idle("it was stopped")
}

func (st *stack) modelTold(i int, what string) bool {
	st.work("gameLookMake")
	return strings.Contains(st.model.makes[i].Messages[0].Content, what)
}

// Models the game has already are checked, by one call, and nothing is made.
func TestCheckAModelThereIs(t *testing.T) {
	st := newStack(t)
	st.looked()
	st.model.check = func(int) (string, error) { return found("there", ""), nil }
	w := st.open(1, "game.looks", obj{"game": "mill"})
	if _, err := st.call(1, "game.look.check", obj{"game": "mill", "lore": "mara", "model": "nothing"}); err == nil {
		t.Fatal("a model that is not there is checked")
	}
	st.must(1, "game.look.check", obj{"game": "mill", "lore": "mara", "model": "pin"})
	st.draw(w, 1)
	st.work("gameLookReview")
	l := st.look(w, "ready", 1)
	round, _ := json.Marshal(l["rounds"].([]any)[0].(obj)["review"])
	if !strings.Contains(string(round), `"is":"cannot tell","line":"One arm"`) || len(st.model.makes) != 0 {
		t.Fatalf("%s", round)
	}
	st.must(1, "game.look.use", obj{"game": "mill", "lore": "mara", "round": 1})
	st.wait("the lore names it", func() bool { return st.models() == `["pin"]` })
}

// Whom no model may be told of, none is; and nothing is begun that cannot be
// paid for.
func TestNoModelIsToldOfALook(t *testing.T) {
	st := newStack(t)
	st.looked()
	of := obj{"game": "mill", "lore": "mara"}
	refused := func(what string, as uint64, args obj, want string) {
		t.Helper()
		_, err := st.call(as, "game.look.make", args)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", what, err)
		}
	}
	refused("a reader of the game who may not read the story", 2, of, "may not read")
	refused("lore without a look", 1, obj{"game": "mill", "lore": "wind"}, "nobody has said yet")
	st.left = 10
	refused("no credits", 1, of, "not enough AI credits")
	st.left = -1
	st.cfg[aisettings.LevelsID] = `{"levels":[]}`
	refused("no model", 1, of, "No AI model")
	st.cfg[aisettings.LevelsID] = `{"levels":[{"id":"standard","modelRef":"m","default":true}]}`
	if len(st.model.makes) != 0 {
		t.Fatal("a model was asked")
	}
	// What can no longer be read when the job runs is not told either
	w := st.open(1, "game.looks", obj{"game": "mill"})
	st.must(1, "game.look.make", of)
	st.mu.Lock()
	st.bible = st.bible[:len(st.bible)-1]
	st.mu.Unlock()
	st.work("gameLookMake")
	if l := st.look(w, "failed", 0); !strings.Contains(l["why"].(string), "Nobody has said yet") || len(st.model.makes) != 0 {
		t.Fatalf("%v", l)
	}
	st.idle("it has ended")
}

func (st *stack) part(key string) json.RawMessage {
	st.t.Helper()
	w, err := game.ReadGame(context.Background(), st.p, 1, "mill")
	if err != nil || w == nil {
		st.t.Fatal(err)
	}
	return w.Parts[key].Value
}

func (st *stack) has(key string) bool { return st.part(key) != nil }

// models are the models Mara's lore names.
func (st *stack) models() string {
	var l obj
	_ = json.Unmarshal(st.part("lore/mara"), &l)
	raw, _ := json.Marshal(l["models"])
	return string(raw)
}
