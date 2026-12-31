package story

import (
	"cmp"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// Finding a passage while a book is written or read (forge 81a-8): at once by
// its words, ranked by BM25 over the text as it is saved, and, when somebody
// asks for it, by what they mean, through the search index's embeddings.

// SearchQuery finds passages of one book.
const SearchQuery = "story.search"

const (
	mostFound     = 50  // passages given when nobody says how many
	mostFoundEver = 500 // passages given at once, whatever is asked
	mostNear      = 15  // passages near in meaning: past these they are hardly near
	mostTitles    = 10
	sideChars     = 90 // of the text on each side of the words found
	nearChars     = 260
)

// What a search by meaning could not do, for whoever asked.
const (
	WhyOff         = "off"         // the book is closed to AI
	WhyUnavailable = "unavailable" // no model answers that can tell what words mean
)

// Near is a passage the search index has, and the page it is of.
type Near struct{ Page, Text string }

// SearchArgs is what is looked for in a book.
type SearchArgs struct {
	Words   string
	Order   string // read for the order it is read in, else the best first
	Most    int
	Meaning bool
}

// SearchView is what a search of a book found.
type SearchView struct {
	Book   string     `json:"book"`
	Title  string     `json:"title"`
	Words  string     `json:"words"`
	Titles []SceneRef `json:"titles"` // parts, chapters and scenes called so
	Places []Passage  `json:"places"`
	Total  int        `json:"total"`  // paragraphs that have them
	Some   bool       `json:"some"`   // no paragraph has all of the words, so these have some of them
	Why    string     `json:"why"`    // why it was not looked for by meaning
	Unread int        `json:"unread"` // scenes the search index has not read for that yet
}

// Passage is a paragraph found, cut to what is around the words.
type Passage struct {
	Key   string    `json:"key"`
	Scene *SceneRef `json:"scene"`
	Where string    `json:"where"` // the chapter and the scene, as the outline names them
	Text  string    `json:"text"`
	Marks []string  `json:"marks"` // what in it was looked for, as it is written there
	Show  Show      `json:"show"`
}

// Show is what an editor of the page needs to go to a passage: the words to
// select, and the text they are in, exactly as the page has it.
type Show struct {
	Page  string `json:"page"`
	Text  string `json:"text"`
	Words string `json:"words"`
}

// block is a paragraph of a page, split once.
type block struct {
	text  string
	words []string // in lower case
}

// blocks keeps the paragraphs of pages read before, by file, until the file
// changes, as texts does their words.
var blocks = struct {
	sync.Mutex
	files map[string]readBlocks
	words int
}{files: map[string]readBlocks{}}

type readBlocks struct {
	at     time.Time
	size   int64
	blocks []block
	words  int
}

func blocksOf(path string) []block {
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil // not written yet
	}
	blocks.Lock()
	kept, ok := blocks.files[path]
	blocks.Unlock()
	if ok && kept.at.Equal(info.ModTime()) && kept.size == info.Size() {
		return kept.blocks
	}
	now := readBlocks{at: info.ModTime(), size: info.Size()}
	for _, b := range prosemirror.TextBlocks(documentOf(path)) {
		if strings.TrimSpace(b.Text) == "" {
			continue
		}
		one := block{text: b.Text}
		for _, w := range split(b.Text) {
			one.words = append(one.words, w.lower)
		}
		now.blocks = append(now.blocks, one)
		now.words += len(one.words)
	}
	blocks.Lock()
	defer blocks.Unlock()
	blocks.words += now.words - blocks.files[path].words
	if blocks.words > maxWords {
		clear(blocks.files)
		blocks.words = now.words
	}
	blocks.files[path] = now
	return now.blocks
}

// term is one word looked for.
type term struct {
	word  string
	bases []string // what it may be a form of
	last  bool     // still being typed, perhaps: what begins with it counts too
	idf   float64  // how much it says, by how few paragraphs have it
}

// bases are the words one may be a form of, itself among them: described is
// of describe, or of describ, which nothing else is.
func bases(w string) []string {
	out := []string{w}
	add := func(b string, more ...string) {
		if utf8.RuneCountInString(b) < 3 { // thing is no form of th
			return
		}
		out = append(out, b)
		for _, m := range more {
			out = append(out, b+m)
		}
		if n := len(b); b[n-1] == b[n-2] { // running, stopped
			out = append(out, b[:n-1])
		}
	}
	switch {
	case strings.HasSuffix(w, "ing"):
		add(w[:len(w)-3], "e")
	case strings.HasSuffix(w, "ied"), strings.HasSuffix(w, "ies"):
		add(w[:len(w)-3] + "y")
	case strings.HasSuffix(w, "ed"), strings.HasSuffix(w, "es"):
		add(w[:len(w)-2], "e")
	case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
		add(w[:len(w)-1])
	}
	return out
}

func termsOf(query string) []term {
	var out []term
	words := split(query)
	for i, w := range words {
		if slices.ContainsFunc(out, func(t term) bool { return t.word == w.lower }) {
			continue
		}
		t := term{word: w.lower, bases: bases(w.lower)}
		t.last = i == len(words)-1 && utf8.RuneCountInString(w.lower) > 2
		out = append(out, t)
	}
	return out
}

// weight is how much a word of the text counts for a term: itself wholly,
// another form of it, or what it is the beginning of, less.
func (t term) weight(word string) float64 {
	if word == t.word {
		return 1
	}
	if t.last && strings.HasPrefix(word, t.word) {
		return 0.5
	}
	if len(word) < 3 || len(t.word) < 3 || word[:2] != t.word[:2] { // quick to tell, and most are not
		return 0
	}
	for _, b := range bases(word) {
		if slices.Contains(t.bases, b) {
			return 0.5
		}
	}
	return 0
}

// BM25's usual constants: how soon more of a word stops counting for more,
// and how much a long paragraph is held against it.
const bm25K, bm25B = 1.2, 0.75

// found is a paragraph that has what is looked for.
type found struct {
	scene, block int
	text         string
	score        float64
	from, to     int // the first of the words, or the whole phrase
	phrase       bool
	terms        int // how many of them it has
	marks        []string
}

// SearchView finds the paragraphs of a book that have some words; false when
// the story has no such book. The phrase as it is typed comes before its
// words apart, then what BM25 ranks best.
func (s *Story) SearchView(book string, a SearchArgs) (SearchView, bool) {
	b := slices.IndexFunc(s.Books, func(b Book) bool { return b.ID == book })
	if b < 0 {
		return SearchView{}, false
	}
	query := strings.TrimSpace(a.Words)
	v := SearchView{Book: book, Title: s.Books[b].Title, Words: query, Titles: []SceneRef{}, Places: []Passage{}}
	if query == "" || len(query) > 200 {
		return v, true
	}
	if unspaced(query) {
		s.searchLoose(b, query, a, &v)
		return v, true
	}
	terms := termsOf(query)
	if len(terms) == 0 { // a dash, or a question mark
		s.searchLoose(b, query, a, &v)
		return v, true
	}
	phrase := Swap{Words: query}
	find := phrase.pattern()
	in := make([]int, len(terms)) // in how many paragraphs each is
	paragraphs, length := 0, 0
	type candidate struct {
		found
		tf    []float64
		words int
	}
	var all []candidate
	for i, sc := range s.Scenes {
		if sc.Book != b {
			continue
		}
		if titleHas(sc.Title, terms) && len(v.Titles) < mostTitles {
			v.Titles = append(v.Titles, *s.sceneRef(sc.ID))
		}
		for n, bl := range blocksOf(sc.file) {
			paragraphs++
			length += len(bl.words)
			var tf []float64
			for _, w := range bl.words {
				for t := range terms {
					if x := terms[t].weight(w); x > 0 {
						if tf == nil {
							tf = make([]float64, len(terms))
						}
						tf[t] += x
					}
				}
			}
			if tf == nil {
				continue
			}
			c := candidate{found: found{scene: i, block: n, text: bl.text}, tf: tf, words: len(bl.words)}
			for t := range tf {
				if tf[t] > 0 {
					in[t]++
					c.terms++
				}
			}
			all = append(all, c)
		}
	}
	whole := slices.ContainsFunc(all, func(c candidate) bool { return c.terms == len(terms) })
	v.Some = !whole && len(all) > 0
	average := float64(length) / float64(max(paragraphs, 1))
	hits := make([]found, 0, len(all))
	for t := range terms {
		terms[t].idf = math.Log(1 + (float64(paragraphs-in[t])+0.5)/(float64(in[t])+0.5))
	}
	for _, c := range all {
		if whole && c.terms < len(terms) {
			continue
		}
		for t, tf := range c.tf {
			c.score += terms[t].idf * tf * (bm25K + 1) / (tf + bm25K*(1-bm25B+bm25B*float64(c.words)/average))
		}
		if len(terms) > 1 && c.terms == len(terms) {
			if at := phrase.placesInLine(find, c.text); len(at) > 0 {
				c.phrase, c.from, c.to = true, at[0][0], at[0][1]
			}
		}
		hits = append(hits, c.found)
	}
	v.Total = len(hits)
	for _, h := range best(hits, a) {
		s.mark(&h, terms)
		v.Places = append(v.Places, s.passage(h))
	}
	return v, true
}

// best are the paragraphs to give, in the order asked for.
func best(hits []found, a SearchArgs) []found {
	if a.Order != "read" {
		slices.SortStableFunc(hits, func(x, y found) int {
			if x.phrase != y.phrase {
				return btoi(y.phrase) - btoi(x.phrase)
			}
			return cmp.Compare(y.score, x.score)
		})
	}
	most := a.Most
	if most <= 0 {
		most = mostFound
	}
	return hits[:min(most, mostFoundEver, len(hits))]
}

// little are words that are everywhere, and are not marked beside others.
var little = map[string]bool{"a": true, "an": true, "and": true, "as": true, "at": true, "but": true, "by": true, "for": true, "from": true, "had": true,
	"he": true, "her": true, "his": true, "i": true, "in": true, "is": true, "it": true, "of": true, "on": true, "or": true, "she": true, "that": true,
	"the": true, "they": true, "to": true, "was": true, "were": true, "with": true, "you": true}

// has says whether a paragraph has any of some words.
func (h *found) has(terms []term) bool {
	return slices.ContainsFunc(written(h.text), func(w at) bool {
		return slices.ContainsFunc(terms, func(t term) bool { return t.weight(w.lower) > 0 })
	})
}

// mark finds what of a paragraph was looked for: the phrase, or each word,
// the one that says most to go to.
func (s *Story) mark(h *found, terms []term) {
	if h.phrase {
		h.marks = []string{h.text[h.from:h.to]}
		return
	}
	h.from, h.to = -1, -1
	bestWeight := 0.0
	if telling := slices.DeleteFunc(slices.Clone(terms), func(t term) bool { return little[t.word] }); h.has(telling) {
		terms = telling
	}
	for _, w := range written(h.text) {
		weight := 0.0
		for _, t := range terms {
			weight = max(weight, t.weight(w.lower)*t.idf)
		}
		if weight == 0 {
			continue
		}
		if weight > bestWeight {
			h.from, h.to, bestWeight = w.from, w.to, weight
		}
		if text := h.text[w.from:w.to]; !slices.Contains(h.marks, text) {
			h.marks = append(h.marks, text)
		}
	}
	if h.from < 0 {
		h.from, h.to = 0, 0
	}
}

// at is a word where a line has it.
type at struct {
	lower    string
	from, to int
}

// written are the words of a line as split reads them, with their places.
func written(line string) []at {
	var out []at
	from := -1
	flush := func(to int) {
		if from < 0 {
			return
		}
		start := from
		from = -1
		piece := line[start:to]
		for _, w := range split(piece) { // one, but for what split takes apart
			i := strings.Index(piece, w.text)
			if i < 0 { // written with another apostrophe or accent
				out = append(out, at{w.lower, start, to})
				return
			}
			out = append(out, at{w.lower, start + i, start + i + len(w.text)})
		}
	}
	for i, r := range line {
		if strings.ContainsRune(" \t\n\u00a0\uFFFC—–…", r) {
			flush(i)
		} else if from < 0 {
			from = i
		}
	}
	flush(len(line))
	return out
}

func titleHas(title string, terms []term) bool {
	words := split(title)
	for _, t := range terms {
		if !slices.ContainsFunc(words, func(w word) bool { return t.weight(w.lower) > 0 }) {
			return false
		}
	}
	return true
}

// searchLoose looks for a text as it is typed, where there are no words
// apart to rank by.
func (s *Story) searchLoose(b int, query string, a SearchArgs, v *SearchView) {
	f := Swap{Words: query, Parts: true}
	find := f.pattern()
	var hits []found
	for i, sc := range s.Scenes {
		if sc.Book != b {
			continue
		}
		if len(f.placesInLine(find, sc.Title)) > 0 && len(v.Titles) < mostTitles {
			v.Titles = append(v.Titles, *s.sceneRef(sc.ID))
		}
		for n, bl := range blocksOf(sc.file) {
			if at := f.placesInLine(find, bl.text); len(at) > 0 {
				hits = append(hits, found{scene: i, block: n, text: bl.text, from: at[0][0], to: at[0][1], score: float64(len(at)), marks: []string{bl.text[at[0][0]:at[0][1]]}})
			}
		}
	}
	v.Total = len(hits)
	for _, h := range best(hits, a) {
		v.Places = append(v.Places, s.passage(h))
	}
}

// passage is a paragraph found, as it is shown.
func (s *Story) passage(h found) Passage {
	id := s.Scenes[h.scene].ID
	return Passage{Key: id + ":" + strconv.Itoa(h.block), Scene: s.sceneRef(id), Where: s.nameOf(h.scene), Marks: h.marks,
		Text: unmarked(around(h.text, h.from, h.to, sideChars)),
		Show: Show{Page: id, Text: window(h.text, h.from, h.to), Words: h.text[h.from:h.to]}}
}

// nameOf names a scene by its chapter too: many are called Scene 1.
func (s *Story) nameOf(i int) string {
	sc := s.Scenes[i]
	title := func(t string) string { return cmp.Or(strings.TrimSpace(t), "Untitled") }
	if up, ok := s.scene[sc.Parent]; ok && sc.Kind == manuscript.KindScene {
		return title(s.Scenes[up].Title) + " · " + title(sc.Title)
	}
	return title(sc.Title)
}

// window is the text around the words, exactly as it is, to tell this place
// from others with the same words.
func window(line string, from, to int) string {
	a, b := max(0, from-60), min(len(line), to+60)
	for a > 0 && !utf8.RuneStart(line[a]) {
		a--
	}
	for b < len(line) && !utf8.RuneStart(line[b]) {
		b++
	}
	return line[a:b]
}

func unmarked(s string) string { return strings.ReplaceAll(s, "\uFFFC", " ") }

// NearView are the paragraphs of a book that passages of the search index
// are from, as the book is now; false when there is no such book.
func (s *Story) NearView(book string, a SearchArgs, near []Near) (SearchView, bool) {
	b := slices.IndexFunc(s.Books, func(b Book) bool { return b.ID == book })
	if b < 0 {
		return SearchView{}, false
	}
	v := SearchView{Book: book, Title: s.Books[b].Title, Words: strings.TrimSpace(a.Words), Titles: []SceneRef{}, Places: []Passage{}}
	seen := map[string]bool{}
	for _, n := range near {
		i, ok := s.scene[n.Page]
		if !ok || s.Scenes[i].Book != b || len(v.Places) >= mostNear {
			continue
		}
		at := locate(blocksOf(s.Scenes[i].file), n.Text)
		if at < 0 {
			continue // written over since the index read it
		}
		text := blocksOf(s.Scenes[i].file)[at].text
		p := Passage{Key: n.Page + ":" + strconv.Itoa(at), Scene: s.sceneRef(n.Page), Where: s.nameOf(i), Text: unmarked(cut(text, nearChars)), Marks: []string{},
			Show: Show{Page: n.Page, Text: window(text, 0, 0), Words: opening(text)}}
		if !seen[p.Key] {
			seen[p.Key] = true
			v.Places = append(v.Places, p)
		}
	}
	v.Total = len(v.Places)
	return v, true
}

// together is how many words in a row a paragraph and a passage share to be
// the same text.
const together = 4

// shares are how many runs of words each paragraph has in common with a
// passage of the index, which may begin or end within one.
func shares(paragraphs []block, passage string) []int {
	out := make([]int, len(paragraphs))
	words := lowers(split(passage))
	if len(words) == 0 {
		return out
	}
	runs := map[string]bool{}
	for n := range together { // short paragraphs are held to all they have
		for i := 0; i+n < len(words); i++ {
			runs[strings.Join(words[i:i+n+1], " ")] = true
		}
	}
	for i, p := range paragraphs {
		n := min(together, len(p.words))
		for j := 0; n > 0 && j+n <= len(p.words); j++ {
			if runs[strings.Join(p.words[j:j+n], " ")] {
				out[i]++
			}
		}
	}
	return out
}

// locate is the paragraph a passage has most of, -1 when it has none.
func locate(paragraphs []block, passage string) int {
	at, most := -1, 0
	for i, n := range shares(paragraphs, passage) {
		if n > most {
			at, most = i, n
		}
	}
	return at
}

// mostCompared is how many paragraphs are compared with what is looked for,
// and leastWords what one has to have: a "Yes," is near anything.
const mostCompared, leastWords = 400, 4

// closest takes the passages the index found apart into their paragraphs,
// and gives those nearest to what is looked for; the passages as they are
// when that cannot be told.
func (s *Story) closest(args features.ServiceArgs, d Deps, words string, near []Near) []Near {
	if d.Closest == nil || len(near) == 0 {
		return near
	}
	var out []Near
	var texts []string
	seen := map[string]bool{}
	for _, n := range near {
		i, ok := s.scene[n.Page]
		if !ok {
			continue
		}
		paragraphs := blocksOf(s.Scenes[i].file)
		for at, same := range shares(paragraphs, n.Text) {
			p := paragraphs[at]
			key := n.Page + ":" + strconv.Itoa(at)
			if same == 0 || len(p.words) < leastWords || seen[key] || len(texts) >= mostCompared {
				continue
			}
			seen[key] = true
			out, texts = append(out, Near{Page: n.Page, Text: p.text}), append(texts, unmarked(p.text))
		}
	}
	order, ok := d.Closest(args, words, texts)
	if !ok {
		return near
	}
	best := make([]Near, 0, len(order))
	for _, i := range order {
		best = append(best, out[i])
	}
	return best
}

func lowers(words []word) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = w.lower
	}
	return out
}

// near asks the search index for what in a book is near some words in
// meaning, and says why when it cannot.
func (s *Story) near(args features.ServiceArgs, d Deps, book string, a SearchArgs) ([]Near, string) {
	b := slices.IndexFunc(s.Books, func(b Book) bool { return b.ID == book })
	query := strings.TrimSpace(a.Words)
	if b < 0 || query == "" || len(query) > 200 {
		return nil, ""
	}
	if s.Closed {
		return nil, WhyOff
	}
	if d.Near == nil {
		return nil, WhyUnavailable
	}
	var others []string // the other books of the series, which would take the places
	for _, sc := range s.Scenes {
		if sc.Book == b || sc.file == "" {
			continue
		}
		if rel, err := filepath.Rel(d.Docs.Root, sc.file); err == nil {
			others = append(others, filepath.ToSlash(rel))
		}
	}
	got, ok := d.Near(args, s.Project, query, others)
	if !ok {
		return nil, WhyUnavailable
	}
	return s.closest(args, d, query, got), ""
}

// unread is how many scenes of a book cannot be found by meaning yet, as
// just after it was brought in.
func (s *Story) unread(book string) int {
	n := 0
	for _, sc := range s.Scenes {
		if s.Books[sc.Book].ID != book || len(blocksOf(sc.file)) == 0 {
			continue
		}
		if meta, err := indexservice.ReadMeta(sc.file); err != nil || meta.KeywordOnly {
			n++
		}
	}
	return n
}
