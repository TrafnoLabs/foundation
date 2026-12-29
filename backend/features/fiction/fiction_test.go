package fiction

import (
	"context"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
)

func TestWhatIsLeftOut(t *testing.T) {
	works := []Work{
		{Page: "series", Title: "The Tide", Project: "series", Volume: 7, Fiction: true, Alone: true},
		{Page: "book", Title: "The Salt Road", Project: "series", Volume: 7, Fiction: true},
		{Page: "memoir", Title: "A Life", Project: "memoir", Volume: 8},
	}
	scene, _ := Of(works, "scene", []string{"series", "book"})
	note, _ := Of(works, "note", []string{"home"})
	life, _ := Of(works, "chapter", []string{"memoir"})
	bible, _ := OfScope(works, "project:series")
	plan, _ := InVolume(works, 7)
	if scene.Page != "book" || note.Page != "" || life.Fiction || bible.Page != "series" || plan.Page != "series" {
		t.Fatalf("%+v %+v %+v %+v %+v", scene, note, life, bible, plan)
	}
	for _, c := range []struct {
		what                      string
		rule                      Rule
		volumes                   []uint64
		scene, note, memoir, plan bool // whether each is left out
	}{
		{what: "nothing said", scene: true, plan: true},
		{what: "a person's own search", rule: Rule{All: true}},
		{what: "the book named", rule: Rule{Only: "book"}, note: true, memoir: true, plan: true},
		{what: "the series named", rule: Rule{Only: "series"}, note: true, memoir: true},
		{what: "inside it", rule: Rule{Also: []string{"project:series"}}},
		{what: "its Library named", volumes: []uint64{7}},
		{what: "switched off", rule: Rule{Never: []string{"project:series"}, Also: []string{"project:series"}}, scene: true, plan: true},
		{what: "switched off and named", rule: Rule{Never: []string{"project:series"}, Only: "book"}, scene: true, note: true, memoir: true, plan: true},
	} {
		for name, w := range map[string]struct {
			w    Work
			want bool
		}{"the scene": {scene, c.scene}, "a note": {note, c.note}, "a memoir": {life, c.memoir}, "a plan beside it": {plan, c.plan}} {
			if got := c.rule.LeavesOut(w.w, c.volumes); got != w.want {
				t.Errorf("%s: %s left out %v", c.what, name, got)
			}
		}
	}
}

func TestNamed(t *testing.T) {
	works := []Work{{Page: "a", Title: "The Salt Road", Fiction: true}, {Page: "b", Title: "Tides"}, {Page: "c", Title: "tides"}, {Page: "d", Title: "Secret"}}
	Set(&Teller{
		Works: func(context.Context, uint64) ([]Work, error) { return works, nil },
		May:   func(_ context.Context, _ features.Principal, w []Work) []Work { return w[:min(len(w), 3)] },
	})
	defer Set(nil)
	for name, want := range map[string]string{"the salt  road": "a", "“Salt Road”": "a", "a": "a", "Tides": "", "b": "b", "Secret": "", "": ""} {
		if w, err := Named(t.Context(), features.LocalPrincipal(), name); w.Page != want || (err == nil) != (want != "") {
			t.Errorf("%q is %q, %v", name, w.Page, err)
		}
	}
}
