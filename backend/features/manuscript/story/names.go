// Package story says who and what is in the scenes of a book, and how they
// stand to each other there (forge 81b-1), from the project's story bible
// and the text as they are: nothing it finds is kept, so nothing goes
// stale. Only an author's corrections are, on the scene's section.
package story

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Named is something with names to look for: a story bible's entry.
type Named struct {
	ID    string
	Names []string // as written, its title first
	// Person's first and last names count as names of theirs when nobody
	// else has them
	Person bool
}

// Mention is an entry named in a text.
type Mention struct {
	Entry string `json:"entry"`
	Count int    `json:"count"` // how often
	at    int    // where first
}

// Unsure is a name in a text that more than one entry goes by, with none of
// them there by a name of its own.
type Unsure struct {
	Name    string   `json:"name"`
	Entries []string `json:"entries"`
}

// Finder finds entries by their names in texts of one project.
type Finder struct {
	byFirst map[string][]pattern // by the first word, in lower case
	loose   []pattern            // names in a script without words apart
	texts   map[string]bool      // words the project's texts write in lower case
}

type pattern struct {
	words   []string // as written
	entries []string
	name    string
}

// word is a word of a text.
type word struct {
	text   string
	lower  string
	starts bool // begins a sentence, where any word has a capital
}

// NewFinder is a finder of the entries in texts, all of the project's: a
// word they also write in lower case (will, rose, hope) is a name only
// inside a sentence.
func NewFinder(entries []Named, texts []Text) *Finder {
	f := &Finder{byFirst: map[string][]pattern{}, texts: map[string]bool{}}
	for _, t := range texts {
		for _, w := range t.words {
			if w.text == w.lower {
				f.texts[w.lower] = true
			}
		}
	}
	taken := map[string][]string{} // by the name's words in lower case
	names := map[string]pattern{}
	add := func(entry, name string) {
		p := pattern{name: strings.TrimSpace(name)}
		for _, w := range split(name) {
			p.words = append(p.words, w.text)
		}
		if len(p.words) == 0 {
			return
		}
		// The Salt Stair is looked for as Salt Stair, so that the Salt Stair
		// Inn is seen to be longer; the Lamplighter needs its article
		if len(p.words) > 2 && strings.EqualFold(p.words[0], "the") {
			p.words = p.words[1:]
		}
		key := strings.ToLower(strings.Join(p.words, " "))
		if !slices.Contains(taken[key], entry) {
			taken[key] = append(taken[key], entry)
		}
		if _, has := names[key]; !has {
			names[key] = p
		}
	}
	for _, e := range entries {
		for _, n := range e.Names {
			add(e.ID, n)
		}
	}
	// Ada Okafor is also Ada and Okafor, unless that is somebody else, or a
	// word of the book (Captain Harrow, whose book has a captain in it)
	implied := map[string][]string{}
	for _, e := range entries {
		if !e.Person || len(e.Names) == 0 {
			continue
		}
		words := split(e.Names[0])
		// Sir Edmund Vane is Edmund, and Captain Rudd is Rudd
		titled := false
		for len(words) > 1 && titles[words[0].lower] {
			words, titled = words[1:], true
		}
		if len(words) < 2 && !titled {
			continue
		}
		for _, w := range []word{words[0], words[len(words)-1]} {
			if len([]rune(w.text)) < 2 || !capital(w.text) || f.texts[w.lower] || titles[w.lower] || taken[w.lower] != nil {
				continue
			}
			if !slices.Contains(implied[w.text], e.ID) {
				implied[w.text] = append(implied[w.text], e.ID)
			}
		}
	}
	for name, who := range implied {
		if len(who) == 1 {
			add(who[0], name)
		}
	}
	for key, p := range names {
		p.entries = taken[key]
		if unspaced(p.name) {
			f.loose = append(f.loose, p)
			continue
		}
		first := strings.ToLower(p.words[0])
		f.byFirst[first] = append(f.byFirst[first], p)
	}
	for _, list := range f.byFirst {
		// The longest first, so Salt Stair Inn is not the Salt Stair
		slices.SortFunc(list, func(a, b pattern) int {
			return cmp.Or(len(b.words)-len(a.words), strings.Compare(a.name, b.name))
		})
	}
	slices.SortFunc(f.loose, func(a, b pattern) int { return cmp.Or(len(b.name)-len(a.name), strings.Compare(a.name, b.name)) })
	return f
}

// titles are what people are called by before their names, which nobody is
// alone.
var titles = map[string]bool{}

func init() {
	for _, t := range strings.Fields("mr mrs ms miss mx dr prof rev st sir dame lord lady king queen prince princess captain aunt uncle father mother brother sister the of de la van von der den del di da du le el al bin ibn jr sr") {
		titles[t] = true
	}
}

// Text is a text split into its words, ready to look in many times.
type Text struct {
	words []word
	plain string   // for scripts without words apart; empty for others
	spots []spot   // the places it speaks of without a name (forge 81b-4)
	ways  []string // the sentences that may say where a place is (forge 81b-5)
}

// Read splits a plain text.
func Read(plain string) Text {
	t := Text{words: split(plain), spots: spots(plain), ways: ways(plain)}
	if unspaced(plain) {
		t.plain = plain
	}
	return t
}

// Find is who and what the text names, first named first, and the names it
// cannot tell apart. known are entries known to be there another way (an
// author said so), and not those known not to be: either settles a name two
// go by.
func (f *Finder) Find(t Text, known, not []string) ([]Mention, []Unsure) {
	found := map[string]*Mention{}
	count := func(entry string, at int) {
		m := found[entry]
		if m == nil {
			m = &Mention{Entry: entry, at: at}
			found[entry] = m
		}
		m.at = min(m.at, at)
		m.Count++
	}
	type hit struct {
		p  pattern
		at int
	}
	var shared, weak []hit
	take := func(p pattern, at int) {
		if len(p.entries) > 1 {
			shared = append(shared, hit{p, at})
			return
		}
		count(p.entries[0], at)
	}
	for i := 0; i < len(t.words); i++ {
		for _, p := range f.byFirst[t.words[i].lower] {
			ok, sure := f.matches(p, t.words[i:])
			if !ok {
				continue
			}
			if sure {
				take(p, i)
			} else {
				weak = append(weak, hit{p, i})
			}
			i += len(p.words) - 1
			break
		}
	}
	if t.plain != "" {
		rest := t.plain
		for _, p := range f.loose {
			if n := strings.Count(rest, p.name); n > 0 {
				at := strings.Index(t.plain, p.name)
				for range n {
					take(p, at)
				}
				rest = strings.ReplaceAll(rest, p.name, "\x00")
			}
		}
	}
	// "Will you" says nothing by itself, but counts once Will is there
	for _, h := range weak {
		if len(h.p.entries) == 1 && (found[h.p.entries[0]] != nil || slices.Contains(known, h.p.entries[0])) {
			count(h.p.entries[0], h.at)
		}
	}
	// A name two go by is whoever of them is there by another name
	var unsure []Unsure
	sureOf := map[string]bool{}
	for id := range found {
		sureOf[id] = true
	}
	for _, h := range shared {
		could := slices.DeleteFunc(slices.Clone(h.p.entries), func(id string) bool { return slices.Contains(not, id) })
		there := slices.DeleteFunc(slices.Clone(could), func(id string) bool { return !sureOf[id] && !slices.Contains(known, id) })
		switch {
		case len(there) > 0:
			if len(there) == 1 {
				count(there[0], h.at)
			}
		case len(could) == 1:
			count(could[0], h.at)
		case len(could) > 1 && !slices.ContainsFunc(unsure, func(u Unsure) bool { return u.Name == h.p.name }):
			unsure = append(unsure, Unsure{Name: h.p.name, Entries: could})
		}
	}
	out := make([]Mention, 0, len(found))
	for _, m := range found {
		out = append(out, *m)
	}
	slices.SortFunc(out, func(a, b Mention) int { return cmp.Or(a.at-b.at, strings.Compare(a.Entry, b.Entry)) })
	return out, unsure
}

// matches says whether words begin with the name, and whether that is sure:
// a single word that begins a sentence is not, when the book also writes it
// in lower case.
func (f *Finder) matches(p pattern, words []word) (ok, sure bool) {
	if len(words) < len(p.words) {
		return false, false
	}
	for i, n := range p.words {
		w := words[i]
		if i > 0 && w.starts {
			return false, false // the name does not run over a full stop
		}
		if w.lower != strings.ToLower(n) {
			return false, false
		}
		// A capital in the name is one in the text; the articles before a
		// name and names written small may be either
		if capital(n) && !capital(w.text) && !(i == 0 && len(p.words) > 1 && titles[w.lower]) {
			return false, false
		}
	}
	return true, len(p.words) > 1 || !words[0].starts || !capital(p.words[0]) || !f.texts[words[0].lower]
}

// split is a text's words: letters and digits, with the apostrophes and
// hyphens inside them, and without the 's of possession.
func split(s string) []word {
	s = norm.NFC.String(strings.NewReplacer("’", "'", "‘", "'", "ʼ", "'").Replace(s))
	var out []word
	rs := []rune(s)
	starts := true
	for i := 0; i < len(rs); {
		r := rs[i]
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			switch {
			case r == '\n', r == '!', r == '?', r == '…', r == ':', r == '“', r == '"', r == '«', r == '„', r == '。', r == '—', r == '–':
				starts = true
			case r == '.':
				// "Dr. Okafor" goes on; "She left. Will" does not
				if len(out) == 0 || !abbreviates(out[len(out)-1].text) {
					starts = true
				}
			}
			i++
			continue
		}
		j := i
		for j < len(rs) && (unicode.IsLetter(rs[j]) || unicode.IsDigit(rs[j]) || unicode.IsMark(rs[j]) ||
			((rs[j] == '\'' || rs[j] == '-') && j+1 < len(rs) && unicode.IsLetter(rs[j+1]))) {
			j++
		}
		w := string(rs[i:j])
		if t := strings.TrimSuffix(strings.TrimSuffix(w, "'s"), "'S"); t != "" {
			w = t
		}
		out = append(out, word{text: w, lower: strings.ToLower(w), starts: starts})
		starts = false
		i = j
	}
	return out
}

func abbreviates(w string) bool {
	return len([]rune(w)) == 1 && capital(w) || titles[strings.ToLower(w)] && len(w) <= 4 && capital(w)
}

func capital(w string) bool {
	for _, r := range w {
		return unicode.IsUpper(r) || unicode.IsTitle(r)
	}
	return false
}

// unspaced says whether a text has a script that puts no spaces between
// words.
func unspaced(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai) })
}
