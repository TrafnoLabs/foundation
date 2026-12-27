package layout

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/text"
)

// A folder may hold a book twice: one file with all of it, and one for each
// of its parts (forge 81a-6). The parts are what the author works on, so
// the book is made of them, and the whole gives only what has no file.

const (
	wholeFrom = 0.4 // of a whole is in its parts; less, and it is a book with some chapters beside it
	fewWords  = run // a line with fewer words says too little to be missed
	maxOnly   = 3   // chapters named as having something no part has
)

// read is a file with the sections found in it.
type read struct {
	f        File
	sections []Section
	// kept are sections taken out of a whole: they are as they should be
	kept bool
	of   book   // the book they are of
	part string // what the whole calls the part this file is, when it is one
}

// book is a book that is there whole and in parts: the whole's id and title.
type book struct{ id, title string }

// whole is a file that holds a book there are parts of, by their places
// among the files read.
type whole struct {
	at    int
	parts []int
}

// findWholes finds the files that hold what two or more others hold
// between them, whatever they are called and wherever they are.
func findWholes(files []read) []whole {
	runs := make([]map[uint64]struct{}, len(files))
	order := make([]int, len(files))
	for i, r := range files {
		runs[i], order[i] = runsOf(r.f, sample), i
	}
	shares := func(a, b int) float64 { // of a in b
		if len(runs[a]) < fewRuns {
			return 0
		}
		return float64(common(runs[a], runs[b])) / float64(len(runs[a]))
	}
	// the shortest first, so that a whole is never taken for a part of
	// another draft of the whole
	slices.SortStableFunc(order, func(a, b int) int { return len(runs[a]) - len(runs[b]) })
	isWhole := map[int]bool{}
	var out []whole
	for n, i := range order {
		var parts []int
		for _, j := range order[:n] {
			if !isWhole[j] && shares(j, i) >= alikeFrom &&
				!slices.ContainsFunc(parts, func(k int) bool { return shares(k, j) >= alikeFrom || shares(j, k) >= alikeFrom }) {
				parts = append(parts, j)
			}
		}
		if len(parts) < 2 {
			continue
		}
		held := map[uint64]struct{}{}
		for _, j := range parts {
			for h := range runs[j] {
				held[h] = struct{}{}
			}
		}
		if float64(common(runs[i], held)) < wholeFrom*float64(len(runs[i])) {
			continue
		}
		isWhole[i] = true
		slices.Sort(parts)
		out = append(out, whole{i, parts})
	}
	return out
}

func common(a, b map[uint64]struct{}) int {
	n := 0
	for h := range a {
		if _, ok := b[h]; ok {
			n++
		}
	}
	return n
}

// unit is what a file of its own would hold: a part or a chapter of the
// whole, with its scenes.
type unit struct {
	secs []Section
	by   int // the place of the file that holds it, -1 for none
}

// split says what of a whole is taken because no part has it, and which
// file each comes after (-1 for the start), and gives the parts in the
// order the whole has them, with what it calls each that is a part of it.
func (w whole) split(files []read, elsewhere map[int]bool) (kept map[int][]Section, order []int, called map[int]string) {
	r := files[w.at]
	of := manuscript.KindChapter
	count := 0
	for _, s := range r.sections {
		if s.Kind == manuscript.KindPart {
			count++
		}
	}
	if count > 1 {
		of = manuscript.KindPart
	}
	runs := map[int]map[uint64]struct{}{}
	single := true // every file is a chapter or less
	for _, i := range w.parts {
		runs[i] = runsOf(files[i].f, 1)
		n := 0
		for _, s := range files[i].sections {
			if s.Kind == manuscript.KindChapter {
				n++
			}
		}
		single = single && n < 2
	}
	var units []unit
	for _, s := range r.sections {
		if len(units) == 0 || s.Kind == of || s.Kind == manuscript.KindMatter && of == manuscript.KindChapter {
			units = append(units, unit{by: -1})
		}
		u := &units[len(units)-1]
		u.secs = append(u.secs, s)
	}
	called, held := map[int]string{}, map[int]int{}
	for k := range units {
		u := &units[k]
		mine := runsIn(textOf(r.f, u.secs[0].From, u.secs[len(u.secs)-1].To), 1)
		best := 0
		for _, i := range w.parts {
			if n := common(mine, runs[i]); n > best && float64(n) >= alikeFrom/2*float64(len(mine)) {
				best, u.by = n, i
			}
		}
		if u.by >= 0 && !slices.Contains(order, u.by) {
			order = append(order, u.by)
		}
		if u.by >= 0 {
			held[u.by]++
			called[u.by] = ""
			if head := u.secs[0]; held[u.by] == 1 && head.Kind == manuscript.KindPart {
				called[u.by] = head.Title
			}
		}
	}
	for i, n := range held {
		if n > 1 && !slices.ContainsFunc(files[i].sections, func(s Section) bool { return s.Kind == manuscript.KindPart }) {
			// two parts in one file, and nothing to say where the second begins
			called = nil
		}
	}
	for _, i := range w.parts {
		if !slices.Contains(order, i) {
			order = append(order, i)
		}
	}

	kept = map[int][]Section{}
	last := -1
	for k, u := range units {
		if u.by >= 0 {
			last = u.by
			continue
		}
		if k == 0 {
			// a title page is the whole's; a prologue is not
			for len(u.secs) > 1 && u.secs[0].Kind != of && u.secs[0].Head == 0 {
				u.secs = u.secs[1:]
			}
		}
		head := u.secs[0]
		words := 0
		for _, s := range u.secs {
			words += s.Words
		}
		next := -1
		for _, after := range units[k+1:] {
			if next = after.by; next >= 0 {
				break
			}
		}
		switch {
		case words == 0, head.Kind != of && head.Head == 0:
		case last >= 0 && last == next:
			// cut from the middle of a part
		case of == manuscript.KindChapter && !single:
			// one of a part's chapters, which its author took out
		case w.rewritten(files, elsewhere, head):
		default:
			kept[last] = append(kept[last], u.secs...)
		}
	}
	return kept, order, called
}

// elsewhere are the files that are other wholes, or parts of them alone.
func elsewhere(all []whole, w whole) map[int]bool {
	out := map[int]bool{}
	for _, o := range all {
		if o.at == w.at {
			continue
		}
		out[o.at] = true
		for _, i := range o.parts {
			out[i] = !slices.Contains(w.parts, i)
		}
	}
	return out
}

// rewritten tells whether a file has the name or the heading of a part or
// chapter of the whole, so that it is that one with other words.
func (w whole) rewritten(files []read, elsewhere map[int]bool, head Section) bool {
	kind, n := lineKind(cleanDashes(head.Title))
	same := func(name string) bool {
		k, m := lineKind(cleanDashes(name))
		return k == kind && n > 0 && m == n || plain(cleanName(name)) == plain(cleanName(head.Title))
	}
	for i, r := range files {
		if i == w.at || elsewhere[i] {
			continue
		}
		if home, _ := bookFolder(r.f.Folder); home != w.home(files) {
			continue
		}
		if same(baseName(r.f.Name)) || slices.ContainsFunc(r.sections, func(s Section) bool { return s.Kind == head.Kind && same(s.Title) }) {
			return true
		}
	}
	return false
}

// home is the folder the parts are in.
func (w whole) home(files []read) string {
	home, _ := bookFolder(files[w.parts[0]].f.Folder)
	return home
}

// takeWholes puts the parts of each whole together, with what only the
// whole has a chapter of, and leaves the rest of the whole out. It gives
// the files left to lay out, and by its id the book of each of them that is
// a part of one.
func takeWholes(files []read) (rest []read, parts map[string]book, out []Span) {
	parts = map[string]book{}
	wholes := findWholes(files)
	if len(wholes) == 0 {
		return files, parts, nil
	}
	gone := map[int]bool{}
	before := map[int][]read{} // by the place of a file, what goes before it
	after := map[int][]read{}
	moved := map[int]int{} // a file, and the one now in its place
	for _, w := range wholes {
		gone[w.at] = true
	}
	for n, w := range wholes {
		r := files[w.at]
		home := w.home(files)
		books := slices.ContainsFunc(w.parts, func(i int) bool {
			at, _ := bookFolder(files[i].f.Folder)
			return at != home || strings.HasPrefix(strings.ToLower(baseName(files[i].f.Name)), "book")
		})
		kept, order, called := map[int][]Section{}, []int(nil), map[int]string(nil)
		// of two drafts of the whole, the longer is the one that is asked for
		// what is missing; and several books in one file are only left out
		if n == len(wholes)-1 || !slices.ContainsFunc(wholes[n+1:], func(o whole) bool {
			return slices.ContainsFunc(o.parts, func(i int) bool { return slices.Contains(w.parts, i) })
		}) {
			if !books {
				kept, order, called = w.split(files, elsewhere(wholes, w))
			}
		}
		of := book{id: r.f.ID, title: bookTitle(r.f, r.sections)}
		if !books {
			// another draft of it has made it a book already
			for _, i := range w.parts {
				if was, ok := parts[files[i].f.ID]; ok {
					of.id = was.id
				}
			}
			for _, i := range w.parts {
				parts[files[i].f.ID] = of
			}
		}
		if order != nil && slices.ContainsFunc(w.parts, func(i int) bool { return !numbered(files[i].f) }) {
			places := slices.Clone(w.parts)
			for k, i := range order {
				moved[places[k]] = i
			}
		}
		for i, title := range called {
			files[i].part = title
		}
		first := w.parts[0]
		if order != nil {
			if to, ok := moved[first]; ok {
				first = to
			}
		}
		took := map[int]bool{}
		for i, secs := range kept {
			next := i
			if i < 0 {
				next = first
			}
			f := r.f
			f.Folder = files[next].f.Folder
			if secs[0].Kind == manuscript.KindPart {
				f.Folder = home
			}
			for _, s := range secs {
				took[s.From] = true
			}
			if i < 0 {
				before[next] = append(before[next], read{f: f, sections: secs, kept: true, of: of})
			} else {
				after[next] = append(after[next], read{f: f, sections: secs, kept: true, of: of})
			}
		}
		out = append(out, leftOf(r, took, w, files, gone)...)
	}
	for i := range files {
		if to, ok := moved[i]; ok {
			i = to
		}
		if gone[i] {
			continue
		}
		rest = append(rest, before[i]...)
		rest = append(rest, files[i])
		rest = append(rest, after[i]...)
	}
	return rest, parts, out
}

// leftOf is what of a whole is left out: all but the sections taken, each
// stretch with what only it has.
func leftOf(r read, took map[int]bool, w whole, files []read, gone map[int]bool) []Span {
	var others []File
	for i, o := range files {
		if home, _ := bookFolder(o.f.Folder); !gone[i] && (home == w.home(files) || slices.Contains(w.parts, i)) {
			others = append(others, o.f)
		}
	}
	var out []Span
	add := func(from, to int) {
		if from < to && (Words(r.f.Blocks[from:to]) > 0 || more(r.f.Blocks[from:to])) {
			out = append(out, Span{File: r.f.ID, From: from, To: to, Words: Words(r.f.Blocks[from:to]), Why: WhyWhole, Say: onlyIn(r, from, to, others)})
		}
	}
	at := 0
	for _, s := range r.sections {
		if took[s.From] {
			add(at, s.From)
			at = s.To
		}
	}
	add(at, len(r.f.Blocks))
	return out
}

// onlyIn says what paragraphs from up to to of a file have that none of
// others has: how many words, and in which chapters.
func onlyIn(r read, from, to int, others []File) string {
	held, lines := map[uint64]struct{}{}, map[string]bool{}
	for _, o := range others {
		for _, n := range o.Blocks {
			t := plain(Text(n))
			lines[t] = true
			for h := range runsIn(t, 1) {
				held[h] = struct{}{}
			}
		}
	}
	words := 0
	var where []string
	for i := from; i < to; i++ {
		t := plain(Text(r.f.Blocks[i]))
		mine := runsIn(t, 1)
		if len(mine) == 0 || lines[t] || common(mine, held)*2 >= len(mine) {
			continue
		}
		words += text.CountWords(t)
		chapter := ""
		for _, s := range r.sections {
			if s.From <= i && s.Kind != manuscript.KindScene {
				chapter = s.Title
			}
		}
		if chapter != "" && !slices.Contains(where, chapter) {
			where = append(where, chapter)
		}
	}
	if words == 0 {
		return "all it says is in the parts"
	}
	say := fmt.Sprintf("%d words are in none of the parts", words)
	if words == 1 {
		say = "one word is in none of the parts"
	}
	if len(where) > 0 {
		last := fmt.Sprintf("%d more", len(where)-maxOnly)
		if len(where) <= maxOnly {
			last = "“" + where[len(where)-1] + "”"
			where = where[:len(where)-1]
		}
		say += ", in "
		if named := where[:min(len(where), maxOnly)]; len(named) > 0 {
			say += "“" + strings.Join(named, "”, “") + "” and "
		}
		say += last
	}
	return say
}

// saidIn tells whether a stretch of a file is, for the most part, in others.
func saidIn(f File, from, to int, others []File) bool {
	held := map[uint64]struct{}{}
	for _, o := range others {
		for h := range runsIn(textOf(o, 0, len(o.Blocks)), 1) {
			held[h] = struct{}{}
		}
	}
	mine := runsIn(textOf(f, from, to), 1)
	return len(mine) > 0 && float64(common(mine, held)) >= wholeFrom*float64(len(mine))
}

func textOf(f File, from, to int) string {
	return bodyOf(File{Blocks: f.Blocks[from:to]})
}
