package manuscriptapp_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
)

type replacement struct {
	ID, Words, With, State, Error string
	Count, Scenes                 int
	Left                          []story.LeftScene
}

// replaced waits until the newest replacement in a book is in a state.
func (s *stack) replaced(book, state string) replacement {
	s.t.Helper()
	var last []replacement
	for deadline := time.Now().Add(45 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if failed := s.ask(s.args(), "manuscript.replaces", map[string]any{"book": book}, &last); failed != "" {
			s.t.Fatal(failed)
		}
		if len(last) > 0 && last[0].State == state {
			return last[0]
		}
	}
	s.t.Fatalf("the replacement is not %s: %+v", state, last)
	return replacement{}
}

// A name is replaced in a book of 60 scenes, but for the place its author left
// out, and one press puts every scene back (forge 81a-2).
func TestReplaceOverTheBook(t *testing.T) {
	s := newStack(t)
	s.rooms()
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "Salt", "volume": volumeID})
	var scenes, before []string
	for i := range 60 {
		id := s.made("createSection", cognition.Values{"parent": book, "title": fmt.Sprintf("Scene %d", i+1), "markdown": fmt.Sprintf("Sela went down to the *water* on day %d. \"SELA!\" they called. Selamat, said nobody.", i+1)})
		scenes, before = append(scenes, id), append(before, s.text(id))
	}
	v := readStory[story.FoundView](s, s.args(), story.FindQuery, map[string]any{"book": book, "words": "Sela", "with": "Sella"})
	if v == nil || v.Total != 120 {
		t.Fatalf("found %+v", v)
	}
	target := fmt.Sprint(900000000000000001)
	ask := map[string]any{"book": book, "words": "Sela", "with": "Sella", "skip": []string{v.Places[0].Key}}
	if res := s.tryAs(s.args(), "manuscript.replace.start", "900000000000000002", map[string]any{"book": book, "words": "Sela", "with": " "}); res.Common.Code < 400 {
		t.Error("it takes nothing to put in their place")
	}
	s.do("manuscript.replace.start", target, ask)
	done := s.replaced(book, "done")
	if done.Count != 119 || done.Scenes != 60 || len(done.Left) != 0 {
		t.Errorf("it says %+v", done)
	}
	if got := s.text(scenes[0]); !strings.HasPrefix(got, "Sela went") || !strings.Contains(got, `"SELLA!"`) || !strings.Contains(got, "Selamat") {
		t.Errorf("the first scene says %q", got)
	}
	if got := s.text(scenes[59]); !strings.HasPrefix(got, "Sella went down to the _water_") {
		t.Errorf("the last scene says %q", got)
	}
	s.do("manuscript.replace.undo", target, map[string]any{})
	if back := s.replaced(book, "undone"); back.Count != 119 {
		t.Errorf("it put back %+v", back)
	}
	for i, id := range scenes {
		if got := s.text(id); got != before[i] {
			t.Fatalf("scene %d says %q", i+1, got)
		}
	}
	if res := s.tryAs(s.args(), "manuscript.replace.undo", target, map[string]any{}); res.Common.Code < 400 {
		t.Error("it is put back twice")
	}
}

// A goal is its person's alone, and what they wrote today counts towards it;
// the shelf knows where they wrote last (forge 81a-2).
func TestMyGoal(t *testing.T) {
	s := newStack(t)
	s.rooms()
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "Salt", "volume": volumeID})
	one := s.made("createSection", cognition.Values{"parent": book, "title": "One"})
	two := s.made("createSection", cognition.Values{"parent": book, "title": "Two"})
	type goal struct {
		ID, Due            string
		Words, Today, Days int
	}
	mine := func() (g goal) {
		t.Helper()
		if failed := s.ask(s.args(), "manuscript.goal", map[string]any{"book": book}, &g); failed != "" {
			t.Fatal(failed)
		}
		return g
	}
	g := mine()
	if g.Words != 0 || g.Today != 0 {
		t.Errorf("it starts as %+v", g)
	}
	s.do("manuscript.goal.set", g.ID, map[string]any{"book": book, "words": 500})
	s.do("manuscript.book.set", book, map[string]any{"due": time.Now().UTC().AddDate(0, 0, 9).Format("2006-01-02")})
	if res := s.tryAs(s.args(), "manuscript.goal.set", "99_"+book, map[string]any{"book": book, "words": 5}); res.Common.Code < 400 {
		t.Error("somebody else's goal is set")
	}
	s.save(one, paragraphs("Four words are here."), owner)
	deadline := time.Now().Add(30 * time.Second)
	for mine().Today != 4 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	s.save(two, paragraphs("And three more."), owner)
	for mine().Today != 7 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if g = mine(); g.Words != 500 || g.Today != 7 || g.Days < 9 || g.Days > 11 {
		t.Errorf("it is %+v", g)
	}
	var shelf struct {
		Books []struct {
			ID   string
			Last struct{ ID, Title string }
		}
	}
	if failed := s.ask(s.args(), "manuscript.books", map[string]any{}, &shelf); failed != "" {
		t.Fatal(failed)
	}
	if len(shelf.Books) != 1 || shelf.Books[0].Last.ID != two || shelf.Books[0].Last.Title != "Two" {
		t.Errorf("the shelf says %+v", shelf)
	}
}

// A book is searched by its words as it is written, and by meaning only when
// that is asked for and the book is open to AI (forge 81a-8).
func TestFindInABook(t *testing.T) {
	s := newStack(t)
	s.rooms()
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "Salt"})
	first := s.made("createSection", cognition.Values{"parent": book, "title": "The quay", "markdown": "The *harbour* lamps went out.\n\nNobody spoke of it."})
	s.made("createSection", cognition.Values{"parent": book, "title": "The road", "markdown": "It was a long road to the harbour."})
	find := func(params map[string]any) *story.SearchView {
		t.Helper()
		params["book"] = book
		return readStory[story.SearchView](s, s.args(), story.SearchQuery, params)
	}
	v := find(map[string]any{"words": "harbour lamp"})
	if v == nil || v.Total != 1 || v.Places[0].Show.Page != first || v.Places[0].Scene.Title != "The quay" || !strings.Contains(v.Places[0].Show.Text, "The harbour lamps went out.") {
		t.Fatalf("found %+v", v)
	}
	if v = find(map[string]any{"words": "road", "order": "read"}); v.Total != 1 || len(v.Titles) != 1 {
		t.Errorf("the road: %+v", v)
	}
	// Nothing here can tell what words mean, which it says
	if v = find(map[string]any{"words": "darkness by the sea", "meaning": true}); v.Why != story.WhyUnavailable || len(v.Places) != 0 {
		t.Errorf("by meaning: %+v", v)
	}
	if why := s.setAI(s.args(), book, "off"); why != "" {
		t.Fatal(why)
	}
	if v = find(map[string]any{"words": "darkness by the sea", "meaning": true}); v.Why != story.WhyOff {
		t.Errorf("a closed book by meaning: %+v", v)
	}
	if v = find(map[string]any{"words": "harbour"}); v.Total != 2 {
		t.Errorf("a closed book is still its author's to search: %+v", v)
	}
	bo := s.args()
	bo.Principal.UserID = 77
	if v := readStory[story.SearchView](s, bo, story.SearchQuery, map[string]any{"book": book, "words": "harbour"}); v != nil {
		t.Errorf("a stranger found %+v", v)
	}
}
