package manuscriptapp_test

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/ai/providers/gemini"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	chatimpl "github.com/SgtFlame/foundation/backend/features/ai/services/chatservice/impl"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
)

// A book with mistakes planted in it and traps that only look wrong (forge
// 81b-2), invented for this.
type plantedBook struct {
	Title, Genre string
	Years        string
	Bible        []struct {
		Type, Title, Summary string
		Fields               json.RawMessage
	}
	Ties []struct {
		From, Kind, To, Begins, Ends string
	}
	Scenes []struct {
		Title, Text, When string
		Facts             []story.Fact
		Dies              []string
		Alive, Shows      []string
	}
	Planted []plant
	Traps   []plant
}

// plant is a mistake: its words, what it disagrees with (an entry or a
// scene by title, or here) and what a check must have been told to see it.
type plant struct {
	Scene, Kind, Quote, Against, Needs, Sure, Other, Message, Dead, Now, Why string
}

func readPlanted(t *testing.T, name string) []plantedBook {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var books []plantedBook
	if err := json.Unmarshal(raw, &books); err != nil {
		t.Fatal(err)
	}
	return books
}

// plantIt makes the book with its bible; the ids are by title.
func (s *stack) plantIt(b plantedBook) (book string, scenes, entries map[string]string) {
	s.t.Helper()
	book = s.made("createBook", cognition.Values{"title": b.Title, "volume": volumeID, "genre": b.Genre})
	scenes = map[string]string{}
	for _, sc := range b.Scenes {
		scenes[sc.Title] = s.made("createSection", cognition.Values{"parent": book, "title": sc.Title, "markdown": sc.Text})
	}
	return book, scenes, s.bibleOf(b, book, scenes)
}

// bibleOf makes the story bible of a planted book whose scenes are there.
func (s *stack) bibleOf(b plantedBook, book string, scenes map[string]string) (entries map[string]string) {
	s.t.Helper()
	entries = map[string]string{}
	for _, e := range b.Bible {
		resp := s.entries.Create(chronicleservice.CreateArgs{ServiceArgs: s.args(), EntryInput: chronicleservice.EntryInput{
			Type: e.Type, Title: e.Title, ShortSummary: e.Summary, Scope: "project:" + book, Fields: e.Fields}})
		if resp.Common.Code >= 300 {
			s.t.Fatalf("%s: %+v", e.Title, resp.Common)
		}
		entries[e.Title] = fmt.Sprint(resp.Entry.ID)
	}
	for _, l := range b.Ties {
		s.tie(entries[l.From], l.Kind, entries[l.To], chronicleservice.LinkDetails{Begins: scenes[l.Begins], Ends: scenes[l.Ends]})
	}
	return entries
}

func (s *stack) findings(book string) *story.FindingsView {
	s.t.Helper()
	v := readStory[story.FindingsView](s, s.args(), story.FindingsQuery, map[string]any{"page": book})
	if v == nil {
		s.t.Fatal("there are no findings to read")
	}
	return v
}

func (s *stack) checked(book string) map[string]any {
	c, _ := s.record("msBook", book)["check"].(map[string]any)
	return c
}

// checkTime is how long a check of a book may take; a real model takes more.
var checkTime = 45 * time.Second

func (s *stack) check(book string, more cognition.Values, state string) map[string]any {
	s.t.Helper()
	in := cognition.Values{"book": book}
	for k, v := range more {
		in[k] = v
	}
	s.made("checkStory", in)
	deadline := time.Now().Add(checkTime)
	for s.checked(book)["state"] == "working" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	c := s.checked(book)
	if c["state"] != state {
		s.t.Fatalf("the check is %v, not %s", c, state)
	}
	return c
}

var sceneTitle = regexp.MustCompile(`(?m)^# The scene: (.*)$`)

// refOf is the short name something has in what a model was asked.
func refOf(prompt, title string) string {
	m := regexp.MustCompile(`(?m)^([EROS]\d+) (?:[^\n]*: )?` + regexp.QuoteMeta(title) + `(?: \(|$)`).FindStringSubmatch(prompt)
	if m == nil {
		return ""
	}
	return m[1]
}

// canonOf is the short name a settled book's fact has in what a model was
// asked.
func canonOf(prompt, fact string) string {
	m := regexp.MustCompile(`(?m)^- (C\d+) \([^\n]*\) (?:[^\n:]* says: )?` + regexp.QuoteMeta(fact) + `: “`).FindStringSubmatch(prompt)
	if m == nil {
		return ""
	}
	return m[1]
}

// reader is a model that knows the planted book: it notes what the book
// says is to be noted, finds what is planted where it was told what it
// takes, and says some things that are not so besides.
func (b plantedBook) reader(t *testing.T, lie bool) func(chatservice.CompleteArgs) (string, bool) {
	return func(a chatservice.CompleteArgs) (string, bool) {
		prompt := a.Messages[len(a.Messages)-1].Content
		m := sceneTitle.FindStringSubmatch(prompt)
		if m == nil {
			t.Errorf("no scene in what it was asked:\n%.400s", prompt)
			return "", false
		}
		title, _, _ := strings.Cut(m[1], " (")
		out := map[string]any{"happens": "It is told in " + title + ".", "facts": []any{}, "dies": []any{}, "findings": []any{}}
		var found []any
		if lie {
			found = append(found,
				map[string]any{"kind": "traits", "quote": "words that are not there", "against": "E1", "message": "No.", "sure": "plain"},
				map[string]any{"kind": "traits", "quote": "the", "against": "E99", "message": "No.", "sure": "plain"},
				map[string]any{"kind": "other", "quote": "the", "against": "here", "other": "nor these words", "message": "No.", "sure": "plain"})
		}
		for _, sc := range b.Scenes {
			if sc.Title != title {
				continue
			}
			refs := func(titles []string) []string {
				list := []string{}
				for _, d := range titles {
					list = append(list, refOf(prompt, d))
				}
				return list
			}
			facts := []story.Fact{}
			for _, f := range sc.Facts {
				f.About = refs(f.About)
				facts = append(facts, f)
			}
			out["facts"] = append(facts, story.Fact{Fact: "Made up", Quote: "not in the scene"})
			out["dies"], out["alive"] = refs(sc.Dies), refs(sc.Alive)
			shows := []string{}
			for _, f := range sc.Shows {
				shows = append(shows, canonOf(prompt, f))
			}
			out["shows"] = shows
		}
		for _, p := range slices.Concat(b.Planted, b.Traps) {
			if p.Scene != title || p.Kind == "" {
				continue
			}
			against := p.Against
			if against != "here" {
				against = refOf(prompt, p.Against)
				if i := strings.Index(prompt, " "+p.Needs); p.Needs != "" && i > 0 && strings.HasPrefix(against, "S") {
					against = prompt[strings.LastIndexByte(prompt[:i], '\n')+3 : i] // the fact itself
				}
				if c := canonOf(prompt, p.Needs); c != "" {
					against = c
				}
			}
			if p.Needs != "" && !strings.Contains(strings.Replace(prompt, "<scene>", "", 1), p.Needs) || against == "" && p.Kind != story.KindRebirth {
				t.Errorf("in %q it is not told %q of %q:\n%s", title, p.Needs, p.Against, prompt)
				continue
			}
			found = append(found, map[string]any{"kind": p.Kind, "quote": p.Quote, "against": "[" + against + "]", "other": p.Other, "message": p.Message, "sure": p.Sure,
				"dead": refOf(prompt, p.Dead), "now": refOf(prompt, p.Now)})
		}
		if found != nil {
			out["findings"] = found
		}
		raw, _ := json.Marshal(out)
		return string(raw), true
	}
}

func (b plantedBook) want() []string {
	var want []string
	for _, p := range b.Planted {
		want = append(want, p.Scene+": "+p.Quote)
	}
	slices.Sort(want)
	return want
}

func open(v *story.FindingsView) []string {
	got := []string{}
	for _, f := range v.Findings {
		if f.State == story.Open {
			got = append(got, f.In.Title+": "+f.Quote)
		}
	}
	slices.Sort(got)
	return got
}

// Every mistake planted in two books can be seen from what a check is told,
// and what it finds is kept as it is; nothing else is, whatever a model
// says besides.
func TestPlantedBooks(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	for _, b := range readPlanted(t, "planted.json") {
		book, scenes, _ := s.plantIt(b)
		before := s.findings(book)
		if before.Run.Scenes != len(b.Scenes) || before.Run.Read != len(b.Scenes) || before.Run.Tokens < 1000*len(b.Scenes) || before.Open != len(before.Notices) {
			t.Errorf("%s, before: %+v, %d open", b.Title, before.Run, before.Open)
		}
		s.chat.answers = b.reader(t, true)
		c := s.check(book, nil, "done")
		if c["read"] != float64(len(b.Scenes)) || c["found"] != float64(len(b.Planted)) || c["done"] != c["of"] {
			t.Errorf("%s: how it went: %v", b.Title, c)
		}
		v := s.findings(book)
		if got, want := open(v), b.want(); !slices.Equal(got, want) {
			t.Errorf("%s: found\n%s\nnot\n%s", b.Title, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		for _, f := range v.Findings {
			i := slices.IndexFunc(b.Planted, func(p plant) bool { return p.Scene == f.In.Title })
			if i < 0 {
				continue
			}
			p := b.Planted[i]
			if f.Kind == story.KindRebirth {
				if f.Was == nil || f.Was.Title != p.Dead || f.Is == nil || f.Is.Title != p.Now || f.Severity != story.Question {
					t.Errorf("%s: %q asks whether %+v is %+v, %s", b.Title, f.Quote, f.Is, f.Was, f.Severity)
				}
				continue
			}
			if scenes[p.Against] != "" && (f.At == nil || f.At.Title != p.Against || f.Other == "") || p.Against == "here" && f.Other != p.Other || scenes[p.Against] == "" && p.Against != "here" && (f.Against == nil || f.Against.Title != p.Against) {
				t.Errorf("%s: %q is against %+v %+v %q, not %s", b.Title, f.Quote, f.Against, f.At, f.Other, p.Against)
			}
		}

		// Nothing changed, so nothing is read again
		s.chat.plays()
		if c := s.check(book, nil, "done"); c["read"] != 0.0 || len(s.chat.calls()) != 0 {
			t.Errorf("%s, again: %v, asked %d times", b.Title, c, len(s.chat.calls()))
		}
		if v := s.findings(book); v.Run.Read != 0 || v.Run.Tokens != 0 {
			t.Errorf("%s: there is more to read: %+v", b.Title, v.Run)
		}
	}
}

// finds is a model that finds one thing in each scene that has the words,
// against whoever comes first.
func finds(what map[string]string) func(chatservice.CompleteArgs) (string, bool) {
	return func(a chatservice.CompleteArgs) (string, bool) {
		prompt := a.Messages[len(a.Messages)-1].Content
		_, text, _ := strings.Cut(prompt, "<scene>")
		found := []any{}
		for quote, kind := range what {
			if strings.Contains(text, quote) {
				found = append(found, map[string]any{"kind": kind, "quote": quote, "against": "E1", "message": "It is not so.", "sure": "plain"})
			}
		}
		raw, _ := json.Marshal(map[string]any{"happens": "Something.", "facts": []any{}, "dies": []any{}, "findings": found})
		return string(raw), true
	}
}

// states are a story's findings, each with its state.
func states(v *story.FindingsView) string {
	var out []string
	for _, f := range v.Findings {
		out = append(out, f.In.Title+" "+f.Quote+" "+f.State)
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// What an author says is meant stays so, what is mended is fixed, and only
// what changed is read again.
func TestSettlingFindings(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "Salt", "volume": volumeID})
	one := s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "Ada had grey eyes and a red coat."})
	s.made("createSection", cognition.Values{"parent": book, "title": "Two", "markdown": "Bram slept."})
	three := s.made("createSection", cognition.Values{"parent": book, "title": "Three", "markdown": "Ada had a blue coat."})
	s.entry(book, "character", "Ada", `{"appearance":"Green eyes"}`)
	bram := s.entry(book, "character", "Bram", `{}`)
	brom := s.entry(book, "character", "Brom", `{}`)
	s.chat.answers = finds(map[string]string{"grey eyes": "traits", "red coat": "traits", "blue coat": "traits"})
	s.check(book, nil, "done")
	v := s.findings(book)
	if got := states(v); got != "One grey eyes open, One red coat open, Three blue coat open" {
		t.Fatalf("found %s", got)
	}

	id := func(quote string) string {
		i := slices.IndexFunc(v.Findings, func(f story.FindingView) bool { return f.Quote == quote })
		return v.Findings[i].ID
	}
	s.do("manuscript.section.finding", one, map[string]any{"finding": id("grey eyes"), "meant": true})
	if res := s.try("manuscript.section.finding", one, map[string]any{"finding": "none", "meant": true}); res.Common.Code < 300 {
		t.Error("a finding that is not there was settled")
	}
	// The coat is mended, another sentence added; the grey eyes stay
	s.save(one, paragraphs("It was raining. Ada had grey eyes and a green coat."), owner)
	if got := states(s.findings(book)); got != "One grey eyes meant, One red coat fixed, Three blue coat open" {
		t.Errorf("after mending: %s", got)
	}
	if v := s.findings(book); v.Run.Read != 1 || v.Run.Scenes != 3 || v.Open != 2 {
		t.Errorf("to read: %+v, %d open", v.Run, v.Open)
	}
	s.chat.answers = nil
	s.chat.plays()
	s.chat.answers = finds(map[string]string{"grey eyes": "traits", "blue coat": "traits"})
	c := s.check(book, nil, "done")
	asked := s.chat.calls()
	if c["read"] != 1.0 || len(asked) != 1 || !strings.Contains(asked[0].Messages[0].Content, "- “grey eyes”") {
		t.Errorf("read again: %v, asked %d times", c, len(asked))
	}
	if got := states(s.findings(book)); got != "One grey eyes meant, Three blue coat open" {
		t.Errorf("after checking again: %s", got)
	}
	s.do("manuscript.section.finding", one, map[string]any{"finding": id("grey eyes"), "meant": false})
	if got := states(s.findings(book)); got != "One grey eyes open, Three blue coat open" {
		t.Errorf("taken back: %s", got)
	}

	// A change to the bible has those scenes read that it matters to
	s.entry(book, "faction", "The Guild", `{}`)
	if v := s.findings(book); v.Run.Read != 0 {
		t.Errorf("an entry in no scene has %d scenes read again", v.Run.Read)
	}
	s.tie(bram, "enemy of", brom, chronicleservice.LinkDetails{})
	if v := s.findings(book); v.Run.Read != 1 {
		t.Errorf("a tie of Bram's has %d scenes read again", v.Run.Read)
	}

	// Two names much alike are seen without a model
	v = s.findings(book)
	if len(v.Notices) != 1 || v.Notices[0].Kind != "names" || v.Notices[0].State != story.Open {
		t.Fatalf("notices: %+v", v.Notices)
	}
	s.do("manuscript.book.notice", book, map[string]any{"key": v.Notices[0].Key, "meant": true})
	if v := s.findings(book); v.Notices[0].State != story.Meant || v.Open != 2 {
		t.Errorf("a notice that is meant: %+v, %d open", v.Notices, v.Open)
	}

	// Without a model it stops, says so and goes on from there later
	s.chat.answers = func(a chatservice.CompleteArgs) (string, bool) {
		if strings.Contains(a.Messages[0].Content, "blue coat") {
			return "", false
		}
		return finds(nil)(a)
	}
	c = s.check(book, cognition.Values{"again": true}, "failed")
	if e, _ := c["error"].(string); !strings.Contains(e, "goes on from there") || c["done"] != 2.0 {
		t.Errorf("it says %v", c)
	}
	s.chat.answers = finds(nil)
	if c := s.check(book, cognition.Values{"page": three}, "done"); c["read"] != 0.0 && c["read"] != 1.0 || c["of"] != 1.0 {
		t.Errorf("one scene: %v", c)
	}
	if out := s.callAs(person(guest), "fn-manuscript-checkStory", cognition.Values{"book": book}); out["error"] == nil || out["error"] == "" {
		t.Error("somebody who may not write in the book had it checked")
	}
	if v := readStory[story.FindingsView](s, person(guest), story.FindingsQuery, map[string]any{"page": book}); v != nil {
		t.Errorf("somebody who may not read the book reads what is wrong with it: %+v", v)
	}
}

// Who seems to be a dead person come back is asked about once; once the
// author says it is a rebirth, it is no question, and where the dead stay
// dead it is a mistake.
func TestRebirthIsAsked(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "Tarn", "volume": volumeID, "genre": "fantasy"})
	die := s.made("createSection", cognition.Values{"parent": book, "title": "The bridge", "markdown": "Mirel fell from the bridge and died."})
	live := s.made("createSection", cognition.Values{"parent": book, "title": "The well", "markdown": "Kesh had Mirel's scar, and knew the loom."})
	mirel, kesh := s.entry(book, "character", "Mirel", `{}`), s.entry(book, "character", "Kesh", `{}`)
	s.chat.answers = func(a chatservice.CompleteArgs) (string, bool) {
		prompt := a.Messages[0].Content
		answer := map[string]any{"happens": "Something.", "facts": []any{}, "dies": []any{}, "findings": []any{}}
		if strings.Contains(prompt, "fell from the bridge and died.\n</scene>") {
			answer["dies"] = []any{refOf(prompt, "Mirel")}
		} else {
			if !strings.Contains(prompt, "Mirel, who died in “The bridge”") {
				t.Errorf("it is not told who is dead:\n%s", prompt)
			}
			answer["findings"] = []any{map[string]any{"kind": "rebirth", "quote": "Kesh had Mirel’s scar", "against": refOf(prompt, "Mirel"), "message": "Is she back?", "sure": "ask", "dead": refOf(prompt, "Mirel"), "now": refOf(prompt, "Kesh")}}
		}
		raw, _ := json.Marshal(answer)
		return string(raw), true
	}
	s.check(book, nil, "done")
	v := s.findings(book)
	if len(v.Findings) != 1 || v.Findings[0].Severity != story.Plain || v.Findings[0].Was == nil || v.Findings[0].Quote != "Kesh had Mirel's scar" {
		t.Fatalf("where the dead stay dead: %+v", v.Findings)
	}
	s.entry(book, "worldRule", "The returning", `{"the_dead":"some_come_back"}`)
	s.check(book, nil, "done")
	if v := s.findings(book); len(v.Findings) != 1 || v.Findings[0].Severity != story.Question || v.Findings[0].State != story.Open {
		t.Fatalf("where some come back: %+v", v.Findings)
	}
	s.tie(mirel, "reborn as", kesh, chronicleservice.LinkDetails{Ends: die, Begins: live})
	if v := s.findings(book); v.Open != 0 || v.Findings[0].State != story.Fixed {
		t.Errorf("once it is a rebirth: %+v", v.Findings)
	}
	s.check(book, cognition.Values{"again": true}, "done")
	if v := s.findings(book); len(v.Findings) != 0 {
		t.Errorf("a rebirth the story bible has is found: %+v", v.Findings)
	}
	// A life in a scene before it begins needs no model to be seen
	s.save(die, paragraphs("Kesh watched as Mirel fell from the bridge and died."), owner)
	if v := s.findings(book); len(v.Notices) != 1 || v.Notices[0].Kind != "early" || v.Notices[0].In.Title != "The bridge" {
		t.Errorf("a life before it begins: %+v", v.Notices)
	}
}

// Bar is what a real model has to reach on the planted books before a
// check is offered to anyone outside (forge 81b-2, question 1): how much of
// what is planted it finds, and how much of what it says may be wrong.
const (
	barFound = 0.7
	barWrong = 0.25
)

// How well a real model checks the planted books: a report, not a gate.
// Run it with CHECK_REPORT=1 and GEMINI_API_KEY set.
func TestPlantedBooksForReal(t *testing.T) {
	key := os.Getenv("GEMINI_API_KEY")
	if os.Getenv("CHECK_REPORT") == "" || key == "" {
		t.Skip("CHECK_REPORT=1 with $GEMINI_API_KEY asks a real model")
	}
	checkTime = 30 * time.Minute
	s := newStack(t)
	s.runTriggers()
	s.chat.real = chatimpl.New(chatimpl.WithProvider(gemini.New(gemini.WithAPIKey(key))))
	for _, b := range readPlanted(t, "planted.json") {
		book, _, _ := s.plantIt(b)
		s.check(book, nil, "done")
		found, wrong := score(b, s.findings(book))
		for _, w := range wrong {
			t.Logf("%s, wrong: %s", b.Title, w)
		}
		for _, p := range b.Planted {
			if !slices.Contains(found, p.Scene) {
				t.Logf("%s, missed: %s: %s", b.Title, p.Scene, p.Message)
			}
		}
		said := len(found) + len(wrong)
		t.Logf("%s: %d of %d found, %d of %d said were wrong; good enough: %t", b.Title, len(found), len(b.Planted), len(wrong), said,
			float64(len(found)) >= barFound*float64(len(b.Planted)) && float64(len(wrong)) <= barWrong*float64(said))
	}
}

// score is which planted mistakes were found, by scene, and what was said
// besides. Words that overlap those planted are of the same mistake, and a
// second word on one is not counted against it.
func score(b plantedBook, v *story.FindingsView) (found, wrong []string) {
	for _, f := range v.Findings {
		i := slices.IndexFunc(b.Planted, func(p plant) bool {
			return p.Scene == f.In.Title && (strings.Contains(f.Quote, p.Quote) || strings.Contains(p.Quote, f.Quote) || shares(p.Quote, f.Quote))
		})
		switch {
		case i < 0:
			wrong = append(wrong, f.In.Title+": "+f.Quote+": "+f.Message)
		case !slices.Contains(found, b.Planted[i].Scene):
			found = append(found, b.Planted[i].Scene)
		}
	}
	return found, wrong
}

// shares says whether two quotes have three words running in common.
func shares(a, b string) bool {
	words := strings.Fields(a)
	for i := 0; i+3 <= len(words); i++ {
		if strings.Contains(b, strings.Join(words[i:i+3], " ")) {
			return true
		}
	}
	return false
}

// The score itself, on what the scripted reader finds and one thing more.
func TestScore(t *testing.T) {
	b := readPlanted(t, "planted.json")[0]
	v := &story.FindingsView{}
	add := func(scene, quote string) {
		v.Findings = append(v.Findings, story.FindingView{Finding: story.Finding{Quote: quote}, In: story.SceneRef{Title: scene}})
	}
	add("Green glass", "on eyes as grey as the slate")
	add("Green glass", "eyes as grey as the slate roof")
	add("Fog at the steps", "green eyes passed for grey")
	if found, wrong := score(b, v); len(found) != 1 || len(wrong) != 1 {
		t.Errorf("found %v, wrong %v", found, wrong)
	}
}
