package story

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
)

// Point is how far into a story its reader is: up to and with one scene, in
// the order the books are read (forge 81c-1). A companion answers from there,
// so nothing of a later scene is in what it is given.
type Point struct {
	*Story
	At int // the last scene read, by its place in Scenes; -1 for all of them
}

// PointAt is the story read as far as a page: a scene, or the last one
// under a part, chapter or book. For any other page it is the whole story.
func (s *Story) PointAt(page string) Point {
	p := Point{Story: s, At: -1}
	if i, ok := s.scene[page]; ok {
		p.At = i
		for j := i + 1; j < len(s.Scenes) && s.Scenes[j].Book == s.Scenes[i].Book && s.Scenes[j].Depth > s.Scenes[i].Depth; j++ {
			p.At = j
		}
		return p
	}
	if b := slices.IndexFunc(s.Books, func(b Book) bool { return b.ID == page }); b >= 0 {
		for i, sc := range s.Scenes {
			if sc.Book <= b {
				p.At = i
			}
		}
	}
	return p
}

// Read says whether scene i has been read by then.
func (p Point) Read(i int) bool { return p.At < 0 || i <= p.At }

// Later says whether scene i, though read, happens after the scene they are
// at, as a prequel's reader knows the book it leads up to.
func (p Point) Later(i int) bool { return p.At >= 0 && p.Scenes[i].When > p.Scenes[p.At].When }

// Under are the scenes a page is or holds, by their places: a book's, a
// part's, a chapter's, or a scene alone.
func (s *Story) Under(page string) []int {
	var out []int
	under := map[string]bool{page: true}
	for i, sc := range s.Scenes {
		if s.Books[sc.Book].ID == page || under[sc.ID] || under[sc.Parent] {
			under[sc.ID] = true
			out = append(out, i)
		}
	}
	return out
}

// Label names scene i, with its chapter, and its book when there are
// several.
func (s *Story) Label(i int) string {
	sc := s.Scenes[i]
	name := sc.Title
	if p, ok := s.scene[sc.Parent]; ok {
		name = s.Scenes[p].Title + ", " + name
	}
	if len(s.Books) > 1 {
		name = s.Books[sc.Book].Title + ": " + name
	}
	return name
}

// Words are scene i's own, paragraph by paragraph.
func (s *Story) Words(i int) string { return plain(s.Scenes[i].file) }

// VolumeOf is the Volume scene i is kept in.
func (s *Story) VolumeOf(i int) string { return s.Scenes[i].volume }

// Link opens scene i in its book, at these words when there are any.
func (s *Story) Link(i int, words string) string {
	sc := s.Scenes[i]
	link := "workbench:msBook/" + s.Books[sc.Book].ID + "?scene=" + sc.ID
	if words = opening(words); words != "" {
		link += "&quote=" + escape(words)
	}
	return link
}

// opening is the first few words of a passage, enough to find it by.
func opening(text string) string {
	text, _, _ = strings.Cut(strings.TrimSpace(text), "\n")
	if fields := strings.Fields(text); len(fields) > 12 {
		text = strings.Join(fields[:12], " ")
	}
	return strings.TrimSuffix(cut(text, 160), "…")
}

// escape writes a query value; + for a space reads the same in a browser.
func escape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// How much of a story a round is told of beside the open scene.
const (
	earlierScenes = 60
	othersMet     = 120
	sceneText     = 24_000
)

// Around is what a companion knows of a point before it reads anything:
// where it is, its text, who and what is there and how they stand, the
// scenes before it, and who else has been met. Text is empty when the page
// has none.
type Around struct {
	Title, Text, Here, Earlier string
}

// Around tells of the scene a point is at; false for one at none.
func (p Point) Around(page string) (Around, bool) {
	i, ok := p.scene[page]
	if !ok {
		return Around{}, false
	}
	sc := p.Scenes[i]
	a := Around{Title: p.Label(i), Text: p.Words(i)}
	if len(a.Text) > sceneText {
		a.Text = cut(a.Text, sceneText) + "\n(It goes on: read the rest with story_read.)"
	}
	var b strings.Builder
	line := func(name, v string) {
		if v = strings.TrimSpace(v); v != "" {
			fmt.Fprintf(&b, "%s: %s\n", name, v)
		}
	}
	line("Kind", sc.Kind)
	line("Status", sc.Status)
	line("When", sc.StoryTime)
	line("What the author means it to do", sc.Synopsis)
	if len(sc.Who) > 0 {
		b.WriteString("Who and what is in it:\n")
		for _, w := range sc.Who {
			e := p.View.Entries[p.entry[w.Entry]]
			fmt.Fprintf(&b, "- %s (%s%s%s): %s\n", e.Title, strings.ToLower(p.ref(e.ID).Kind),
				map[bool]string{true: ", whose eyes it is seen through"}[w.How == "pov"],
				map[bool]string{true: ", first met here"}[p.first(e.ID) == i], cut(e.Summary, 300))
		}
	}
	here := map[string]bool{}
	for _, w := range sc.Who {
		here[w.Entry] = true
	}
	met := func(id string) bool { f := p.first(id); return f >= 0 && p.Read(f) }
	if ties := p.ties(func(from, to string) bool { return (here[from] || here[to]) && met(from) && met(to) }, page); len(ties) > 0 {
		b.WriteString("How they stand to each other and to those met before, here:\n- " + strings.Join(ties[:min(len(ties), 80)], "\n- ") + "\n")
	}
	var others []string
	for _, e := range p.View.Entries {
		if !e.Proposed && !here[e.ID] && chronicle.Met(e.Type) && met(e.ID) && len(others) < othersMet {
			others = append(others, e.Title)
		}
	}
	line("Met before, and not here", strings.Join(others, ", "))
	a.Here = b.String()

	b.Reset()
	from := max(0, i-earlierScenes)
	if from > 0 {
		fmt.Fprintf(&b, "(%d before these are left out: story_search finds what is in them.)\n", from)
	}
	for j := from; j < i; j++ {
		x := p.Scenes[j]
		what := x.Synopsis
		if x.Check != nil {
			what = cmp.Or(x.Check.Happens, what)
		}
		fmt.Fprintf(&b, "- %s (page %s%s)%s\n", p.Label(j), x.ID, map[bool]string{true: "; it happens after the open scene, so nobody in that scene knows of it"}[p.Later(j)],
			map[bool]string{true: ": " + cut(strings.Join(strings.Fields(what), " "), 240)}[what != ""])
	}
	a.Earlier = b.String()
	return a, true
}

// ties are the links that which chooses, in words, as they stand at a scene.
func (p Point) ties(which func(from, to string) bool, at string) []string {
	var out []string
	for _, l := range p.View.Links {
		if !which(l.From, l.To) || !p.Stands(l, at) {
			continue
		}
		t := p.tie(l, l.From).Text
		if l.Note != "" {
			t += " (" + cut(l.Note, 160) + ")"
		}
		if !p.Known(l, at) {
			t += " (a secret: the reader has not been told by here)"
		}
		out = append(out, t)
	}
	return out
}

// Someone is an entry of a story bible as it stands at a point.
type Someone struct {
	Entry   string           `json:"entry"`
	Name    string           `json:"name"`
	Kind    string           `json:"kind"`
	Names   []string         `json:"names"`
	Summary string           `json:"summary"`
	Notes   string           `json:"notes,omitempty"`
	Facts   []map[string]any `json:"facts"`
	Ties    []string         `json:"ties"`
	Scenes  []map[string]any `json:"scenes"` // those it is in, by then
}

// Someone is the entry that goes by a name, or has an id, as things stand at
// a point. met is false when no scene by then has it though a later one
// does, and then the rest is empty.
func (p Point) Someone(name, at string) (one Someone, met, found bool) {
	e, ok := p.entry[name]
	if !ok {
		want := strings.ToLower(strings.TrimSpace(name))
		match := func(same func(n string) bool) int {
			return slices.IndexFunc(p.View.Entries, func(e chronicleservice.EntryView) bool {
				return !e.Proposed && slices.ContainsFunc(e.Names, func(n string) bool { return same(strings.ToLower(n)) })
			})
		}
		if e = match(func(n string) bool { return n == want }); e < 0 && want != "" {
			e = match(func(n string) bool { return strings.Contains(n, want) || len(n) > 3 && strings.Contains(want, n) })
		}
		if e < 0 {
			return Someone{}, false, false
		}
	}
	v := p.View.Entries[e]
	if p.after(v.ID) {
		return Someone{}, false, true
	}
	one = Someone{Entry: v.ID, Name: v.Title, Kind: p.ref(v.ID).Kind, Names: v.Names, Summary: v.Summary, Notes: cut(v.Notes, 4000), Facts: []map[string]any{}, Scenes: []map[string]any{}}
	for _, f := range v.Shown {
		one.Facts = append(one.Facts, map[string]any{"name": f.Name, "text": f.Text})
	}
	if one.Ties = p.ties(func(from, to string) bool {
		return from == v.ID && !p.after(to) || to == v.ID && !p.after(from)
	}, at); one.Ties == nil {
		one.Ties = []string{}
	}
	for i := range p.Scenes {
		if p.Read(i) && p.isIn(i, v.ID) {
			s := map[string]any{"page": p.Scenes[i].ID, "title": p.Label(i)}
			if p.Later(i) {
				s["happens"] = "after the open scene"
			}
			one.Scenes = append(one.Scenes, s)
		}
	}
	return one, true, true
}

// after says whether an entry is first met after the point.
func (p Point) after(id string) bool { f := p.first(id); return f >= 0 && !p.Read(f) }

// Hit is a passage a search found.
type Hit struct {
	Scene int
	Text  string
	score float64
}

// passage is about how many characters one hit gives.
const passage = 700

// Search finds the passages of the scenes read by then that have the most of
// a query's words, the rarer ones counting for more; with whole, of all.
func (p Point) Search(query string, whole bool, most int) []Hit {
	loose := unspaced(query)
	var want []string
	for _, w := range split(query) {
		if len([]rune(w.lower)) > 2 && !slices.Contains(want, w.lower) || loose {
			want = append(want, w.lower)
		}
	}
	has := func(words []word, lower, w string) bool {
		if loose {
			return strings.Contains(lower, w)
		}
		stem := []rune(w)
		if len(stem) > 5 { // describe finds described and describing
			stem = stem[:max(5, len(stem)-2)]
		}
		return slices.ContainsFunc(words, func(x word) bool { return x.lower == w || len(stem) >= 5 && strings.HasPrefix(x.lower, string(stem)) })
	}
	type para struct {
		scene int
		text  string
		got   []int
	}
	var paras []para
	seen := make([]int, len(want))
	for i := range p.Scenes {
		if !whole && !p.Read(i) {
			continue
		}
		var b strings.Builder
		add := func() {
			if b.Len() == 0 {
				return
			}
			x := para{scene: i, text: strings.TrimSpace(b.String())}
			b.Reset()
			words, lower := split(x.text), strings.ToLower(x.text)
			for n, w := range want {
				if has(words, lower, w) {
					x.got = append(x.got, n)
					seen[n]++
				}
			}
			if len(x.got) > 0 {
				paras = append(paras, x)
			}
		}
		for _, t := range pieces(p.Words(i)) {
			if b.Len() > 0 && b.Len()+len(t) > passage {
				add()
			}
			b.WriteString(t + "\n")
		}
		add()
	}
	hits := make([]Hit, 0, len(paras))
	for _, x := range paras {
		h := Hit{Scene: x.scene, Text: cut(x.text, 3*passage)}
		for _, n := range x.got {
			h.score += math.Log(1 + float64(len(paras))/float64(seen[n]))
		}
		hits = append(hits, h)
	}
	slices.SortStableFunc(hits, func(a, b Hit) int { return cmp.Compare(b.score, a.score) })
	return hits[:min(most, len(hits))]
}

// SceneOf is a page's place among the scenes; false when it is none.
func (s *Story) SceneOf(page string) (int, bool) {
	i, ok := s.scene[page]
	return i, ok
}
