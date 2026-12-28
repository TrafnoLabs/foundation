package installs_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/updates"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// later is the next release of a package.
func later(p updates.Package, digest string, change func(key string, state map[string]any)) updates.Package {
	out := p
	out.Digest, out.Parts = digest, nil
	for _, s := range p.Parts {
		var state map[string]any
		_ = json.Unmarshal(s.State, &state)
		change(s.Key(), state)
		s.State, _ = json.Marshal(state)
		out.Parts = append(out.Parts, s)
	}
	return out
}

// add puts a text at the end of the page in a draft's state.
func add(state map[string]any, key string) {
	root := state["prefab"].(map[string]any)["template"].(map[string]any)
	root["children"] = append(root["children"].([]any), map[string]any{"key": key, "type": "mui.text", "props": map[string]any{"text": key}})
}

func onPage(path string) updates.Place {
	return updates.Place{Type: "prefab", ID: "myTasks", Path: "prefab:myTasks.template.children[" + path}
}

func (f *fixture) app() branches.App {
	f.t.Helper()
	a, err := branches.AppOf(context.Background(), f.p, 1, "tasks")
	if err != nil {
		f.t.Fatal(err)
	}
	return a
}

// choose takes a package but for the changes declined.
func (f *fixture) choose(p updates.Package, c updates.Choice, picks ...updates.Pick) error {
	f.t.Helper()
	some, err := p.Without(f.app(), c.Decision())
	if err != nil {
		f.t.Fatal(err)
	}
	return f.take(some, false, picks...)
}

func (f *fixture) reviewChoice(p updates.Package, c updates.Choice) updates.Review {
	f.t.Helper()
	dry := served()
	dry.Ctx = bus.WithDry(dry.Context(), f.bus.Dry())
	r, err := updates.ReviewChoice(served(), dry, f.updateDeps(), f.app(), p, nil, c, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fixture) shows(what string, want map[string]string) {
	f.t.Helper()
	got := f.texts()
	for k, v := range want {
		if v == "" && got[k] != nil || v != "" && got[k] != v {
			f.t.Fatalf("%s: %v, want %v", what, got, want)
		}
	}
}

// A release is taken without one of its changes. What was left is offered
// with the next release, is not brought by an update nobody chose in, and is
// asked about anew once it has changed (forge 97d-1).
func TestUpdateWithoutAChange(t *testing.T) {
	f := setup(t)
	one := f.ship()
	f.say("note", "Ours")
	two := later(one, "two", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "title", "Theirs")
			add(s, "estimate")
		}
	})
	title, estimate := onPage("title].props.text"), onPage("estimate]")
	both := []updates.Change{{ID: "title", Places: []updates.Place{title}}, {ID: "estimate", Places: []updates.Place{estimate}}}
	c := updates.Choice{Decided: true, Changes: both, Declined: []string{"estimate"}}
	r := f.reviewChoice(two, c)
	if len(r.Places) != 2 || !slices.Contains(r.Places, title) || !slices.Contains(r.Places, estimate) || len(r.Along)+len(r.Why)+len(r.Clashes) != 0 ||
		len(r.New) != 1 || len(r.New[0].Lines) != 1 || !strings.Contains(r.New[0].Lines[0], "Theirs") {
		t.Fatalf("review: %+v", r)
	}
	if err := f.choose(two, c); err != nil {
		t.Fatal(err)
	}
	f.shows("without the estimate", map[string]string{"title": "Theirs", "note": "Ours", "estimate": ""})
	if a := f.app(); len(a.Own) != 1 || len(a.Vendor.Left) != 1 || a.Vendor.Left[0].Path != estimate.Path {
		t.Fatalf("what they left counts as theirs: %+v, left %+v", a.Own, a.Vendor.Left)
	}

	// An update by somebody who was not asked leaves it too
	three := later(two, "three", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "title", "Theirs, better")
		}
	})
	if err := f.choose(three, updates.Choice{}); err != nil {
		t.Fatal(err)
	}
	f.shows("the next one", map[string]string{"title": "Theirs, better", "note": "Ours", "estimate": ""})

	// Taken now, of the same release
	if r := f.reviewChoice(three, updates.Choice{Decided: true}); len(r.Places) != 1 || r.Places[0] != estimate {
		t.Fatalf("what is left to take: %+v", r.Places)
	}
	if err := f.choose(three, updates.Choice{Decided: true}); err != nil {
		t.Fatal(err)
	}
	f.shows("with the estimate", map[string]string{"title": "Theirs, better", "note": "Ours", "estimate": "estimate"})

	// One that changed since it was left is new again
	left := updates.Choice{Decided: true, Changes: []updates.Change{{ID: "x", Places: []updates.Place{onPage("who]")}}}, Declined: []string{"x"}}
	four := later(three, "four", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			add(s, "who")
		}
	})
	if err := f.choose(four, left); err != nil {
		t.Fatal(err)
	}
	f.shows("without who", map[string]string{"who": ""})
	if err := f.choose(later(four, "five", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "who", "Who it waits for")
		}
	}), updates.Choice{}); err != nil {
		t.Fatal(err)
	}
	f.shows("who, changed", map[string]string{"who": "Who it waits for", "note": "Ours"})
}

// Leaving a new part leaves what shows it too, by name.
func TestUpdateLeavesWhatStandsOnIt(t *testing.T) {
	f := setup(t)
	one := f.ship()
	f.say("note", "Ours")
	two := later(one, "two", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "title", "Theirs")
			root := s["prefab"].(map[string]any)["template"].(map[string]any)
			root["children"] = append(root["children"].([]any), map[string]any{"key": "badge", "type": "prefab.taskBadge"})
		}
	})
	for _, s := range one.Parts {
		if s.Key() == "prefab.myTasks" {
			var state map[string]any
			_ = json.Unmarshal(s.State, &state)
			def := state["prefab"].(map[string]any)
			def["id"], def["name"] = "taskBadge", "Task badge"
			delete(def, "queries")
			def["template"] = map[string]any{"key": "root", "type": "mui.text", "props": map[string]any{"text": "badge"}}
			state["id"], state["published"], state["publishedRev"] = "taskBadge", 0, 0
			s.ID = "taskBadge"
			s.State, _ = json.Marshal(state)
			two.Parts = append(two.Parts, s)
		}
	}
	c := updates.Choice{Decided: true, Changes: []updates.Change{
		{ID: "title", Places: []updates.Place{onPage("title].props.text")}},
		{ID: "badge", Places: []updates.Place{{Type: "prefab", ID: "taskBadge", Path: "prefab:taskBadge"}}},
		{ID: "shown", Places: []updates.Place{onPage("badge]")}},
	}, Declined: []string{"badge"}}
	r := f.reviewChoice(two, c)
	if !slices.Equal(r.Along, []string{"shown"}) || len(r.Why) != 0 {
		t.Fatalf("leaving the badge leaves %v as well (%v)", r.Along, r.Why)
	}
	if r := f.reviewChoice(two, updates.Choice{Decided: true, Changes: c.Changes, Declined: []string{"title"}}); len(r.Along)+len(r.Why) != 0 {
		t.Fatalf("leaving the title leaves %v as well (%v)", r.Along, r.Why)
	}
	if err := f.choose(two, c); err == nil {
		t.Fatal("a page that shows what is not there was published")
	}
	c.Declined = append(c.Declined, r.Along...)
	if err := f.choose(two, c); err != nil {
		t.Fatal(err)
	}
	f.shows("without the badge", map[string]string{"title": "Theirs", "note": "Ours"})
}

// An update is taken back whole: what the tenant changed before and after
// it stays, and where something of theirs stands on it, that is named.
func TestTakeAnUpdateBack(t *testing.T) {
	f := setup(t)
	one := f.ship()
	f.say("note", "Ours")
	two := later(one, "two", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "title", "Theirs")
			add(s, "estimate")
		}
	})
	back := func() *updates.Package {
		t.Helper()
		p, err := updates.Back(served(), f.updateDeps(), f.app(), "Tasks")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if back() != nil {
		t.Fatal("there is an update to take back before any was taken")
	}
	if err := f.take(two, false); err != nil {
		t.Fatal(err)
	}
	f.say("note", "Ours, later")
	was := f.installed()
	if err := f.take(*back(), false); err != nil {
		t.Fatal(err)
	}
	f.shows("taken back", map[string]string{"title": "title", "note": "Ours, later", "estimate": ""})
	if f.installed() != was+1 || back() != nil {
		t.Fatalf("version %d after %d; another to take back: %v", f.installed(), was, back())
	}
	// The same release can be taken again
	if err := f.choose(two, updates.Choice{}); err != nil {
		t.Fatal(err)
	}
	f.shows("taken again", map[string]string{"title": "Theirs", "note": "Ours, later", "estimate": "estimate"})

	f.say("title", "Ours now")
	p := back()
	if r := f.review(*p); len(r.Clashes) != 1 || r.Clashes[0].Yours != "“Ours now”" {
		t.Fatalf("what stands on it: %+v", r.Clashes)
	}
	if err := f.take(*p, false); !errors.Is(err, updates.ErrClashes) {
		t.Fatalf("taken back under them: %v", err)
	}
	f.shows("not taken back", map[string]string{"title": "Theirs", "estimate": "estimate"})
}

// What an update would leave is shown on a branch nobody works on: shown
// again it follows what was chosen, and the application stays as it is.
func TestStageAnUpdate(t *testing.T) {
	f := setup(t)
	one := f.ship()
	f.say("note", "Ours")
	two := later(one, "two", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "title", "Theirs")
			add(s, "estimate")
		}
	})
	c := updates.Choice{Decided: true, Changes: []updates.Change{{ID: "title", Places: []updates.Place{onPage("title].props.text")}}, {ID: "estimate", Places: []updates.Place{onPage("estimate]")}}}}
	stage := func(declined ...string) string {
		t.Helper()
		c.Declined = declined
		if err := updates.Stage(served(), f.updateDeps(), f.app(), two, nil, c, nil, "update-two", false); err != nil {
			t.Fatal(err)
		}
		if err := f.p.Settle(context.Background(), 1, "ui.prefab"); err != nil {
			t.Fatal(err)
		}
		v, ok, err := live.StoreFor(live.WithBranch(context.Background(), live.Branch{App: "tasks", Name: "update-two"}), f.p).Get(context.Background(), 1, "ui.prefab", live.Target{Area: "def", Type: "prefab", ID: "myTasks"}.Key())
		if err != nil || !ok {
			t.Fatal(err, ok)
		}
		return string(v.Value)
	}
	has := func(raw string, want ...string) {
		t.Helper()
		for _, w := range want {
			gone := strings.HasPrefix(w, "!")
			if strings.Contains(raw, `"`+strings.TrimPrefix(w, "!")+`"`) == gone {
				t.Fatalf("%s in %s", w, raw)
			}
		}
	}
	has(stage(), "Theirs", "Ours", "estimate")
	has(stage("estimate"), "Theirs", "Ours", "!estimate")
	has(stage("title"), "!Theirs", "Ours", "estimate")
	f.shows("only looked at", map[string]string{"title": "title", "note": "note", "estimate": ""})
	if a := f.app(); a.Vendor.Name != "" || a.Committed {
		t.Fatalf("looking wrote %+v, committed %v", a.Vendor, a.Committed)
	}
	for _, x := range []struct{ typ, args string }{
		{"app.commit", `{"app":"tasks","branch":"update-two","message":"mine"}`},
		{"app.merge.request", `{"app":"tasks","source":"update-two"}`},
	} {
		if res := f.bus.Execute(bus.Request{ServiceArgs: served(), ID: x.typ + "-x", Type: x.typ, Args: json.RawMessage(x.args)}); res.Common.Code < 300 {
			t.Fatalf("%s of a branch that is only looked at was taken", x.typ)
		}
	}
}

// Both changed one sentence, and the business's change is made again over
// the update before anybody takes it: on a branch that shows the update,
// from which only the change is kept, and then over the update once it is in
// (forge 97d-2).
func TestChangeOverAnUpdate(t *testing.T) {
	f := setup(t)
	one := f.ship()
	f.say("title", "Ours")
	two := later(one, "two", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "title", "Theirs")
			add(s, "estimate")
		}
	})
	theirs := updates.Pick{App: "tasks", Type: "prefab", ID: "myTasks", Path: "prefab:myTasks.template.children[title].props.text"}
	stage := func() {
		t.Helper()
		if err := updates.Stage(served(), f.updateDeps(), f.app(), two, []updates.Pick{theirs}, updates.Choice{Decided: true}, nil, "update-two-c1", true); err != nil {
			t.Fatal(err)
		}
	}
	stage()
	f.okOn("tasks:update-two-c1", "prefab.updateNode", "myTasks", map[string]any{"path": "root/title", "props": map[string]any{"text": "Theirs and ours"}})
	stage() // a job that runs again finds it as it was left
	c := f.captured("update-two-c1")
	if len(c.Did.Ops) != 1 || len(c.Did.Parts) != 1 || !strings.Contains(string(c.Did.Parts[0].Base), "Theirs") {
		t.Fatalf("the change holds more than was done over the update: %+v", c.Did)
	}
	f.shows("nothing is in yet", map[string]string{"title": "title", "estimate": ""})
	if err := f.take(two, false, theirs); err != nil {
		t.Fatal(err)
	}
	if r := f.land(c); r.Status != "used" {
		t.Fatalf("over the update: %+v", r)
	}
	f.shows("both", map[string]string{"title": "Theirs and ours", "estimate": "estimate", "note": "note"})
	// The next release leaves it be
	three := later(two, "three", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "note", "Theirs too")
		}
	})
	if err := f.take(three, false); err != nil {
		t.Fatal(err)
	}
	f.shows("after another", map[string]string{"title": "Theirs and ours", "note": "Theirs too"})
}

// What the tenant gave up for Axiom's when they took an update comes back
// with it, and what they changed again since stays (forge 97d-2).
func TestTakeBackWhatWasGivenUp(t *testing.T) {
	f := setup(t)
	one := f.ship()
	f.say("title", "Ours")
	f.say("note", "Ours too")
	two := later(one, "two", func(k string, s map[string]any) {
		if k == "prefab.myTasks" {
			text(s, "title", "Theirs")
			text(s, "note", "Theirs too")
		}
	})
	axioms := func(place string) updates.Pick {
		return updates.Pick{App: "tasks", Type: "prefab", ID: "myTasks", Path: onPage(place).Path}
	}
	if err := f.take(two, false, axioms("title].props.text"), axioms("note].props.text")); err != nil {
		t.Fatal(err)
	}
	f.shows("taken", map[string]string{"title": "Theirs", "note": "Theirs too"})
	f.say("note", "Ours again")
	back, err := updates.Back(served(), f.updateDeps(), f.app(), "Tasks")
	if err != nil {
		t.Fatal(err)
	}
	r := f.review(*back)
	if len(r.Clashes) != 1 || r.Clashes[0].Yours != "“Ours again”" {
		t.Fatalf("what stands on it: %+v", r.Clashes)
	}
	mine := axioms("note].props.text")
	mine.Yours = true
	if err := f.take(*back, false, mine); err != nil {
		t.Fatal(err)
	}
	f.shows("taken back", map[string]string{"title": "Ours", "note": "Ours again"})
	// The next one is held to what they had taken before it
	if r := f.review(two); len(r.Clashes) != 2 {
		t.Fatalf("the same again: %+v", r.Clashes)
	}
}
