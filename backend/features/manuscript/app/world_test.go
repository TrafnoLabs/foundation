package manuscriptapp_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

func (s *stack) names(entry string, more map[string]any) *story.NamesView {
	s.t.Helper()
	params := map[string]any{"entry": entry}
	for k, v := range more {
		params[k] = v
	}
	v := readStory[story.NamesView](s, s.args(), story.NamesQuery, params)
	if v == nil {
		s.t.Fatal("there are no names for the entry")
	}
	return v
}

// useName runs Use name in text and gives why not.
func (s *stack) useName(page, entry, words, key string) string {
	s.t.Helper()
	n, _ := cognition.CatalogOf(s.reg).Type(story.UseNameID)
	out, _, err := n.Run(&cognition.Exec{ServiceArgs: s.args()}, cognition.Values{"page": page, "entry": entry, "words": words, "use": key})
	if err != nil {
		s.t.Fatal(err)
	}
	e, _ := out["error"].(string)
	return e
}

// text is a page's as Markdown.
func (s *stack) text(page string) string {
	s.t.Helper()
	raw, err := os.ReadFile(s.file(page))
	if err != nil {
		s.t.Fatal(err)
	}
	doc, err := prosemirror.Parse(raw)
	if err != nil {
		s.t.Fatal(err)
	}
	return strings.TrimSpace(prosemirror.Markdown(doc))
}

func marked(c story.Candidate) string {
	var out []string
	for _, m := range c.Marks {
		out = append(out, m.Kind)
	}
	return strings.Join(out, " ")
}

// The places a text only calls what they are, until each has a name, is one
// there is, or is to have none (forge 81b-4).
func TestWhatHasNoName(t *testing.T) {
	s := newStack(t)
	book := s.made("createBook", cognition.Values{"title": "Salt", "volume": volumeID})
	s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "Ada came down to the harbour in Tolland. The harbour was empty, and the well too.\n\nShe thought of her uncle's town, and of the river Tam."})
	s.made("createSection", cognition.Values{"parent": book, "title": "Two", "markdown": "Nobody goes to the old harbour now. The inn is shut."})
	s.entry(book, "place", "Tolland", `{}`)
	s.entry(book, "character", "the ferryman", `{}`)
	world := func() (string, *story.WorldView) {
		v := readStory[story.WorldView](s, s.args(), story.WorldQuery, map[string]any{"page": book})
		var out []string
		for _, u := range v.Unnamed {
			out = append(out, u.Name)
		}
		return strings.Join(out, ", "), v
	}
	got, v := world()
	if got != "the harbour, her uncle's town, the inn" || !v.Places || !v.Write {
		t.Errorf("without a name: %s (%+v)", got, v)
	}
	if h := v.Unnamed[0]; h.Count != 3 || h.Scenes != 2 || h.Also != "the old harbour" || len(h.Quotes) != 2 || !strings.Contains(h.Quotes[0].Text, "Ada came down to the harbour in Tolland") {
		t.Errorf("the harbour: %+v", h)
	}
	if len(v.Nameless) != 1 || v.Nameless[0].Title != "the ferryman" || len(v.Known) != 1 || v.Known[0].Title != "Tolland" {
		t.Errorf("entries without one: %+v, places there are: %+v", v.Nameless, v.Known)
	}

	s.do("manuscript.book.notice", book, map[string]any{"key": v.Unnamed[2].Key, "meant": true})
	s.entry(book, "place", "Marrowmere", `{"also_called":"the harbour, the old harbour"}`)
	if got, v = world(); got != "her uncle's town" || len(v.Aside) != 1 || v.Aside[0].Name != "the inn" {
		t.Errorf("once one is named and one is not to be: %s, %+v", got, v.Aside)
	}
	if v := readStory[story.WorldView](s, person(guest), story.WorldQuery, map[string]any{"page": book}); v != nil && v.Project != "" {
		t.Error("somebody who may not read the book sees its places")
	}
}

// Names are made with no model, after those of the people they are near,
// and each says what is to be known of it.
func TestNamesWithoutAModel(t *testing.T) {
	s := newStack(t)
	series := s.made("createSeries", cognition.Values{"title": "Corrow", "volume": volumeID, "genre": "fantasy"})
	book := s.made("createBook", cognition.Values{"title": "Salt", "series": series})
	s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "Ada came to the harbour. They spoke of Winterfold."})
	salt := s.entry(series, "society", "The Salt People", `{"speech_and_names":"Short, with a hard end"}`)
	for _, n := range []string{"Marrowmere", "Tolland", "Wickham", "Hollowmere", "Sutterland", "Dunham"} {
		s.entry(series, "place", n, `{}`)
	}
	for _, n := range []string{"Brakka", "Torrik", "Skarra", "Varrik"} {
		s.tie(s.entry(series, "character", n, `{}`), "born into", salt, chronicleservice.LinkDetails{})
	}
	harbour := s.entry(series, "place", "the harbour", `{"also_called":"the quay"}`)
	v := s.names(harbour, nil)
	if !v.Nameless || v.Aliases != "the quay" || v.From != "all" || len(v.Made) != 12 || v.Short {
		t.Fatalf("names for the harbour: %+v", v)
	}
	seen := map[string]bool{}
	for _, m := range v.Made {
		if seen[m.Name] || strings.Contains("Marrowmere Tolland Wickham Hollowmere Sutterland Dunham", m.Name) || m.Why == "" {
			t.Errorf("%+v", m)
		}
		seen[m.Name] = true
	}
	if again := s.names(harbour, nil); again.Made[0].Name != v.Made[0].Name || again.Made[11].Name != v.Made[11].Name {
		t.Error("asked again they are others")
	}
	if others := s.names(harbour, map[string]any{"seed": 7}); others.Made[0].Name == v.Made[0].Name && others.Made[1].Name == v.Made[1].Name {
		t.Error("another seed gives the same")
	}
	typed := s.names(harbour, map[string]any{"from": "typed", "like": "Skarra, Torrik, Brakka"})
	if typed.From != "typed" || len(typed.Made) == 0 {
		t.Errorf("after names typed: %+v", typed)
	}
	if none := s.names(harbour, map[string]any{"from": "typed"}); !none.Short || len(none.Made) != 0 {
		t.Errorf("after none: %+v", none.Made)
	}

	// Somebody of a people has names like theirs, with how the author says they sound
	smuggler := s.entry(series, "character", "the smuggler", `{}`)
	s.tie(smuggler, "born into", salt, chronicleservice.LinkDetails{})
	if v := s.names(smuggler, nil); v.From != salt || v.Sounds != "Short, with a hard end" || !strings.Contains(v.Styles[0].Label, "Of The Salt People") {
		t.Errorf("names for one of them: %+v", v)
	}

	for name, want := range map[string]string{"Tolland": "used", "Wickhan": "alike", "Winterfold": "text", "Winterford": "alike", "Xqzrth": "hard", "Ambry": ""} {
		if got := s.names(harbour, map[string]any{"check": name}); got.Check == nil || marked(*got.Check) != want {
			t.Errorf("%s is marked %+v, not %q", name, got.Check, want)
		}
	}
	if len(s.chat.calls()) != 0 {
		t.Error("a model was asked")
	}
}

// Where a scene still says the harbour the name goes in one place at a time,
// and never in a settled book.
func TestUseTheName(t *testing.T) {
	s := newStack(t)
	series := s.made("createSeries", cognition.Values{"title": "Corrow", "volume": volumeID, "genre": "fantasy"})
	first := s.made("createBook", cognition.Values{"title": "First", "series": series})
	old := s.made("createSection", cognition.Values{"parent": first, "title": "Old", "markdown": "The harbour burned."})
	s.do("manuscript.book.set", first, map[string]any{"settled": true})
	book := s.made("createBook", cognition.Values{"title": "Salt", "series": series})
	one := s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "The harbour was **empty**. Ada left the harbour by the Harbour Gate, past the harbourmaster."})
	place := s.entry(series, "place", "The Salt Stair", `{"also_called":"the harbour"}`)
	uses := func() *story.UsesView {
		return readStory[story.UsesView](s, s.args(), story.UsesQuery, map[string]any{"entry": place})
	}
	s.rooms()
	v := uses()
	if v == nil || v.Words != "the harbour" || v.Total != 2 || len(v.Settled) != 1 || v.Settled[0].Count != 1 {
		t.Fatalf("where it is: %+v", v)
	}
	if v.Uses[0].Becomes != "The Salt Stair" || v.Uses[1].Becomes != "the Salt Stair" {
		t.Errorf("it becomes %q and %q", v.Uses[0].Becomes, v.Uses[1].Becomes)
	}
	use := func(page, key string) string {
		return s.useName(page, place, "the harbour", key)
	}
	if e := use(one, v.Uses[1].Key); e != "" {
		t.Fatal(e)
	}
	if got := s.text(one); got != "The harbour was **empty**. Ada left the Salt Stair by the Harbour Gate, past the harbourmaster." {
		t.Errorf("the scene says %q", got)
	}
	if e := use(one, v.Uses[1].Key); !strings.Contains(e, "not there any more") {
		t.Errorf("the same place again: %q", e)
	}
	if e := use(old, "any"); !strings.Contains(e, "First is settled") {
		t.Errorf("in a settled book: %q", e)
	}
	if v = uses(); v.Total != 1 {
		t.Errorf("%d are left", v.Total)
	}
}

// Questions are asked one at a time, but for those the author or a book has
// answered already.
func TestQuestionsThatBuildAWorld(t *testing.T) {
	s := newStack(t)
	series := s.made("createSeries", cognition.Values{"title": "Corrow", "volume": volumeID, "genre": "fantasy"})
	book := s.made("createBook", cognition.Values{"title": "Salt", "series": series})
	s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "In Tolland the council ruled, and nobody liked it. Rain fell on Wickham."})
	town := s.entry(series, "place", "Tolland", `{"climate":"Wet"}`)
	ask := func(more map[string]any) *story.QuestionsView {
		t.Helper()
		params := map[string]any{"page": book}
		for k, v := range more {
			params[k] = v
		}
		v := readStory[story.QuestionsView](s, s.args(), story.QuestionsQuery, params)
		if v == nil {
			t.Fatal("there are no questions")
		}
		return v
	}
	ids := func(as []story.Answered) (out []string) {
		for _, a := range as {
			out = append(out, a.ID)
		}
		return out
	}
	v := ask(map[string]any{"entry": town})
	if v.Ask == nil || v.Ask.ID != "place-water" || !slices.Equal(ids(v.Answered), []string{"place-climate"}) || !slices.Equal(ids(v.Told), []string{"place-rule"}) || !strings.HasPrefix(v.Told[0].Text, "In Tolland the council ruled") || v.Told[0].Scene == nil {
		t.Errorf("of the town: %+v", v)
	}
	if v = ask(map[string]any{"entry": town, "skip": []string{"place-water"}, "again": []string{"place-rule"}}); v.Ask.ID != "place-trade" || v.Skipped != 1 || len(v.Told) != 0 {
		t.Errorf("with one passed over: %+v", v)
	}
	// Of a real people the questions are what is kept and what is changed
	real := s.entry(series, "society", "The Lamplit Court", `{"real_or_not":"based_on_a_real_one","modelled_on":"Heian Japan"}`)
	if v = ask(map[string]any{"entry": real}); v.Ask.ID != "society-keep" || v.Ask.Ask != "What do you keep exactly as it was in Heian Japan?" {
		t.Errorf("of a real people: %+v", v.Ask)
	}
	if v = ask(map[string]any{"entry": s.entry(series, "society", "The Salt People", `{"real_or_not":"fictional"}`)}); v.Ask.ID != "society-trade" {
		t.Errorf("of one made up: %+v", v.Ask)
	}
	if v = ask(nil); v.Ask.ID != "world-dead" || v.Ask.Title != "The dead" {
		t.Errorf("of the world: %+v", v.Ask)
	}
	s.entry(series, "worldRule", "The dead", `{}`)
	if v = ask(nil); v.Ask.ID != "world-impossible" || len(v.Answered) != 1 {
		t.Errorf("once the dead are settled: %+v", v)
	}
}

// An AI is asked for names in the background, told what they are for; its
// answer is kept to choose from, and names nothing.
func TestAskForNames(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "Salt", "volume": volumeID})
	s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "Ada came to the harbour."})
	s.entry(book, "place", "Tolland", `{}`)
	place := s.entry(book, "place", "the harbour", `{}`)
	s.chat.plays(says(`{"names":[{"name":"Saltmouth","why":"Where the salt boats came in."},{"name":"saltmouth","why":"Again."},{"name":" ","why":"None."},{"name":"Tollard","why":"From toll."}]}`))
	s.made("suggestNames", cognition.Values{"project": book, "entry": place, "meaning": "Something about salt"})
	until(t, "names came", func() bool { return s.names(place, nil).Asked.State == "done" })
	v := s.names(place, nil)
	if len(v.Asked.Names) != 2 || v.Asked.Names[0].Name != "Saltmouth" || marked(v.Asked.Names[1]) != "alike" || v.Asked.Meaning != "Something about salt" || v.Entry.Title != "the harbour" {
		t.Errorf("what came: %+v", v.Asked)
	}
	calls := s.chat.calls()
	if len(calls) != 1 {
		t.Fatalf("asked %d times", len(calls))
	}
	told := calls[0].Messages[0].Content
	for _, want := range []string{"What needs a name: the harbour", "Something about salt", "Names already taken:\n- Tolland", "Ada came to the harbour"} {
		if !strings.Contains(told, want) {
			t.Errorf("it is not told %q:\n%s", want, told)
		}
	}
	s.chat.plays()
	s.made("suggestNames", cognition.Values{"project": book, "entry": place})
	until(t, "it says why not", func() bool { return s.names(place, nil).Asked.State == "failed" })
	if e := s.names(place, nil).Asked.Error; !strings.HasPrefix(e, "The AI could not be asked: ") {
		t.Errorf("it says %q", e)
	}
	s.made("suggestNames", cognition.Values{"project": book, "entry": place, "lookup": "Saltmouth"})
	until(t, "the look-up ended", func() bool { return s.names(place, nil).Looked.State == "failed" })
	if v := s.names(place, nil); v.Looked.Name != "Saltmouth" || !strings.HasPrefix(v.Looked.Error, "It could not be looked up: ") || v.Asked.State != "failed" {
		t.Errorf("looking it up: %+v", v.Looked)
	}
	if out := s.callAs(person(guest), "fn-manuscript-suggestNames", cognition.Values{"project": book, "entry": place}); out["error"] == nil || out["error"] == "" {
		t.Error("somebody who may not write in the book asked")
	}
}
