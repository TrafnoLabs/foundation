package layout

import (
	"strings"

	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// start is where a section begins in a file.
type start struct {
	at, head int
	kind     string
	title    string
}

// cut finds the parts, chapters and scenes of one file: what is before the
// first of them comes back in the first section or as front matter.
func cut(f File) ([]Section, Found) {
	found := Found{File: f.ID, Chapters: ByNothing, Scenes: ByNothing}
	texts := make([]string, len(f.Blocks))
	for i, n := range f.Blocks {
		if n.Type == "paragraph" || n.Type == "heading" {
			texts[i] = Text(n)
		}
	}

	starts, bookTitle := byHeadings(f, texts)
	if countOf(starts, manuscript.KindChapter) > 0 {
		found.Chapters = ByHeadings
	} else if s := byWords(texts); countOf(s, manuscript.KindChapter) > 0 {
		starts, found.Chapters = s, ByWords
	} else if s := byNumbers(texts, 0, len(texts), manuscript.KindChapter); len(s) > 1 {
		starts, found.Chapters = s, ByNumbers
	} else if s := byPages(f, texts); len(s) > 2 {
		starts, found.Chapters = s, ByPages
	}
	starts = withSubtitles(f, texts, starts)

	// scenes, in each chapter alone
	if countOf(starts, manuscript.KindScene) > 0 {
		found.Scenes = found.Chapters
	} else {
		starts, found.Scenes = scenes(f, texts, starts)
	}

	var out []Section
	add := func(s start, to int) {
		// a heading with a footnote or a tracked change stays in the text too,
		// since a title cannot hold it
		if more(f.Blocks[s.at : s.at+s.head]) {
			s.head = 0
		}
		sec := Section{Kind: s.kind, Title: s.title, File: f.ID, From: s.at, To: to, Head: s.head}
		b := Blocks(sec, f)
		sec.Words, sec.Start = Words(b), startOf(b)
		if sec.Title == "" {
			sec.Title = strings.TrimRight(sec.Start, " .,;:")
		}
		if sec.Title == "" {
			sec.Title = untitled
		}
		out = append(out, sec)
	}
	if len(starts) == 0 {
		if Words(f.Blocks) > 0 || more(f.Blocks) {
			add(start{kind: manuscript.KindChapter, title: titleOf(f)}, len(f.Blocks))
		}
		return out, found
	}
	if first := starts[0].at; first > 0 {
		before := f.Blocks[:first]
		switch w := Words(before); {
		case w == 0 && !more(before):
			// empty lines: nobody misses them
		case starts[0].kind == manuscript.KindScene && len(starts) > 0 && countOf(starts, manuscript.KindChapter) == 0:
			add(start{kind: manuscript.KindScene}, first)
		case w > frontWords:
			add(start{kind: manuscript.KindChapter, title: "Opening"}, first)
		default:
			s := start{kind: manuscript.KindMatter, title: "Front matter"}
			if bookTitle >= 0 {
				s.title = "Title page"
			}
			add(s, first)
		}
	}
	for i, s := range starts {
		to := len(f.Blocks)
		if i+1 < len(starts) {
			to = starts[i+1].at
		}
		add(s, to)
	}
	return out, found
}

func more(b []prosemirror.Node) bool {
	for _, n := range b {
		if holdsMore(n) || n.Type == "image" {
			return true
		}
	}
	return false
}

func countOf(s []start, kind string) int {
	n := 0
	for _, x := range s {
		if x.kind == kind {
			n++
		}
	}
	return n
}

// byHeadings reads a file's headings. A word such as Chapter or Part says
// what its level is; else the lowest levels are chapters and scenes. One
// heading alone at the top, over others, is the book's own title, whose
// place comes back (-1 for none).
func byHeadings(f File, texts []string) ([]start, int) {
	counts := map[int]int{}
	var order []int
	for i, n := range f.Blocks {
		if n.Type == "heading" && texts[i] != "" && !isMark(texts[i]) {
			lv := level(n)
			if counts[lv] == 0 {
				order = append(order, lv)
			}
			counts[lv]++
		}
	}
	if len(counts) == 0 {
		return nil, -1
	}
	// each level's kind, by what its headings say
	said := map[int]string{}
	for i, n := range f.Blocks {
		if n.Type == "heading" {
			if k, _ := lineKind(texts[i]); k != "" && k != manuscript.KindMatter && said[level(n)] == "" {
				said[level(n)] = k
			} else if said[level(n)] == "" && lineNumber(texts[i]) > 0 {
				said[level(n)] = manuscript.KindChapter
			}
		}
	}
	title := -1
	top := order[0]
	for _, lv := range order {
		top = min(top, lv)
	}
	if counts[top] == 1 && len(counts) > 1 && said[top] == "" {
		for i, n := range f.Blocks {
			if n.Type == "heading" && level(n) == top && texts[i] != "" {
				title = i
				break
			}
		}
		if title == firstText(texts) {
			delete(counts, top)
		} else {
			title = -1
		}
	}
	var levels []int
	for lv := 1; lv <= 6; lv++ {
		if counts[lv] > 0 {
			levels = append(levels, lv)
		}
	}
	chapter := 0
	for _, lv := range levels {
		if said[lv] == manuscript.KindChapter {
			chapter = lv
			break
		}
	}
	if chapter == 0 {
		switch {
		case said[levels[0]] == manuscript.KindPart && len(levels) > 1, len(levels) > 2:
			chapter = levels[1]
		default:
			chapter = levels[0]
		}
	}
	var out []start
	for i, n := range f.Blocks {
		if n.Type != "heading" || texts[i] == "" || isMark(texts[i]) || i == title || counts[level(n)] == 0 {
			continue
		}
		lv := level(n)
		k, _ := lineKind(texts[i])
		switch {
		case k != "":
		case lv < chapter:
			k = manuscript.KindPart
		case lv == chapter:
			k = manuscript.KindChapter
		default:
			k = manuscript.KindScene
		}
		out = append(out, start{at: i, head: 1, kind: k, title: texts[i]})
	}
	return out, title
}

func level(n prosemirror.Node) int {
	switch v := n.Attrs["level"].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return 1
}

func firstText(texts []string) int {
	for i, t := range texts {
		if t != "" {
			return i
		}
	}
	return -1
}

// byWords reads lines such as "Chapter Twelve" and "Part One: The Coast".
func byWords(texts []string) []start {
	var out []start
	for i, t := range texts {
		if k, _ := lineKind(t); k != "" {
			out = append(out, start{at: i, head: 1, kind: k, title: t})
		}
	}
	return out
}

// byNumbers reads numbers alone on their lines, when they count up from
// one, so a year or a page number in the text is not taken for a chapter.
func byNumbers(texts []string, from, to int, kind string) []start {
	var out []start
	next := 1
	for i := from; i < to; i++ {
		if texts[i] != "" && lineNumber(texts[i]) == next {
			out = append(out, start{at: i, head: 1, kind: kind, title: texts[i]})
			next++
		}
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// byPages takes a page break as a new chapter, for a file that marks them
// no other way.
func byPages(f File, texts []string) []start {
	var out []start
	begin := true
	for i, n := range f.Blocks {
		if n.Type == "pageBreak" {
			begin = true
		} else if begin && !blank(n) {
			out = append(out, start{at: i, kind: manuscript.KindChapter})
			begin = false
		}
	}
	return out
}

// withSubtitles takes the title on the line after "Chapter Twelve" into the
// heading, when it looks like one: another heading, or a short centred line.
func withSubtitles(f File, texts []string, starts []start) []start {
	at := map[int]bool{}
	for _, s := range starts {
		at[s.at] = true
	}
	drop := map[int]bool{}
	for k := range starts {
		s := &starts[k]
		if s.head == 0 || s.kind == manuscript.KindScene {
			continue
		}
		if !bare(s.title) {
			continue
		}
		i := s.at + 1
		for i < len(texts) && blank(f.Blocks[i]) && f.Blocks[i].Type != "pageBreak" {
			i++
		}
		if i >= len(texts) || texts[i] == "" || len([]rune(texts[i])) > maxLine || isMark(texts[i]) || holdsMore(f.Blocks[i]) {
			continue
		}
		if k2, _ := lineKind(texts[i]); k2 != "" || lineNumber(texts[i]) > 0 {
			continue
		}
		n := f.Blocks[i]
		centred := n.Attrs["textAlign"] == "center" && !strings.HasSuffix(texts[i], ".")
		// a heading of a scene's or chapter's own is not a subtitle unless
		// the chapter has no text before it and the next chapter does so too
		if n.Type == "heading" && (!at[i] || level(n) == level(f.Blocks[s.at]) || level(n) == level(f.Blocks[s.at])+1 && follows(f, texts, starts)) || centred && n.Type != "heading" {
			s.head = i - s.at + 1
			s.title += ": " + texts[i]
			if at[i] {
				drop[i] = true
			}
		}
	}
	out := starts[:0]
	for _, s := range starts {
		if !drop[s.at] {
			out = append(out, s)
		}
	}
	return out
}

// bare tells whether a heading is only its number ("Chapter Twelve", "12").
func bare(t string) bool {
	if lineNumber(t) > 0 {
		return true
	}
	for _, re := range []interface{ FindStringSubmatch(string) []string }{chapterLine, partLine} {
		if m := re.FindStringSubmatch(t); m != nil {
			return strings.TrimSpace(strings.Join(m[len(m)-2:], "")) == ""
		}
	}
	return false
}

// follows tells whether every numbered chapter is followed at once by a
// heading one level down, so those are the chapters' titles, not scenes.
func follows(f File, texts []string, starts []start) bool {
	n := 0
	for _, s := range starts {
		if s.kind != manuscript.KindChapter || !bare(texts[s.at]) || f.Blocks[s.at].Type != "heading" {
			continue
		}
		i := s.at + 1
		for i < len(texts) && blank(f.Blocks[i]) {
			i++
		}
		if i >= len(texts) || f.Blocks[i].Type != "heading" || level(f.Blocks[i]) != level(f.Blocks[s.at])+1 {
			return false
		}
		n++
	}
	return n > 1
}

// scenes adds the scenes inside each chapter: by marks such as * * *, by a
// number alone, else by a gap wider than the file's own between
// paragraphs. A chapter with none keeps its text itself.
func scenes(f File, texts []string, starts []start) ([]start, string) {
	rule := ByNothing
	whole := len(starts) == 0
	if whole {
		starts = []start{{at: 0, kind: ""}}
	}
	marks := func(from, to int) []start {
		var out []start
		for i := from; i < to; i++ {
			if f.Blocks[i].Type == "horizontalRule" || isMark(texts[i]) {
				out = append(out, start{at: i, head: 1, kind: manuscript.KindScene})
			}
		}
		return out
	}
	numbers := func(from, to int) []start { return byNumbers(texts, from, to, manuscript.KindScene) }
	usual := usualGap(f)
	gaps := func(from, to int) []start {
		var out []start
		run := 0
		for i := from; i < to; i++ {
			switch {
			case f.Blocks[i].Type == "pageBreak":
			case blank(f.Blocks[i]):
				run++
			default:
				if run > usual && i > from && Words(f.Blocks[from:i]) > 0 {
					out = append(out, start{at: i, kind: manuscript.KindScene})
				}
				run = 0
			}
		}
		return out
	}
	for _, try := range []struct {
		name string
		find func(from, to int) []start
	}{{ByMarks, marks}, {ByNumbers, numbers}, {ByGaps, gaps}} {
		var out []start
		n := 0
		for i, s := range starts {
			to := len(f.Blocks)
			if i+1 < len(starts) {
				to = starts[i+1].at
			}
			if s.kind != "" {
				out = append(out, s)
			}
			if s.kind == manuscript.KindPart || s.kind == manuscript.KindMatter {
				continue
			}
			from := s.at + s.head
			in := within(f, try.find(from, to), from, to)
			if len(in) == 0 {
				continue
			}
			n += len(in)
			// what the chapter opens with is its first scene
			if before := f.Blocks[from:in[0].at]; Words(before) > 0 || more(before) {
				out = append(out, start{at: from, kind: manuscript.KindScene})
			}
			out = append(out, in...)
		}
		if n > 0 {
			return out, try.name
		}
	}
	if whole {
		return nil, rule
	}
	return starts, rule
}

// within drops the marks that begin nothing: those before any text or
// after all of it, such as the ### a manuscript ends with, and joins two
// in a row.
func within(f File, in []start, from, to int) []start {
	var out []start
	for k, s := range in {
		end := to
		if k+1 < len(in) {
			end = in[k+1].at
		}
		body := f.Blocks[s.at+s.head : end]
		if Words(body) == 0 && !more(body) {
			continue
		}
		out = append(out, s)
	}
	if len(out) == 1 {
		if before := f.Blocks[from:out[0].at]; Words(before) == 0 && !more(before) && out[0].title == "" {
			return nil // one mark over the whole chapter is an ornament
		}
	}
	return out
}

// usualGap is how many empty lines the file keeps between two paragraphs
// of one scene: 1 where most have one, else 0.
func usualGap(f File) int {
	pairs, gapped, run := 0, 0, 0
	seen := false
	for _, n := range f.Blocks {
		if blank(n) {
			run++
			continue
		}
		if seen {
			pairs++
			if run > 0 {
				gapped++
			}
		}
		seen, run = true, 0
	}
	if pairs > 0 && gapped*10 >= pairs*3 {
		return 1
	}
	return 0
}
