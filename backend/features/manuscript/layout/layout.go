// Package layout works out how written files become books (forge 81a-3):
// which file is a book, a chapter or a scene, and where the chapters and
// scenes of one file begin. It works by rules alone, no model, and gives a
// Layout, which is data: positions in the files, never their text. So
// whoever changes a layout (the author in the preview, an agent) can put a
// break in the wrong place but cannot change a word, and Check refuses a
// layout that leaves a paragraph out or uses one twice.
package layout

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/text"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// File is one file of an import, read.
type File struct {
	ID     string // names it in the layout
	Name   string // as it was called, with its extension
	Folder string // the folders it was in, "Book One/Part 2"; "" for none
	Title  string // the document's own title, when it has one
	// Modified is when it last changed, RFC 3339; "" when nothing says
	Modified string
	Blocks   []prosemirror.Node
}

// Layout is what an import would make.
type Layout struct {
	Books []Book  `json:"books"`
	Out   []Span  `json:"out"`   // what is left out, and why
	Rules []Found `json:"rules"` // how each file was cut
	// Unsure is what the rules could not settle, in plain words
	Unsure []string `json:"unsure,omitempty"`
	// Questions are what the import helper leaves to the author (forge
	// 81a-5), and Say what it did, in its words
	Questions []Question `json:"questions,omitempty"`
	Say       string     `json:"say,omitempty"`
}

// Question is something only the author knows, with the answers there are
// and the one the layout already follows.
type Question struct {
	Ask     string   `json:"ask"`
	Options []string `json:"options"`
	Pick    string   `json:"pick"`
}

// Book is one book: its sections in reading order. What holds a section
// follows from its kind: a scene is in the chapter before it, a chapter
// in the part before it.
type Book struct {
	Title    string    `json:"title"`
	Sections []Section `json:"sections"`
	// Why says what makes these files this book, when a helper laid it out
	Why string `json:"why,omitempty"`
	// Story is when it happens in its series' story, 1 first: a prequel's
	// is lower than that of the book written before it. 0 says nothing
	Story int `json:"story,omitempty"`
}

// Section is a part, chapter, scene or matter: the blocks From up to (not
// including) To of a file. The first Head of them are its heading or the
// mark that began it, which become its title and are not repeated in it.
type Section struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	File  string `json:"file"`
	From  int    `json:"from"`
	To    int    `json:"to"`
	Head  int    `json:"head"`
	Words int    `json:"words"`
	Start string `json:"start"` // its first words, to know it by
}

// Span is part of a file.
type Span struct {
	File  string `json:"file"`
	From  int    `json:"from"`
	To    int    `json:"to"`
	Words int    `json:"words"`
	Why   string `json:"why"`
	// Say is why in the helper's words, or what only a whole book beside its
	// parts has, and Holds what notes are about
	// (characters, places, timeline, outline or other), for the story bible
	Say   string `json:"say,omitempty"`
	Holds string `json:"holds,omitempty"`
}

// The rules a file's chapters and scenes may be found by.
const (
	ByHeadings  = "headings"
	ByWords     = "words"    // lines such as "Chapter Twelve"
	ByNumbers   = "numbers"  // a number alone on a line
	ByPages     = "pages"    // page breaks
	ByMarks     = "marks"    // * * * or # between scenes
	ByGaps      = "gaps"     // a wider gap between scenes
	ByNothing   = "none"     // nothing marks them
	ByHelper    = "helper"   // the import helper read where they begin
	WhyNotes    = "notes"    // a file whose name says it is notes
	WhySame     = "same"     // the same text as another file
	WhyEmpty    = "empty"    // nothing written in it
	WhyOlder    = "older"    // an older draft of what is in a book
	WhyWhole    = "whole"    // all of a book whose parts are here too, which were taken (forge 81a-6)
	WhyOther    = "other"    // no part of a book, as the helper says in Say
	maxLine     = 90         // a heading that is only a line of text is no longer
	frontWords  = 400        // more than this before the first chapter is story, not front matter
	startLetter = 60         // of a section's first words
	untitled    = "Untitled" // a book nothing names
)

// Found is how one file was cut.
type Found struct {
	File     string `json:"file"`
	Chapters string `json:"chapters"`
	Scenes   string `json:"scenes"`
}

// Text is a block's text.
func Text(n prosemirror.Node) string {
	return strings.Join(strings.Fields(prosemirror.PlainText(prosemirror.Node{Type: "doc", Content: []prosemirror.Node{n}})), " ")
}

// Words counts what is written in blocks.
func Words(blocks []prosemirror.Node) int {
	n := 0
	for _, b := range blocks {
		n += text.CountWords(Text(b))
	}
	return n
}

// blank tells whether a block holds nothing a reader would miss: an empty
// paragraph or a page break.
func blank(n prosemirror.Node) bool {
	return n.Type == "pageBreak" || (n.Type == "paragraph" || n.Type == "heading") && len(n.Content) == 0 ||
		n.Type == "paragraph" && Text(n) == "" && !holdsMore(n)
}

// holdsMore tells whether a block holds something its text does not say,
// such as a picture, a footnote or a tracked change.
func holdsMore(n prosemirror.Node) bool {
	for _, c := range n.Content {
		if c.Type != "text" && c.Type != "hardBreak" || holdsMore(c) ||
			slices.ContainsFunc(c.Marks, func(m prosemirror.Mark) bool { return m.Type == "insertion" || m.Type == "deletion" }) {
			return true
		}
	}
	return false
}

// Check gives what is wrong with a layout of files: a file it does not
// know, a paragraph used twice or not at all, a heading that holds more
// than its title. An empty list means every word has one place.
func Check(l Layout, files []File) []string {
	var out []string
	byID := map[string]File{}
	used := map[string][]int{}
	for _, f := range files {
		byID[f.ID] = f
		used[f.ID] = make([]int, len(f.Blocks))
	}
	take := func(what, file string, from, to int) bool {
		f, ok := byID[file]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("%s names a file that is not in the import: %q", what, file))
		case from < 0 || to > len(f.Blocks) || from > to:
			out = append(out, fmt.Sprintf("%s takes paragraphs %d to %d of %q, which has %d", what, from, to, f.Name, len(f.Blocks)))
		default:
			for i := from; i < to; i++ {
				used[file][i]++
			}
			return true
		}
		return false
	}
	for bi, b := range l.Books {
		for si, s := range b.Sections {
			what := fmt.Sprintf("books.%d.sections.%d", bi, si)
			if !slices.Contains([]string{manuscript.KindPart, manuscript.KindChapter, manuscript.KindScene, manuscript.KindMatter}, s.Kind) {
				out = append(out, fmt.Sprintf("%s has no such kind: %q", what, s.Kind))
			}
			if !take(what, s.File, s.From, s.To) {
				continue
			}
			if s.Head < 0 || s.Head > s.To-s.From {
				out = append(out, fmt.Sprintf("%s has a heading of %d paragraphs but only %d in all", what, s.Head, s.To-s.From))
				continue
			}
			for _, n := range byID[s.File].Blocks[s.From : s.From+s.Head] {
				if t := Text(n); holdsMore(n) || t != "" && !isMark(t) && !strings.Contains(plain(s.Title), plain(t)) {
					out = append(out, fmt.Sprintf("%s would lose text: %q is in its heading but not in its title", what, short(t)))
				}
			}
		}
	}
	for i, s := range l.Out {
		take(fmt.Sprintf("out.%d", i), s.File, s.From, s.To)
	}
	for _, f := range files {
		for i, n := range used[f.ID] {
			if n > 1 {
				out = append(out, fmt.Sprintf("paragraph %d of %q is used %d times", i, f.Name, n))
			}
			if n == 0 && !blank(f.Blocks[i]) {
				out = append(out, fmt.Sprintf("paragraph %d of %q has no place: %q", i, f.Name, short(Text(f.Blocks[i]))))
			}
		}
	}
	return out
}

// Blocks are the blocks a section's page holds: its span without its
// heading and without the empty lines and page breaks around it.
func Blocks(s Section, f File) []prosemirror.Node {
	b := f.Blocks[s.From+s.Head : s.To]
	for len(b) > 0 && blank(b[0]) {
		b = b[1:]
	}
	for len(b) > 0 && blank(b[len(b)-1]) {
		b = b[:len(b)-1]
	}
	return b
}

// Fill sets every section's and span's Words and Start from the files, for
// a layout made or changed by someone who does not count.
func Fill(l *Layout, files []File) {
	byID := map[string]File{}
	for _, f := range files {
		byID[f.ID] = f
	}
	for bi := range l.Books {
		for si := range l.Books[bi].Sections {
			s := &l.Books[bi].Sections[si]
			f := byID[s.File]
			if s.From < 0 || s.To > len(f.Blocks) || s.Head < 0 || s.From+s.Head > s.To {
				continue
			}
			b := Blocks(*s, f)
			s.Words = Words(b)
			s.Start = startOf(b)
		}
	}
	for i := range l.Out {
		s := &l.Out[i]
		if f := byID[s.File]; s.From >= 0 && s.From <= s.To && s.To <= len(f.Blocks) {
			s.Words = Words(f.Blocks[s.From:s.To])
		}
	}
}

func startOf(b []prosemirror.Node) string {
	for _, n := range b {
		if t := Text(n); t != "" {
			return short(t)
		}
	}
	return ""
}

// short is a text's first words.
func short(t string) string {
	if len([]rune(t)) <= startLetter {
		return t
	}
	cut := string([]rune(t)[:startLetter])
	if i := strings.LastIndex(cut, " "); i > startLetter/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.") + "…"
}

func plain(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
