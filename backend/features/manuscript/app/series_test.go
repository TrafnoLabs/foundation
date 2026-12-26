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

// pair is a settled book and its prequel in one series (forge 81b-3).
type pair struct {
	series, settled, prequel string
	scenes, entries          map[string]string // by title
}

// plantPair makes the two of testdata/series.json, the prequel's bible the
// series'.
func (s *stack) plantPair(books []plantedBook) pair {
	s.t.Helper()
	p := pair{series: s.made("createSeries", cognition.Values{"title": "Corrow", "volume": volumeID, "genre": "fantasy"}), scenes: map[string]string{}, entries: map[string]string{}}
	for i, b := range books {
		id := s.made("createBook", cognition.Values{"title": b.Title, "series": p.series})
		s.do("manuscript.book.set", id, map[string]any{"storyNumber": 2 - i, "settled": i == 0, "years": b.Years})
		for _, sc := range b.Scenes {
			p.scenes[sc.Title] = s.made("createSection", cognition.Values{"parent": id, "title": sc.Title, "markdown": sc.Text})
		}
		if i == 0 {
			p.settled = id
		} else {
			p.prequel = id
		}
		for _, e := range b.Bible {
			p.entries[e.Title] = s.entry(p.series, e.Type, e.Title, string(e.Fields))
		}
		for _, l := range b.Ties {
			s.tie(p.entries[l.From], l.Kind, p.entries[l.To], chronicleservice.LinkDetails{})
		}
	}
	return p
}

func (s *stack) canon(page string, more map[string]any) *story.CanonView {
	s.t.Helper()
	params := map[string]any{"page": page}
	for k, v := range more {
		params[k] = v
	}
	v := readStory[story.CanonView](s, s.args(), story.CanonQuery, params)
	if v == nil {
		s.t.Fatal("there is nothing to read of what settled books say")
	}
	return v
}

// readers answers for scenes of every book, by their titles.
func readers(t *testing.T, books []plantedBook) func(chatservice.CompleteArgs) (string, bool) {
	all := plantedBook{}
	for _, b := range books {
		all.Scenes, all.Planted, all.Traps = append(all.Scenes, b.Scenes...), append(all.Planted, b.Planted...), append(all.Traps, b.Traps...)
	}
	read := all.reader(t, true)
	return func(a chatservice.CompleteArgs) (string, bool) {
		m := &a.Messages[len(a.Messages)-1]
		m.Content = regexp.MustCompile(`(?m)^# The scene: (?:The Lantern Year|Before the Lamps): `).ReplaceAllString(m.Content, "# The scene: ")
		return read(a)
	}
}

// asked are the scenes a model was given, by title.
func asked(calls []chatservice.CompleteArgs) []string {
	var out []string
	for _, a := range calls {
		if m := sceneTitle.FindStringSubmatch(a.Messages[0].Content); m != nil {
			title, _, _ := strings.Cut(m[1], " (")
			out = append(out, title[strings.LastIndex(title, ": ")+1:])
		}
	}
	return out
}

// A prequel is held to what the settled book says comes after it: every
// contradiction planted in it can be seen from what a check is told, and
// each names the prequel as the one to change.
func TestSeriesCheck(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	books := readPlanted(t, "series.json")
	settled, prequel := books[0], books[1]
	p := s.plantPair(books)

	// The settled book is read first, for what it says
	if run := s.findings(p.prequel).Run; run.Canon != len(settled.Scenes) || run.Scenes != len(prequel.Scenes) || run.Read != run.Scenes || run.Calls != run.Canon+run.Read {
		t.Errorf("before: %+v", run)
	}
	s.chat.answers = readers(t, books)
	c := s.check(p.prequel, nil, "done")
	if c["read"] != float64(len(settled.Scenes)+len(prequel.Scenes)) || c["done"] != c["of"] {
		t.Errorf("how it went: %v", c)
	}
	v := s.findings(p.prequel)
	if got, want := open(v), prequel.want(); !slices.Equal(got, want) {
		t.Fatalf("found\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, f := range v.Findings {
		b := prequel.Planted[slices.IndexFunc(prequel.Planted, func(p plant) bool { return p.Scene == f.In.Title })]
		if f.Book != p.prequel || f.Settled != settled.Title || f.Both || f.At == nil || f.At.Title != b.Against || !strings.Contains(f.Message, b.Needs) || f.Other == "" {
			t.Errorf("%q: %+v", f.Quote, f)
		}
		// Things change between the books: what came about since is no plain mistake
		if kind := kindOf(settled, b.Needs); kind == story.ByThen && f.Severity != story.Likely || kind != story.ByThen && f.Severity != story.Plain {
			t.Errorf("%q, against what is %s: %s", f.Quote, kind, f.Severity)
		}
	}
	// No word of the settled book is kept with the other's scenes
	for _, sc := range prequel.Scenes {
		raw, _ := json.Marshal(s.record("msSection", p.scenes[sc.Title])["check"])
		for _, o := range settled.Scenes {
			for _, f := range o.Facts {
				if strings.Contains(string(raw), f.Quote) || strings.Contains(string(raw), f.Fact) {
					t.Errorf("%s keeps what %s says: %q", sc.Title, o.Title, f.Fact)
				}
			}
		}
	}

	// Nothing changed, so nothing is read again; the settled book is not
	// read for the prequel's sake
	s.chat.plays()
	for _, book := range []string{p.prequel, p.settled} {
		if c := s.check(book, nil, "done"); c["read"] != 0.0 || len(s.chat.calls()) != 0 {
			t.Errorf("again: %v, asked %v", c, asked(s.chat.calls()))
		}
	}

	// What the settled book says, and what of the past nobody has told yet
	said := s.canon(p.prequel, nil)
	facts, ends := 0, []string{}
	for _, sc := range settled.Scenes {
		facts += len(sc.Facts)
	}
	for _, f := range s.canon(p.prequel, map[string]any{"show": "ends"}).Facts {
		ends = append(ends, f.In.Title)
	}
	if said.Total != facts || !said.Before || len(said.Books) != 2 || said.Books[0].Read != len(settled.Scenes) || said.Ends != len(ends) {
		t.Errorf("what it says: %d of %d, %+v, %d ends", said.Total, facts, said.Books, said.Ends)
	}
	if got := strings.Join(ends, ", "); got != "At the mill, The bridge, The ring, In the kitchen, The saint" {
		t.Errorf("left to tell: %s", got) // but how Cass went, which the prequel shows
	}
	if v := s.canon(p.prequel, map[string]any{"who": p.entries["Teodor"], "find": "WORD"}); v.Total != 1 || v.Facts[0].Label != "First time" || v.Facts[0].About[0].Title != "Teodor" {
		t.Errorf("of Teodor: %+v", v.Facts)
	}

	// The author strikes one out, corrects another and leaves a third untold
	fact := func(scene string) string {
		v := s.canon(p.prequel, nil)
		return v.Facts[slices.IndexFunc(v.Facts, func(f story.FactView) bool { return f.In.Title == scene })].ID
	}
	s.do("manuscript.section.fact", p.scenes["The ring"], map[string]any{"fact": fact("The ring"), "state": "struck"})
	s.do("manuscript.section.fact", p.scenes["The harbour"], map[string]any{"fact": fact("The harbour"), "own": "The harbour of Corrow faces north-west"})
	s.do("manuscript.section.fact", p.scenes["The saint"], map[string]any{"fact": fact("The saint"), "state": "untold"})
	if res := s.try("manuscript.section.fact", p.scenes["The saint"], map[string]any{"fact": "none", "state": "struck"}); res.Common.Code < 300 {
		t.Error("a fact that is not there was struck out")
	}
	if v := s.canon(p.prequel, nil); v.Total != facts-1 || v.Ends != len(ends)-2 || !v.Facts[0].Mine || v.Facts[0].Fact != "The harbour of Corrow faces north-west" {
		t.Errorf("once settled: %d, %d ends, %+v", v.Total, v.Ends, v.Facts[0])
	}
	if v := s.canon(p.prequel, map[string]any{"show": "struck"}); v.Total != 1 || v.Facts[0].In.Title != "The ring" {
		t.Errorf("struck out: %+v", v.Facts)
	}
	v = s.findings(p.prequel)
	if f := in(v, "Dough"); f == nil || f.State != story.Fixed {
		t.Errorf("against what was struck out: %+v", f)
	}
	if f := in(v, "Morning on the quay"); f == nil || !strings.Contains(f.Message, "north-west") {
		t.Errorf("against what was put otherwise: %+v", f)
	}
	// It stays so when its scene is written on and read again, and only the
	// scenes it matters to are read
	left := prequel
	left.Planted = slices.DeleteFunc(slices.Clone(prequel.Planted), func(b plant) bool { return b.Scene == "Dough" || b.Scene == "Morning on the quay" })
	s.chat.answers = readers(t, []plantedBook{settled, left})
	s.save(p.scenes["The ring"], paragraphs(strings.TrimSpace(textOf(settled, "The ring")), "It was raining."), owner)
	if run := s.findings(p.prequel).Run; run.Canon != 1 {
		t.Errorf("one scene of the settled book was changed: %+v", run)
	}
	s.chat.plays()
	s.check(p.prequel, nil, "done")
	again := asked(s.chat.calls())
	if again[0] != "The ring" || slices.ContainsFunc(again[1:], func(title string) bool { return textOf(prequel, title) == "" }) || !slices.Contains(again, "Dough") || slices.Contains(again, "Masons") && len(again) > len(prequel.Scenes) {
		t.Errorf("read again: %v", again)
	}
	if v := s.canon(p.prequel, map[string]any{"show": "struck"}); v.Total != 1 {
		t.Errorf("what was struck out came back: %+v", v.Facts)
	}
	for _, a := range s.chat.calls() {
		if strings.Contains(a.Messages[0].Content, "It had not been off her hand since") && asked([]chatservice.CompleteArgs{a})[0] != "The ring" {
			t.Error("a scene is held to what was struck out")
		}
	}

	// Somebody let read the prequel alone sees no word of the settled book
	s.share(guest, "pageGuest", p.prequel)
	all := ""
	for _, q := range []string{story.FindingsQuery, story.CanonQuery, story.CastQuery} {
		var got any
		if failed := s.ask(person(guest), q, map[string]any{"page": p.prequel}, &got); failed != "" {
			t.Errorf("%s: %s", q, failed)
		}
		raw, _ := json.Marshal(got)
		all += string(raw)
	}
	var sections any
	if failed := s.ask(person(guest), "records.find", map[string]any{"entity": "msSection", "limit": 100}, &sections); failed != "" {
		t.Errorf("the guest reads no sections: %s", failed)
	}
	raw, _ := json.Marshal(sections)
	if all += string(raw); !strings.Contains(string(raw), "Cass went in June") {
		t.Errorf("the guest does not read what was found in the prequel: %.300s", raw)
	}
	for _, sc := range settled.Scenes {
		for _, f := range sc.Facts {
			if strings.Contains(all, f.Quote) || strings.Contains(all, f.Fact) {
				t.Errorf("a reader of the prequel is told %q", f.Fact)
			}
		}
	}

	// The marks swapped, it is the other that is to change, and a settled
	// book is not held to one that is not
	s.do("manuscript.book.set", p.settled, map[string]any{"settled": false})
	s.do("manuscript.book.set", p.prequel, map[string]any{"settled": true})
	if got := open(s.findings(p.prequel)); len(got) != 0 {
		t.Errorf("a settled book is held to the other: %v", got)
	}
	s.chat.answers = func(a chatservice.CompleteArgs) (string, bool) {
		prompt := a.Messages[0].Content
		answer := map[string]any{"happens": "Something.", "facts": []any{}, "dies": []any{}, "alive": []any{}, "shows": []any{}, "findings": []any{}}
		if strings.Contains(prompt, "Her eyes were green, as") {
			answer["findings"] = []any{map[string]any{"kind": "traits", "quote": "Her eyes were green", "against": canonOf(prompt, "Linnet has brown eyes"), "message": "No.", "sure": "plain"}}
		}
		if strings.Contains(prompt, "with brown eyes that missed") && strings.Contains(prompt, "<scene>\nLinnet was five") {
			answer["facts"] = []any{map[string]any{"fact": "Linnet has brown eyes", "quote": "with brown eyes that missed nothing", "about": []any{refOf(prompt, "Linnet Sayle")}, "kind": "always"}}
			if regexp.MustCompile(`\n- C\d`).MatchString(prompt) {
				t.Error("a settled book is read against the other")
			}
		}
		raw, _ := json.Marshal(answer)
		return string(raw), true
	}
	s.save(p.scenes["A child at the mill"], paragraphs("Linnet was five, all elbows and knees, with brown eyes that missed nothing."), owner)
	s.check(p.settled, nil, "done")
	if f := in(s.findings(p.settled), "At the mill"); f == nil || f.State != story.Open || f.Settled != prequel.Title || f.At.Title != "A child at the mill" {
		t.Errorf("the marks swapped: %+v", f)
	}
}

func in(v *story.FindingsView, scene string) *story.FindingView {
	for i, f := range v.Findings {
		if f.In.Title == scene {
			return &v.Findings[i]
		}
	}
	return nil
}

func kindOf(b plantedBook, fact string) string {
	for _, sc := range b.Scenes {
		for _, f := range sc.Facts {
			if f.Fact == fact {
				return f.Kind
			}
		}
	}
	return ""
}

func textOf(b plantedBook, scene string) string {
	for _, sc := range b.Scenes {
		if sc.Title == scene {
			return sc.Text
		}
	}
	return ""
}

// Somebody who dies in the prequel and lives in the settled book: a mistake
// where the dead stay dead, a question where they may come back, and
// nothing once the author has said it is another life, whose own looks are
// held to nothing but what the world carries over.
func TestDeathAcrossBooks(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	series := s.made("createSeries", cognition.Values{"title": "Tarn", "volume": volumeID, "genre": "fantasy"})
	book := func(title string, number int) string {
		id := s.made("createBook", cognition.Values{"title": title, "series": series})
		s.do("manuscript.book.set", id, map[string]any{"storyNumber": number, "settled": number == 2})
		return id
	}
	one, two := book("The Loom", 2), book("The Flood", 1)
	well := s.made("createSection", cognition.Values{"parent": one, "title": "The well", "markdown": "Mirel had grey eyes and a scar she was born with. She had never died before, she said."})
	flood := s.made("createSection", cognition.Values{"parent": two, "title": "The bridge", "markdown": "Mirel, whose eyes were brown and whose cheek was smooth, fell from the bridge and died."})
	mirel := s.entry(series, "character", "Mirel", `{}`)
	var prompts []string
	carried := false // whether the mark is found missing
	s.chat.answers = func(a chatservice.CompleteArgs) (string, bool) {
		prompt := a.Messages[0].Content
		answer := map[string]any{"happens": "Something.", "facts": []any{}, "dies": []any{}, "alive": []any{}, "shows": []any{}, "findings": []any{}}
		who := refOf(prompt, "Mirel")
		if strings.Contains(prompt, "<scene>\nMirel had grey eyes") {
			answer["alive"] = []any{who}
			answer["facts"] = []any{
				map[string]any{"fact": "Mirel has grey eyes", "quote": "Mirel had grey eyes", "about": []any{who}, "kind": "always"},
				map[string]any{"fact": "Mirel was born with a scar", "quote": "a scar she was born with", "about": []any{who}, "kind": "always", "past": true},
				map[string]any{"fact": "Mirel has never died before", "quote": "She had never died before", "about": []any{who}, "kind": "always", "says": "Mirel", "past": true}}
		} else {
			prompts = append(prompts, prompt)
			answer["dies"], answer["alive"] = []any{who}, []any{who}
			if carried {
				answer["findings"] = []any{map[string]any{"kind": "world", "quote": "whose cheek was smooth", "against": canonOf(prompt, "Mirel was born with a scar"), "message": "The mark is not there.", "sure": "plain"}}
			}
		}
		raw, _ := json.Marshal(answer)
		return string(raw), true
	}
	s.check(two, nil, "done")
	v := s.findings(two)
	if len(v.Notices) != 1 || v.Notices[0].Kind != "death" || v.Notices[0].Severity != story.Plain || v.Notices[0].In.ID != flood || v.Notices[0].At.ID != well || len(v.Notices[0].Says) != 2 || v.Notices[0].Says[1] != "Mirel says: Mirel has never died before (The Loom: The well)" {
		t.Fatalf("where the dead stay dead: %+v", v.Notices)
	}
	if v := s.findings(one); len(v.Notices) != 0 && v.Notices[0].In.ID == well {
		t.Errorf("the settled book is asked about: %+v", v.Notices)
	}
	s.entry(series, "worldRule", "The returning", `{"the_dead":"some_come_back","always_carry_over":"A birthmark or scar"}`)
	if v := s.findings(two); v.Notices[0].Severity != story.Question || !strings.Contains(v.Notices[0].Message, "A later life, or a slip?") {
		t.Errorf("where some come back: %+v", v.Notices)
	}
	// She was another, and the one of the settled book is who she became
	kesh := s.entry(series, "character", "Mirel the Younger", `{"also_called":"Mirel"}`)
	s.tie(mirel, "reborn as", kesh, chronicleservice.LinkDetails{Ends: flood, Begins: well})
	if v := s.findings(two); len(v.Notices) != 0 {
		t.Errorf("once it is another life: %+v", v.Notices)
	}
	prompts, carried = nil, true
	s.check(two, cognition.Values{"again": true}, "done")
	if len(prompts) != 1 || !strings.Contains(prompts[0], "another life) Mirel was born with a scar") {
		t.Fatalf("it is not told that it was another life:\n%s", strings.Join(prompts, "\n"))
	}
	v = s.findings(two)
	if len(v.Findings) != 1 || v.Findings[0].In.ID != flood || v.Findings[0].Settled != "The Loom" || !strings.Contains(v.Findings[0].Message, "born with a scar") {
		t.Errorf("a mark that is carried over and not there: %+v", v.Findings)
	}
}

// How well a real model holds the planted prequel to the settled book: a
// report, not a gate. Run it with CHECK_REPORT=1 and GEMINI_API_KEY set.
func TestSeriesCheckForReal(t *testing.T) {
	key := os.Getenv("GEMINI_API_KEY")
	if os.Getenv("CHECK_REPORT") == "" || key == "" {
		t.Skip("CHECK_REPORT=1 with $GEMINI_API_KEY asks a real model")
	}
	checkTime = 30 * time.Minute
	s := newStack(t)
	s.runTriggers()
	s.chat.real = chatimpl.New(chatimpl.WithProvider(gemini.New(gemini.WithAPIKey(key))))
	books := readPlanted(t, "series.json")
	p := s.plantPair(books)
	s.check(p.prequel, nil, "done")
	for _, f := range s.canon(p.prequel, nil).Facts {
		t.Logf("noted: %s: %s (%s)", f.In.Title, f.Fact, f.Label)
	}
	found, wrong := score(books[1], s.findings(p.prequel))
	for _, w := range wrong {
		t.Logf("wrong: %s", w)
	}
	for _, b := range books[1].Planted {
		if !slices.Contains(found, b.Scene) {
			t.Logf("missed: %s: %s", b.Scene, b.Message)
		}
	}
	said := len(found) + len(wrong)
	t.Log(fmt.Sprintf("%d of %d found, %d of %d said were wrong", len(found), len(books[1].Planted), len(wrong), said),
		"; good enough: ", float64(len(found)) >= barFound*float64(len(books[1].Planted)) && float64(len(wrong)) <= barWrong*float64(said))
}
