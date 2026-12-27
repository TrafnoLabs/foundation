package layout

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// Plan is how someone who read an import's files, such as its helper (forge
// 81a-5), says they make books: files by id and places by paragraph number,
// never text. Arrange turns it into a Layout, so whoever writes one can
// neither lose a paragraph nor change a word.
type Plan struct {
	Books     []PlanBook `json:"books"`
	Out       []PlanOut  `json:"out"`
	Questions []Question `json:"questions"`
	Say       string     `json:"say"`
}

// PlanBook is one book: its files in reading order.
type PlanBook struct {
	Title string     `json:"title"`
	Why   string     `json:"why"`
	Story int        `json:"story"`
	Files []PlanFile `json:"files"`
}

// PlanFile is one file's place in a book.
type PlanFile struct {
	File string `json:"file"`
	// As is AsRead, for the chapters and scenes the rules found in it, or
	// what the whole file is: part, chapter, scene or matter. Breaks win.
	As    string `json:"as"`
	Title string `json:"title"`
	// Under are the parts and chapters that begin before it and have no
	// text of their own, such as a folder called Part Two
	Under []PlanHead `json:"under"`
	// Breaks are where its sections begin, when the rules cut it wrongly
	Breaks []PlanBreak `json:"breaks"`
}

// PlanHead is a part or chapter without text.
type PlanHead struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
}

// PlanBreak is a section that begins at paragraph At of its file and ends
// where the next begins. Kind out leaves it out of the book.
type PlanBreak struct {
	At    int    `json:"at"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
}

// PlanOut is a file that is in no book.
type PlanOut struct {
	File  string `json:"file"`
	Why   string `json:"why"` // notes, older, whole, same, empty or other
	Say   string `json:"say"`
	Holds string `json:"holds"`
}

// AsRead keeps a file's sections as the rules cut it.
const AsRead = "read"

// BreakOut is the kind of a break that begins what is left out.
const BreakOut = "out"

// Limits of what a plan says beside its files.
const (
	maxQuestions = 3
	maxSay       = 1200 // characters of what it did
	maxWhy       = 300  // of a reason
	maxProblems  = 20   // told at once
)

var (
	kinds    = []string{manuscript.KindPart, manuscript.KindChapter, manuscript.KindScene, manuscript.KindMatter}
	outWhys  = []string{WhyNotes, WhyOlder, WhyWhole, WhySame, WhyEmpty, WhyOther}
	notesOf  = []string{"characters", "places", "timeline", "outline", "other"}
	headKind = []string{manuscript.KindPart, manuscript.KindChapter}
)

// NoFiles answers a call about an import that is not there: one line, rather
// than every file of the plan named as unknown.
const NoFiles = "there is no such import: give its id exactly as you were told it"

// Arrange makes the layout a plan describes, or says everything wrong with
// it in words its writer can act on. Every paragraph of every file has one
// place in what it gives.
func Arrange(files []File, p Plan) (Layout, []string) {
	l := Layout{Books: []Book{}, Out: []Span{}, Rules: []Found{}, Say: clip(p.Say, maxSay)}
	if len(files) == 0 {
		return l, []string{NoFiles}
	}
	byID := map[string]File{}
	for _, f := range files {
		byID[f.ID] = f
	}
	var bad []string
	wrong := func(format string, args ...any) { bad = append(bad, fmt.Sprintf(format, args...)) }
	placed := map[string]string{}
	// place notes where a file goes, once
	place := func(id, where string) (File, bool) {
		f, ok := byID[id]
		if !ok {
			wrong("%s names %q, which is no file of this import", where, id)
			return f, false
		}
		if was, twice := placed[id]; twice {
			wrong("%s (%s) is placed twice, in %s and in %s", id, pathOf(f), was, where)
			return f, false
		}
		placed[id] = where
		return f, true
	}

	for bi, pb := range p.Books {
		b := Book{Title: clip(pb.Title, maxWhy), Why: clip(pb.Why, maxWhy), Story: max(0, pb.Story)}
		if b.Title == "" {
			b.Title = untitled
		}
		for fi, pf := range pb.Files {
			where := fmt.Sprintf("books.%d.files.%d", bi, fi)
			f, ok := place(pf.File, where)
			if !ok {
				continue
			}
			for _, h := range pf.Under {
				if !slices.Contains(headKind, h.Kind) || strings.TrimSpace(h.Title) == "" {
					wrong("%s: what a file is under is a part or a chapter with a title, not %q called %q", where, h.Kind, h.Title)
					continue
				}
				b.Sections = append(b.Sections, Section{Kind: h.Kind, Title: clip(h.Title, maxWhy), File: f.ID})
			}
			secs, out, found, problem := pf.sections(f)
			if problem != "" {
				wrong("%s: %s", where, problem)
				continue
			}
			b.Sections, l.Out, l.Rules = append(b.Sections, secs...), append(l.Out, out...), append(l.Rules, found)
		}
		if len(pb.Files) == 0 {
			wrong("books.%d (%q) has no file: leave the book out", bi, b.Title)
		}
		l.Books = append(l.Books, b)
	}
	for i, o := range p.Out {
		f, ok := place(o.File, fmt.Sprintf("out.%d", i))
		if !ok {
			continue
		}
		if !slices.Contains(outWhys, o.Why) {
			wrong("out.%d: why is one of %s, not %q", i, strings.Join(outWhys, ", "), o.Why)
		}
		s := Span{File: f.ID, To: len(f.Blocks), Words: Words(f.Blocks), Why: o.Why, Say: clip(o.Say, maxWhy)}
		if o.Why == WhyNotes {
			if s.Holds = o.Holds; !slices.Contains(notesOf, s.Holds) {
				s.Holds = "other"
			}
		}
		l.Out = append(l.Out, s)
	}
	for _, f := range files {
		if _, ok := placed[f.ID]; ok {
			continue
		}
		if Words(f.Blocks) == 0 && !more(f.Blocks) {
			// nothing to lose: no reason to ask again
			l.Out = append(l.Out, Span{File: f.ID, To: len(f.Blocks), Why: WhyEmpty})
			continue
		}
		wrong("%s (%s) is placed nowhere: put it in a book, or in out with why", f.ID, pathOf(f))
	}
	// what of a whole its parts do not say is counted, never taken from
	// whoever planned
	for i, o := range l.Out {
		var others []File
		for _, f := range files {
			if f.ID != o.File && strings.HasPrefix(placed[f.ID], "books.") {
				others = append(others, f)
			}
		}
		f, inBook := byID[o.File], strings.HasPrefix(placed[o.File], "books.")
		if o.Why == WhyWhole || inBook && saidIn(f, o.From, o.To, others) {
			secs, _ := cut(f)
			l.Out[i].Why, l.Out[i].Say = WhyWhole, onlyIn(read{f: f, sections: secs}, o.From, o.To, others)
		}
	}
	if len(p.Books) == 0 {
		wrong("there is no book in it")
	}
	for _, q := range p.Questions {
		q = Question{Ask: clip(q.Ask, maxWhy), Options: slices.Clone(q.Options), Pick: clip(q.Pick, maxWhy)}
		q.Options = slices.DeleteFunc(q.Options, func(o string) bool { return strings.TrimSpace(o) == "" })
		for i := range q.Options {
			q.Options[i] = clip(q.Options[i], maxWhy)
		}
		if q.Ask == "" || len(q.Options) < 2 {
			wrong("a question needs what to ask and at least two answers to choose from")
			continue
		}
		if len(l.Questions) < maxQuestions {
			l.Questions = append(l.Questions, q)
		}
	}
	if len(bad) == 0 {
		Fill(&l, files)
		bad = Check(l, files) // it holds by the way it is made; this proves it
	}
	if n := len(bad); n > maxProblems {
		bad = append(bad[:maxProblems], fmt.Sprintf("and %d more", n-maxProblems))
	}
	return l, bad
}

// sections are a file's as its plan has them, with what of it is left out.
func (p PlanFile) sections(f File) ([]Section, []Span, Found, string) {
	secs, found := cut(f)
	if len(p.Breaks) > 0 {
		out, spans, problem := p.broken(f)
		return out, spans, Found{File: f.ID, Chapters: ByHelper, Scenes: ByHelper}, problem
	}
	switch {
	case p.As == "" || p.As == AsRead:
		if len(secs) == 1 && p.Title != "" {
			secs[0] = titled(f, secs[0], p.Title)
		}
		return secs, nil, found, ""
	case !slices.Contains(kinds, p.As):
		return nil, nil, found, fmt.Sprintf("as is %s, %s or empty with breaks, not %q", AsRead, strings.Join(kinds, ", "), p.As)
	}
	s := Section{Kind: p.As, File: f.ID, To: len(f.Blocks), Title: cleanName(f.Name)}
	if len(secs) > 0 && secs[0].From == 0 && secs[0].Head > 0 {
		s.Title, s.Head = secs[0].Title, secs[0].Head
	}
	if p.Title != "" {
		s = titled(f, s, p.Title)
	}
	return []Section{s}, nil, Found{File: f.ID, Chapters: ByNothing, Scenes: ByNothing}, ""
}

// titled gives a section a title. A heading its new title does not say
// stays in the text, as when an author types another.
func titled(f File, s Section, title string) Section {
	s.Title = clip(title, maxWhy)
	s.Head = headAt(f, s.From, s.To, s.Title)
	return s
}

// broken cuts a file at a plan's breaks.
func (p PlanFile) broken(f File) ([]Section, []Span, string) {
	at := slices.Clone(p.Breaks)
	slices.SortStableFunc(at, func(a, b PlanBreak) int { return a.At - b.At })
	if first := at[0].At; first > 0 && first <= len(f.Blocks) && (Words(f.Blocks[:first]) > 0 || more(f.Blocks[:first])) {
		return nil, nil, fmt.Sprintf("paragraphs 0 to %d come before its first break: begin a section, or an out, at 0", first-1)
	}
	var secs []Section
	var out []Span
	for i, b := range at {
		to := len(f.Blocks)
		if i+1 < len(at) {
			to = at[i+1].At
		}
		switch {
		case b.At < 0 || b.At >= len(f.Blocks):
			return nil, nil, fmt.Sprintf("there is no paragraph %d: it has %d, from 0", b.At, len(f.Blocks))
		case b.At == to:
			return nil, nil, fmt.Sprintf("two breaks are at paragraph %d", b.At)
		case b.Kind == BreakOut:
			out = append(out, Span{File: f.ID, From: b.At, To: to, Why: WhyOther, Say: clip(b.Title, maxWhy)})
			continue
		case !slices.Contains(kinds, b.Kind):
			return nil, nil, fmt.Sprintf("a break begins a %s or an out, not %q", strings.Join(kinds, ", "), b.Kind)
		}
		s := Section{Kind: b.Kind, File: f.ID, From: b.At, To: to}
		s.Title = clip(b.Title, maxWhy)
		if s.Title == "" {
			s.Title = headingAt(f, b.At, to)
		}
		s.Head = headAt(f, s.From, s.To, s.Title)
		if s.Title == "" {
			s.Title = strings.TrimRight(startOf(Blocks(s, f)), " .,;:")
		}
		if s.Title == "" {
			s.Title = untitled
		}
		secs = append(secs, s)
	}
	if len(secs) == 0 {
		return nil, nil, "every part of it is left out: put the file in out instead"
	}
	return secs, out, ""
}

// headAt counts the paragraphs at the start of a section that only say its
// title or are the mark that began it.
func headAt(f File, from, to int, title string) int {
	head := 0
	for i := from; i < to && i < from+4; i++ {
		n := f.Blocks[i]
		t := Text(n)
		switch {
		case blank(n):
			continue
		case holdsMore(n):
			return head
		case n.Type == "horizontalRule" && head == 0, isMark(t) && head == 0:
		case t != "" && (n.Type == "heading" || n.Type == "paragraph") && len([]rune(t)) <= maxLine && strings.Contains(plain(title), plain(t)):
		default:
			return head
		}
		head = i - from + 1
	}
	return head
}

// headingAt is the heading a section begins with, or "".
func headingAt(f File, from, to int) string {
	for _, n := range f.Blocks[from:to] {
		if blank(n) {
			continue
		}
		t := Text(n)
		if n.Type == "heading" && !isMark(t) {
			return t
		}
		if k, _ := lineKind(t); n.Type == "paragraph" && k != "" {
			return t
		}
		return ""
	}
	return ""
}

func pathOf(f File) string {
	if f.Folder == "" {
		return f.Name
	}
	return f.Folder + "/" + f.Name
}

// clip is text on one line, at most n characters long.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}

// Passage is some of a file's paragraphs as text, each with its number, so
// a helper can read before it says where a chapter begins: at most limit
// characters, with the paragraph after the last one given.
func Passage(f File, from, to, limit int) (string, int) {
	from = min(max(0, from), len(f.Blocks))
	if to <= from || to > len(f.Blocks) {
		to = len(f.Blocks)
	}
	var b strings.Builder
	for i := from; i < to; i++ {
		line := fmt.Sprintf("[%d] %s%s\n", i, mark(f.Blocks[i]), Text(f.Blocks[i]))
		if b.Len() > 0 && b.Len()+len(line) > limit {
			return b.String(), i
		}
		if r := []rune(line); len(r) > limit {
			line = string(r[:limit]) + "…\n"
		}
		b.WriteString(line)
	}
	return b.String(), to
}

// mark says what a paragraph is when it is not only one.
func mark(n prosemirror.Node) string {
	switch n.Type {
	case "heading":
		return fmt.Sprintf("(heading %d) ", level(n))
	case "pageBreak":
		return "(page break)"
	case "horizontalRule":
		return "(a line across)"
	case "image":
		return "(picture)"
	}
	return ""
}
