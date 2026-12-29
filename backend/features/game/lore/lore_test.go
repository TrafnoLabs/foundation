package gamelore_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
)

type obj = map[string]any

type stack struct {
	t       *testing.T
	bus     *bus.Bus
	subs    *subscribe.Subscriptions
	changes *chronicle.Changes
	mu      sync.Mutex
	bible   []chronicle.Entry // of the story "harbour", which person 1 may read and person 2 may not
}

func user(id uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: 1}}
}

func entry(id uint64, typ, title, summary string) chronicle.Entry {
	e := chronicle.Entry{Type: typ, Title: title, ShortSummary: summary, Status: chronicle.StatusActive, Scope: chronicle.ScopeProject + "harbour", Fields: "{}"}
	e.ID = id
	return e
}

func newStack(t *testing.T) *stack {
	st := &stack{t: t, changes: chronicle.NewChanges(), bible: []chronicle.Entry{
		entry(11, "character", "Mara", "She keeps the ferry."), entry(12, "place", "The slip", "Where the ferry lands."),
	}}
	waiting := entry(13, "character", "Somebody proposed", "")
	waiting.Status = chronicle.StatusProposed
	st.bible = append(st.bible, waiting)
	reg := extensions.NewRegistry()
	var p *project.Projections
	var nodes livenodes.Deps
	var draft drafts.Deps
	cognitionnodes.Contribute(reg)
	drafts.Contribute(reg, func() drafts.Deps { return draft })
	livenodes.Contribute(reg, func() livenodes.Deps { return nodes })
	game.ContributeAccess(reg)
	game.Contribute(reg, func() game.Deps { return game.Deps{Store: p} })
	branches.Contribute(reg, func() branches.Deps { return branches.Deps{Projections: p} })
	ops.Contribute(reg)
	ops.ContributeUndo(reg, func() ops.Deps { return ops.Deps{Bus: st.bus, Store: p} })
	gamelore.Contribute(reg, func() gamelore.Deps {
		return gamelore.Deps{Changes: st.changes, Title: func(features.ServiceArgs, string) string { return "The harbour" },
			Bible: func(args features.ServiceArgs, project string) chronicleservice.BibleResponse {
				if project != "harbour" || args.Principal.UserID != 1 {
					return chronicleservice.BibleResponse{Common: features.ServiceResponse{Code: http.StatusNotFound}}
				}
				st.mu.Lock()
				defer st.mu.Unlock()
				types := []chronicle.EntryType{}
				for _, t := range chronicle.Starters[0].Types {
					if t.ID == "character" || t.ID == "place" {
						types = append(types, t)
					}
				}
				return chronicleservice.BibleResponse{Common: features.OK(), Write: true, Entries: append([]chronicle.Entry{}, st.bible...), Types: types}
			}}
	})
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, cognition.Models()...); err != nil {
		t.Fatal(err)
	}
	p = project.New(natsd.StartTest(t).JS(), reg)
	t.Cleanup(p.Close)
	st.bus, st.subs = bus.New(p), subscribe.New(p, reg)
	eng := engine.New(traces.In(gdb), reg, nil)
	eng.SetSource(drafts.Source{Store: p})
	draft = drafts.Deps{Engine: eng, Projections: p}
	nodes = livenodes.Deps{Engine: eng, Bus: st.bus, Subscriptions: st.subs, Store: p}
	st.bus.Resolve = livenodes.CommandFor(func() livenodes.Deps { return nodes })
	return st
}

func (st *stack) send(as uint64, branch, typ, target string, args any) (bus.Result, string) {
	st.t.Helper()
	raw, _ := json.Marshal(args)
	app, id := "", fmt.Sprintf("t%d", features.NewTSID())
	if branch != "" {
		app = game.BranchOwner("mill")
	}
	res := st.bus.Execute(bus.Request{ServiceArgs: user(as), ID: id, Type: typ, Target: target, App: app, Branch: branch, Args: raw})
	if res.Common.Code >= 300 && len(res.Problems) > 0 {
		return res, res.Problems[0].Code
	}
	return res, res.Common.ErrorCode
}

func (st *stack) ok(as uint64, branch, typ, target string, args any) {
	st.t.Helper()
	if res, code := st.send(as, branch, typ, target, args); res.Common.Code >= 300 {
		st.t.Fatalf("%s: %s %s %+v", typ, code, res.Common.Message, res.Problems)
	}
}

func (st *stack) entry(id uint64, change func(*chronicle.Entry)) {
	st.mu.Lock()
	for i := range st.bible {
		if st.bible[i].ID == id {
			change(&st.bible[i])
		}
	}
	st.mu.Unlock()
	st.changes.Publish(chronicle.Changed{TenantID: 1, Scope: chronicle.ScopeProject + "harbour", EntryID: id})
}

// watch is one person's open query.
type watch struct {
	mu     sync.Mutex
	raw    json.RawMessage
	failed string
}

func (w *watch) Snapshot(data any, _ live.Position) { w.set(data) }
func (w *watch) Change(d live.Delta, _ live.Position) {
	if d.Op == "replace" {
		w.set(d.Value)
	}
}
func (w *watch) Failed(resp features.ServiceResponse) {
	w.mu.Lock()
	w.failed = resp.Message
	w.mu.Unlock()
}
func (w *watch) set(v any) {
	raw, _ := json.Marshal(v)
	w.mu.Lock()
	w.raw = raw
	w.mu.Unlock()
}

func (st *stack) watch(as uint64, branch string) *watch {
	st.t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	st.t.Cleanup(stop)
	args, w := user(as), &watch{}
	args.Ctx = ctx
	raw, _ := json.Marshal(obj{"game": "mill", "branch": branch})
	if fail := st.subs.Open(subscribe.OpenArgs{ServiceArgs: args, Query: gamelore.Query, Params: raw, Sink: w}); fail != nil {
		st.t.Fatal(fail.Message)
	}
	return w
}

// until waits for the view to be as it should.
func (st *stack) until(w *watch, what string, is func(gamelore.View) bool) gamelore.View {
	st.t.Helper()
	var v gamelore.View
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		w.mu.Lock()
		raw, failed := w.raw, w.failed
		w.mu.Unlock()
		if failed != "" {
			st.t.Fatalf("%s: %s", what, failed)
		}
		v = gamelore.View{}
		if len(raw) > 0 && json.Unmarshal(raw, &v) == nil && is(v) {
			return v
		}
	}
	st.t.Fatalf("not so: %s; it is %s", what, w.raw)
	return v
}

func state(id string) func(v gamelore.View) string {
	return func(v gamelore.View) string {
		for _, l := range v.Lore {
			if l.ID == id {
				return l.State
			}
		}
		return ""
	}
}

func part(id string, value obj) obj {
	value["id"] = id
	return obj{"game": "mill", "kind": "lore", "id": id, "value": value}
}

func TestLoreBesideABible(t *testing.T) {
	st := newStack(t)
	if _, code := st.send(1, "", "game.lore.link", "mill", obj{"project": "harbour"}); code != "game_not_found" {
		t.Errorf("a game that is not there: %q", code)
	}
	st.ok(1, "", "game.create", "mill", obj{"title": "The mill", "from": "sample"})
	ann, ben := st.watch(1, ""), st.watch(2, "")
	st.until(ann, "linked to nothing", func(v gamelore.View) bool { return v.Game == "mill" && v.Story == nil })
	st.ok(1, "", "game.putPart", "mill_lore_wind", part("wind", obj{"title": "The wind", "kind": "rule"}))
	st.until(ann, "the game's own", func(v gamelore.View) bool { return state("wind")(v) == gamelore.StateOwn })

	// Only who may read a story takes a game's world from it
	if _, code := st.send(2, "", "game.lore.link", "mill", obj{"project": "harbour"}); code != "story_not_found" {
		t.Errorf("a story Ben may not read: %q", code)
	}
	st.ok(1, "", "game.lore.link", "mill", obj{"project": "harbour"})
	v := st.until(ann, "the story's entries", func(v gamelore.View) bool { return v.Story != nil && v.Story.Read && len(v.Entries) == 2 })
	if v.Story.Title != "The harbour" || v.Entries[0].Title != "Mara" || v.Entries[0].Part != "" || len(v.Types) != 2 || v.Types[0].Lore != "person" {
		t.Errorf("the story is %+v, its kinds %+v, its entries %+v", v.Story, v.Types, v.Entries)
	}
	mark := v.Entries[0].Mark

	st.ok(1, "", "game.putPart", "mill_lore_mara", part("mara", obj{"title": "Mara", "kind": "person", "dialogues": []string{"miller"}, "entry": "11", "seen": mark}))
	st.until(ann, "Mara is in the game", func(v gamelore.View) bool {
		return state("mara")(v) == gamelore.StateSame && v.Entries[0].Part == "mara"
	})

	// Who may not read the story sees the game's side and no word of it
	st.until(ben, "Ben sees the game's side", func(v gamelore.View) bool { return state("mara")(v) == gamelore.StateHidden && !v.Story.Read })
	for _, not := range []string{"harbour\",\"title", "The harbour", "slip", "keeps the ferry", mark + `","part`} {
		if strings.Contains(string(ben.raw), not) {
			t.Errorf("Ben sees %q in %s", not, ben.raw)
		}
	}

	// Changed in the story, looked at, and gone from it
	st.entry(11, func(e *chronicle.Entry) { e.ShortSummary = "She kept the ferry." })
	v = st.until(ann, "Mara was changed", func(v gamelore.View) bool { return state("mara")(v) == gamelore.StateChanged })
	st.ok(1, "", "game.changePart", "mill_lore_mara", obj{"game": "mill", "kind": "lore", "id": "mara", "set": obj{"seen": v.Entries[0].Mark}})
	st.until(ann, "Mara was looked at", func(v gamelore.View) bool { return state("mara")(v) == gamelore.StateSame })
	st.entry(11, func(e *chronicle.Entry) { e.Status = chronicle.StatusProposed })
	st.until(ann, "Mara is gone", func(v gamelore.View) bool { return state("mara")(v) == gamelore.StateGone })
	st.entry(11, func(e *chronicle.Entry) { e.Status = chronicle.StatusActive })

	// A branch's lore is the branch's, beside the same story
	st.ok(1, "", "game.branch.create", "", obj{"game": "mill", "name": "slip"})
	st.ok(1, "slip", "game.putPart", "mill_lore_slip", part("slip", obj{"title": "The slip", "kind": "place", "entry": "12"}))
	st.until(st.watch(1, "slip"), "the slip is on the branch", func(v gamelore.View) bool { return state("slip")(v) == gamelore.StateChanged && len(v.Lore) == 3 })
	if v := st.until(ann, "main is as it was", func(v gamelore.View) bool { return state("mara")(v) == gamelore.StateSame }); len(v.Lore) != 2 {
		t.Errorf("main has %+v", v.Lore)
	}

	// Taken apart: the game keeps its lore, and linked again all is as it was
	st.ok(1, "", "game.lore.unlink", "mill", obj{})
	st.until(ann, "taken apart", func(v gamelore.View) bool { return v.Story == nil && state("mara")(v) == gamelore.StateHidden })
	st.ok(1, "", "game.lore.link", "mill", obj{"project": "harbour"})
	st.until(ann, "linked again", func(v gamelore.View) bool { return state("mara")(v) == gamelore.StateSame })
}
