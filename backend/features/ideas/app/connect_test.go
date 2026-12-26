package ideasapp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	ideasapp "github.com/SgtFlame/foundation/backend/features/ideas/app"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// model stands in for the AI: it answers what the test says, and keeps
// what it was asked.
type model struct {
	chatservice.Service
	mu     sync.Mutex
	answer func(ideas []map[string]any) string // the reply to a list of ideas
	asked  []chatservice.CompleteArgs
}

func (m *model) Complete(a chatservice.CompleteArgs) chatservice.CompleteResponse {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked = append(m.asked, a)
	if m.answer == nil {
		return chatservice.CompleteResponse{Common: features.ServiceResponse{Code: 503, Message: "no model"}}
	}
	_, list, _ := strings.Cut(a.Messages[len(a.Messages)-1].Content, "<ideas>")
	list, _, _ = strings.Cut(list, "</ideas>")
	var ideas []map[string]any
	_ = json.Unmarshal([]byte(list), &ideas)
	return chatservice.CompleteResponse{Common: features.OK(), Model: "m", FinishReason: "stop", Message: chatservice.Message{Role: chatservice.RoleAssistant, Content: m.answer(ideas)}}
}

func me(who uint64) string { return fmt.Sprint(who) }

// Near an idea are others by meaning, found without a model; one joined to
// it, or said not to go with it, is not shown again, to that person alone.
func TestNear(t *testing.T) {
	s := newStack(t)
	hotel := s.idea(ana, map[string]any{"title": "Lighthouse hotel by the harbour"})
	stamps := s.idea(ana, map[string]any{"title": "Lighthouse stamps by the harbour"})
	lamp := s.idea(ana, map[string]any{"title": "Lighthouse lamp"})
	hidden := s.idea(bo, map[string]any{"title": "Lighthouse hotel by the harbour, too"})
	near := func(who uint64, id string) string {
		var out cards
		s.ask(who, "near", map[string]any{"id": id}, &out)
		return titles(out.Ideas)
	}
	until(t, "the search is open", func() bool {
		_, _, failed := s.subs.Once(person(ana), "ideas.near", json.RawMessage(`{"id":"`+hotel+`"}`))
		return failed == nil
	})
	until(t, "both are near", func() bool {
		t.Log(near(ana, hotel))
		return near(ana, hotel) == "Lighthouse stamps by the harbour, Lighthouse lamp"
	})
	want(t, "near bo's", near(bo, hidden), "")
	want(t, "near one bo may not read", near(bo, hotel), "")
	s.refused(bo, "link.apart", hotel, map[string]any{"to": hidden}, "no idea")

	s.as(ana, "link.apart", hotel, map[string]any{"to": stamps})
	s.as(ana, "link.apart", stamps, map[string]any{"to": hotel})
	want(t, "with one set apart", near(ana, hotel), "Lighthouse lamp")
	want(t, "from the other side", near(ana, stamps), "Lighthouse lamp")
	if w := s.read(ana, hotel); len(w.Joined) != 0 {
		t.Errorf("an idea set apart is joined: %+v", w.Joined)
	}
	s.as(ana, "link.set", lamp, map[string]any{"to": hotel})
	want(t, "with one joined", near(ana, hotel), "")
	s.as(ana, "link.apart", hotel, map[string]any{"to": stamps, "undo": true})
	want(t, "taken back", near(ana, hotel), "Lighthouse stamps by the harbour")
	s.as(ana, "idea.delete", stamps, nil)
	want(t, "with one deleted", near(ana, hotel), "")
	if len(s.model.asked) != 0 {
		t.Error("a model was asked")
	}
}

type threads struct {
	State, Error string
	Read         int
	Threads      []struct {
		Name, About string
		Ideas       []card
	}
}

// Threads come from the person's own ideas alone; one that names an idea
// there is not, or fewer than three, is dropped. A catalog is made of one
// in a step.
func TestThreads(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	found := func(who uint64) *threads {
		var out *threads
		s.ask(who, "threads", map[string]any{}, &out)
		return out
	}
	look := func() *threads {
		t.Helper()
		s.as(ana, "threads.look", me(ana), nil)
		until(t, "the ideas are looked through", func() bool { return found(ana).State != "reading" })
		return found(ana)
	}
	s.idea(bo, map[string]any{"title": "Bo's midnight secret"})
	shared := s.idea(bo, map[string]any{"title": "Bo's shared one"})
	shelf := s.catalog(bo, "Open")
	s.as(bo, "catalog.put", shelf, map[string]any{"idea": shared})
	s.as(bo, "catalog.share", shelf, map[string]any{"everyone": "read"})
	s.idea(ana, map[string]any{"title": "Night bakery", "body": "open **while** the town sleeps"})
	s.idea(ana, map[string]any{"title": "Moon garden"})
	s.refused(ana, "threads.look", me(ana), nil, "too few")
	owls := s.idea(ana, map[string]any{"title": "Owl post"})
	s.idea(ana, map[string]any{"title": "Tax form"})
	gone := s.idea(ana, map[string]any{"title": "Forgotten"})
	s.as(ana, "idea.delete", gone, nil)
	if found(ana) != nil {
		t.Error("there are threads nobody asked for")
	}
	s.refused(owner, "threads.look", me(ana), nil, "own user id")

	if r := look(); r.State != "failed" || r.Error == "" { // no model
		t.Errorf("without a model it says %+v", r)
	}
	s.model.answer = func(ideas []map[string]any) string {
		ref := map[string]string{}
		for _, i := range ideas {
			ref[fmt.Sprint(i["title"])] = fmt.Sprint(i["ref"])
		}
		night := []string{ref["Night bakery"], ref["Moon garden"], ref["Owl post"]}
		raw, _ := json.Marshal(map[string]any{"threads": []any{
			map[string]any{"name": "Open at night", "about": "They wake when others sleep.", "ideas": night},
			map[string]any{"name": "Invented", "about": "x", "ideas": append(slices.Clone(night), "i99")},
			map[string]any{"name": "Only two", "about": "x", "ideas": append(slices.Clone(night[:2]), night[0])},
		}})
		return string(raw)
	}
	r := look()
	if r.State != "ready" || r.Read != 4 || len(r.Threads) != 1 || r.Threads[0].Name != "Open at night" || titles(r.Threads[0].Ideas) != "Night bakery, Moon garden, Owl post" {
		t.Fatalf("it found %+v", r)
	}
	last := s.model.asked[len(s.model.asked)-1]
	if text := last.Messages[0].Content; strings.Contains(text, "Bo's") || strings.Contains(text, "Forgotten") || !strings.Contains(text, "open while the town sleeps") {
		t.Errorf("the model read %s", text)
	}
	if !last.Meta.Private || last.Principal.UserID != ana {
		t.Errorf("the model was asked as %+v, %+v", last.Principal, last.Meta)
	}
	if found(owner) != nil || found(bo) != nil {
		t.Error("someone else reads ana's threads")
	}
	// What an administrator may read of the jobs says nothing of the ideas
	for _, trace := range append(s.traces(), fmt.Sprintf("%+v", s.allJobs())) {
		for _, word := range []string{"bakery", "at night", "Moon"} {
			if strings.Contains(trace, word) {
				t.Errorf("%q is in a job or its trace: %.400s", word, trace)
			}
		}
	}

	// The command checks again, whatever the graph says
	s.refused(ana, "threads.found", me(ana), map[string]any{"threads": []any{}}, "nobody is waiting")
	a := s.idea(ana, map[string]any{"title": "Another"})
	s.refused(ana, "catalog.gather", me(uint64(features.NewTSID())), map[string]any{"name": "Mine", "ideas": []string{a, shared}}, "of yours")
	var ids []string
	for _, i := range r.Threads[0].Ideas {
		ids = append(ids, i.ID)
	}
	made := s.as(ana, "catalog.gather", me(uint64(features.NewTSID())), map[string]any{"name": "Open at night", "ideas": append(ids, ids[0])})
	want(t, "the shelf", titles(s.open(ana, made).Ideas), "Night bakery, Moon garden, Owl post")
	if s.open(owner, made) != nil {
		t.Error("the shelf is not private")
	}
	want(t, "still loose", s.list(ana, map[string]any{"loose": true}), "Another, Tax form")
	s.as(ana, "catalog.put", made, map[string]any{"idea": a, "before": ids[1]})
	want(t, "with one put between", titles(s.open(ana, made).Ideas), "Night bakery, Another, Moon garden, Owl post")

	s.as(ana, "idea.delete", owls, nil)
	want(t, "with one deleted", titles(found(ana).Threads[0].Ideas), "Night bakery, Moon garden")
	s.as(ana, "threads.forget", me(ana), nil)
	if found(ana) != nil {
		t.Error("the threads were not forgotten")
	}
}

type back struct {
	On    bool
	Next  string
	Ideas []struct {
		card
		CaughtAt string
		Shelves  []string
	}
}

// Ideas come back once a week to who asked for it, once however many
// processes do it, and to nobody else.
func TestBack(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	s.runTriggersAs("b")
	app := features.ServiceArgs{Ctx: context.Background(), Principal: features.AppPrincipal(features.LocalTenantID, ideasapp.AppID)}
	raw := func(entity, id string, set map[string]any) {
		t.Helper()
		if r := s.tryAs(app, "record.update", id, map[string]any{"entity": entity, "set": set}); r.Common.Code >= 300 {
			t.Fatalf("%s %s: %s", entity, id, r.Common.Message)
		}
	}
	ago := func(days int) string {
		return time.Now().Add(-time.Duration(days) * 24 * time.Hour).UTC().Format(time.RFC3339)
	}
	shown := func(who uint64) (b back, names string) {
		t.Helper()
		s.ask(who, "back", map[string]any{}, &b)
		var l []string
		for _, i := range b.Ideas {
			l = append(l, i.Title)
		}
		return b, strings.Join(l, ", ")
	}
	told := func(who uint64) int {
		t.Helper()
		if err := notifications.Ensure(context.Background(), s.data, features.LocalTenantID); err != nil {
			t.Fatal(err)
		}
		v, _, failed := s.subs.Once(person(who), notifications.MineQuery, json.RawMessage(`{}`))
		if failed != nil {
			t.Fatal(failed.Message)
		}
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), "Idea ") {
			t.Errorf("the note names an idea: %s", b)
		}
		return strings.Count(string(b), `"link":"workbench:ideas/back"`)
	}
	hour := func() { // several processes at the same hour
		t.Helper()
		var all sync.WaitGroup
		for range 4 {
			all.Go(func() {
				g := s.graphs["ideas-onBack"]
				if _, err := s.eng.Run(engine.RunArgs{ServiceArgs: app, Graph: &g, Event: "live.onSchedule", Inputs: cognition.Values{"time": time.Now().UTC().Format(time.RFC3339)}}); err != nil {
					t.Error(err)
				}
			})
		}
		all.Wait()
	}

	ids := map[string]string{}
	for i, k := range []string{"story", "story", "story", "place", "story", "story", "shop", "place", "story"} {
		name := fmt.Sprintf("Idea %d", i)
		ids[name] = s.idea(ana, map[string]any{"title": name, "kind": k})
		raw("idea", ids[name], map[string]any{"spark": ago(100 - i)})
	}
	s.idea(ana, map[string]any{"title": "Fresh"})
	growing := s.idea(ana, map[string]any{"title": "Growing", "state": "growing"})
	raw("idea", growing, map[string]any{"spark": ago(300)})
	s.as(ana, "idea.set", ids["Idea 6"], map[string]any{"state": "resting"})
	shelf := s.catalog(ana, "Shelf")
	s.as(ana, "catalog.put", shelf, map[string]any{"idea": ids["Idea 0"]})

	hour()
	if b, names := shown(ana); b.On || names != "" {
		t.Errorf("ideas came back unasked: %+v", b)
	}
	s.refused(owner, "back.set", me(ana), map[string]any{"on": true}, "own user id")
	s.as(ana, "back.set", me(ana), map[string]any{"on": true})
	b, names := shown(ana)
	want(t, "the first ones", names, "Idea 0, Idea 3, Idea 6")
	if len(b.Ideas[0].Shelves) != 1 || b.Ideas[0].CaughtAt == "" || !b.On {
		t.Errorf("they say %+v", b)
	}
	s.refused(ana, "back.bring", me(ana), map[string]any{"due": b.Next}, "only the app")
	if r := s.tryAs(app, "ideas.back.bring", me(ana), map[string]any{"due": b.Next}); r.Common.Code < 300 {
		t.Error("they came back a week early")
	}
	hour()
	if _, now := shown(ana); now != names || told(ana) != 0 {
		t.Errorf("before a week there are %s, told %d times", now, told(ana))
	}

	// Loving one wakes it, resting one keeps it, and both leave the card
	s.as(ana, "back.answer", me(ana), map[string]any{"idea": ids["Idea 6"], "answer": "love"})
	s.as(ana, "back.answer", me(ana), map[string]any{"idea": ids["Idea 0"], "answer": "rest"})
	s.refused(ana, "back.answer", me(ana), map[string]any{"idea": ids["Idea 1"], "answer": "rest"}, "came back")
	_, names = shown(ana)
	want(t, "after two answers", names, "Idea 3")
	if a, c := s.read(ana, ids["Idea 6"]).State, s.read(ana, ids["Idea 0"]).State; a != "loose" || c != "resting" {
		t.Errorf("they are %s and %s", a, c)
	}
	if l := s.list(ana, nil); !strings.HasPrefix(l, "Idea 6, Fresh") {
		t.Errorf("the one loved is not alive now: %s", l)
	}

	// Nineteen days on, once, and next at the same hour of the week
	raw("ideaPerson", me(ana), map[string]any{"backNext": ago(12)})
	hour()
	until(t, "ana is told", func() bool { return told(ana) == 1 })
	b, names = shown(ana)
	want(t, "the next ones", names, "Idea 1, Idea 4, Idea 7")
	if next, err := time.Parse(time.RFC3339, b.Next); err != nil || time.Until(next).Round(time.Hour) != 48*time.Hour {
		t.Errorf("the next come %s (%v)", b.Next, err)
	}
	hour()
	time.Sleep(300 * time.Millisecond)
	if n := told(ana); n != 1 {
		t.Errorf("ana is told %d times", n)
	}
	// When all came lately, they begin again, but not with those shown now
	for n, is := range []string{"Idea 2, Idea 5, Idea 8", "Idea 0, Idea 1, Idea 3"} {
		raw("ideaPerson", me(ana), map[string]any{"backNext": ago(1 + n)})
		hour()
		_, names = shown(ana)
		want(t, "then", names, is)
		until(t, "ana is told again", func() bool { return told(ana) == n+2 })
	}

	// Off is off
	s.as(ana, "back.set", me(ana), map[string]any{"on": false})
	if b, names := shown(ana); b.On || names != "" {
		t.Errorf("turned off they still come: %+v", b)
	}
	raw("ideaPerson", me(ana), map[string]any{"backNext": ago(1)})
	hour()
	if told(ana) != 3 || told(bo) != 0 || told(owner) != 0 {
		t.Error("a note was sent to someone who did not ask")
	}
	if found, err := data.Find(person(owner), s.data, data.Query{Entity: "ideaPerson"}); err != nil || len(found.Records) != 0 {
		t.Errorf("an administrator reads who asked: %+v (%v)", found.Records, err)
	}
}
