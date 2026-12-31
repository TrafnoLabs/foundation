package story

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
)

// shelf is a story of one book for each list of scenes, whose paragraphs are
// apart by a line.
func shelf(t *testing.T, books ...[]string) *Story {
	t.Helper()
	s := &Story{Project: "p", scene: map[string]int{}, entry: map[string]int{}}
	dir := t.TempDir()
	for b, scenes := range books {
		s.Books = append(s.Books, Book{ID: fmt.Sprint("book", b), Title: fmt.Sprint("Book ", b)})
		for n, text := range scenes {
			id := fmt.Sprintf("s%d-%d", b, n)
			file := filepath.Join(dir, id+".doc.json")
			writeDoc(t, file, text)
			s.scene[id] = len(s.Scenes)
			s.Scenes = append(s.Scenes, Scene{Section: manuscript.Section{ID: id, Title: fmt.Sprint("Scene ", n)}, Book: b, file: file})
		}
	}
	return s
}

func writeDoc(t *testing.T, file, text string) {
	t.Helper()
	var content []any
	for _, p := range strings.Split(text, "\n") {
		content = append(content, map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": p}}})
	}
	raw, _ := json.Marshal(map[string]any{"format": 1, "doc": map[string]any{"type": "doc", "content": content}})
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func keys(v SearchView) []string {
	out := []string{}
	for _, p := range v.Places {
		out = append(out, p.Key)
	}
	return out
}

// A book is searched by its words: the phrase first, then what BM25 ranks
// best, the other book of the series left out.
func TestSearchABook(t *testing.T) {
	s := shelf(t, []string{
		"The lamps went out along the harbour one by one.\nNobody spoke. The lamplighter’s boy was asleep.",
		"She lit the harbour lamps herself.\nIt rained, and it rained, and the harbour was grey, and the long road up to the house was grey as well, and there were lamps somewhere.",
		"Ada described the stair — steep, wet — to her brother.",
	}, []string{"The harbour lamps of another book."})
	s.Scenes[2].Title = "The harbour stair"
	view := func(a SearchArgs) SearchView {
		t.Helper()
		v, ok := s.SearchView("book0", a)
		if !ok {
			t.Fatal("there is no such book")
		}
		return v
	}
	v := view(SearchArgs{Words: "harbour lamps"})
	if got := keys(v); !slices.Equal(got, []string{"s0-1:0", "s0-0:0", "s0-1:1"}) || v.Total != 3 || v.Some {
		t.Errorf("found %v of %d, some %v", got, v.Total, v.Some)
	}
	if p := v.Places[0]; p.Show.Words != "harbour lamps" || p.Show.Page != "s0-1" || !strings.Contains(p.Show.Text, "lit the harbour lamps") || !slices.Equal(p.Marks, []string{"harbour lamps"}) {
		t.Errorf("the first is %+v", p)
	}
	if got := keys(view(SearchArgs{Words: "harbour lamps", Order: "read"})); !slices.Equal(got, []string{"s0-0:0", "s0-1:0", "s0-1:1"}) {
		t.Errorf("as it is read: %v", got)
	}
	if v := view(SearchArgs{Words: "harbour lamps", Most: 1}); len(v.Places) != 1 || v.Total != 3 {
		t.Errorf("one was asked for: %d of %d", len(v.Places), v.Total)
	}
	// Other forms, the beginning of a word still being typed, any apostrophe
	for words, want := range map[string]string{"describing": "described", "harb": "harbour", "lamplighter's": "lamplighter", "STAIR": "stair"} {
		v := view(SearchArgs{Words: words, Order: "read"})
		if len(v.Places) == 0 || v.Places[0].Show.Words != want {
			t.Errorf("%s found %+v", words, v.Places)
		}
	}
	for _, x := range []struct {
		a, b string
		same bool
	}{{"love", "loved", true}, {"running", "run", true}, {"cities", "city", true}, {"walked", "walks", true},
		{"here", "her", false}, {"note", "not", false}, {"lamps", "lamplighter", false}, {"thing", "the", false}} {
		if got := (term{word: x.a, bases: bases(x.a)}).weight(x.b) > 0; got != x.same {
			t.Errorf("%s finds %s: %v", x.a, x.b, got)
		}
	}
	if v := view(SearchArgs{Words: "stair"}); len(v.Titles) != 1 || v.Titles[0].ID != "s0-2" {
		t.Errorf("titles: %+v", v.Titles)
	}
	if v := view(SearchArgs{Words: "stair walrus"}); !v.Some || v.Total != 1 {
		t.Errorf("no paragraph has both: %+v", v)
	}
	for _, words := range []string{"", "  ", "walrus", strings.Repeat("a", 201)} {
		if v := view(SearchArgs{Words: words}); v.Total != 0 || v.Places == nil || v.Titles == nil {
			t.Errorf("%q found %+v", words, v)
		}
	}
	if v := view(SearchArgs{Words: "the stair to"}); v.Total != 1 || v.Places[0].Show.Words != "stair" {
		t.Errorf("it goes to a word that says little: %+v", v)
	}
	if v := view(SearchArgs{Words: "—"}); v.Total != 1 {
		t.Errorf("a dash is in %d", v.Total)
	}
	if _, ok := s.SearchView("nothing", SearchArgs{Words: "a"}); ok {
		t.Error("a book that is not there")
	}
	// What is written is found as soon as it is saved
	writeDoc(t, s.Scenes[2].file, "A walrus came up the stair, slowly.")
	if v := view(SearchArgs{Words: "walrus"}); v.Total != 1 {
		t.Errorf("the walrus is in %d", v.Total)
	}
	if s := shelf(t, []string{"港の灯りが消えた。\n誰も話さなかった。"}); true {
		if v, _ := s.SearchView("book0", SearchArgs{Words: "灯り"}); v.Total != 1 || v.Places[0].Show.Words != "灯り" {
			t.Errorf("without spaces: %+v", v)
		}
	}
}

// What the index finds near in meaning is shown at its paragraph, nearest
// first, and never sent anywhere for a book closed to AI.
func TestSearchByMeaning(t *testing.T) {
	s := shelf(t, []string{
		"The kettle was cold by then.\nHe had not come back from the sea, the letter said, and would not.\n“Yes.”",
		"They ate in silence, and washed the plates.",
	}, []string{"Another book altogether, with a sea in it."})
	near := func(_ features.ServiceArgs, project, words string, _ []string) ([]Near, bool) {
		if project != "p" || words != "she learns he drowned" {
			t.Errorf("asked %q of %q", words, project)
		}
		return []Near{{Page: "s0-1", Text: "They ate in silence, and washed the plates."},
			{Page: "s0-0", Text: "The kettle was cold by then.\n\nHe had not come back from the sea, the letter said, and would not.\n\n“Yes.”"},
			{Page: "gone", Text: "x"}}, true
	}
	d := Deps{Near: near, Closest: func(_ features.ServiceArgs, _ string, texts []string) ([]int, bool) {
		if len(texts) != 3 { // the "Yes." is not compared
			t.Errorf("compared %q", texts)
		}
		return []int{slices.IndexFunc(texts, func(x string) bool { return strings.Contains(x, "letter") })}, true
	}}
	a := SearchArgs{Words: "she learns he drowned"}
	got, why := s.near(features.ServiceArgs{}, d, "book0", a)
	v, ok := s.NearView("book0", a, got)
	if !ok || why != "" || !slices.Equal(keys(v), []string{"s0-0:1"}) || !strings.HasPrefix(v.Places[0].Show.Words, "He had not come back") {
		t.Errorf("%q: %+v", why, v)
	}
	// Without the comparison the passages stand as the index ranked them
	d.Closest = nil
	got, _ = s.near(features.ServiceArgs{}, d, "book0", a)
	if v, _ = s.NearView("book0", a, got); !slices.Equal(keys(v), []string{"s0-1:0", "s0-0:1"}) {
		t.Errorf("as the index ranked them: %v", keys(v))
	}
	if n := s.unread("book0"); n != 2 {
		t.Errorf("%d are not indexed", n)
	}
	d.Near = func(features.ServiceArgs, string, string, []string) ([]Near, bool) { return nil, false }
	if _, why := s.near(features.ServiceArgs{}, d, "book0", a); why != WhyUnavailable {
		t.Errorf("without a model: %q", why)
	}
	d.Near = func(features.ServiceArgs, string, string, []string) ([]Near, bool) {
		t.Error("a closed book was sent")
		return nil, true
	}
	s.Closed = true
	if _, why := s.near(features.ServiceArgs{}, d, "book0", a); why != WhyOff {
		t.Errorf("closed: %q", why)
	}
}

// A long novel is searched while somebody types.
func TestSearchIsQuick(t *testing.T) {
	words := strings.Fields("the harbour and a lamp went over grey water while Ada waited by her window for one boat to come home again before winter")
	var scenes []string
	for i := range 380 {
		var b strings.Builder
		for p := range 10 {
			for w := range 42 {
				b.WriteString(words[(i*7+p*3+w*w)%len(words)] + " ")
			}
			b.WriteString("\n")
		}
		scenes = append(scenes, b.String())
	}
	s := shelf(t, scenes)
	s.SearchView("book0", SearchArgs{Words: "lamp"}) // read once
	start := time.Now()
	v, _ := s.SearchView("book0", SearchArgs{Words: "the grey harbour"})
	if took := time.Since(start); took > time.Second || v.Total == 0 {
		t.Errorf("%d paragraphs in %v", v.Total, took)
	} else {
		t.Logf("%d paragraphs in %v", v.Total, took)
	}
}
