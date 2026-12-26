package layout

import (
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/manuscript"
)

// Change is one thing an author changes in a layout by hand.
type Change struct {
	Action  string `json:"action"`
	Book    int    `json:"book"`
	Section int    `json:"section"` // of the book, or the place in Out for back
	Value   string `json:"value"`   // a title, or a kind
	// File and From are where the section seen there begins, so a change
	// asked of a layout that has moved on since is refused rather than made
	// to its neighbour; unchecked when File is empty
	File string `json:"file"`
	From int    `json:"from"`
}

// The changes there are.
const (
	EditBook  = "book"  // call the book Value
	EditTitle = "title" // call the section Value
	EditKind  = "kind"  // make the section a Value
	EditJoin  = "join"  // put the section's text at the end of the one above it
	EditUp    = "up"    // move the section before the one above it
	EditDown  = "down"  // and after the one below it
	EditOut   = "out"   // leave the section out
	EditBack  = "back"  // put what was left out back, as the last chapter of the book
)

// WhyAuthor is a section the author left out.
const WhyAuthor = "author"

// moved is whether the change was asked of another section than the one that
// is there now, which begins at from of file.
func (c Change) moved(file string, from int) bool {
	return c.File != "" && (c.File != file || c.From != from)
}

// Edit makes one change to a layout, or says in plain words why it cannot.
// It keeps every paragraph's one place: Check passes on what it gives
// whenever it passed on l.
func Edit(l Layout, c Change) (Layout, string) {
	l.Books, l.Out = slices.Clone(l.Books), slices.Clone(l.Out)
	if c.Action == EditBack {
		if c.Section < 0 || c.Section >= len(l.Out) || c.moved(l.Out[c.Section].File, l.Out[c.Section].From) {
			return l, "that is not among what is left out any more"
		}
		s := l.Out[c.Section]
		l.Out = slices.Delete(l.Out, c.Section, c.Section+1)
		if len(l.Books) == 0 {
			l.Books = []Book{{Title: untitled}}
		}
		if c.Book < 0 || c.Book >= len(l.Books) {
			return l, "that book is not in the import any more"
		}
		b := &l.Books[c.Book]
		title := strings.TrimSpace(c.Value)
		if title == "" {
			title = untitled
		}
		b.Sections = append(slices.Clone(b.Sections), Section{Kind: manuscript.KindChapter, Title: title, File: s.File, From: s.From, To: s.To, Words: s.Words})
		return l, ""
	}
	if c.Book < 0 || c.Book >= len(l.Books) {
		return l, "that book is not in the import any more"
	}
	b := &l.Books[c.Book]
	value := strings.TrimSpace(c.Value)
	if c.Action == EditBook {
		if value == "" {
			value = untitled
		}
		b.Title = value
		return l, ""
	}
	i := c.Section
	if i < 0 || i >= len(b.Sections) || c.moved(b.Sections[i].File, b.Sections[i].From) {
		return l, "that section is not where it was any more"
	}
	b.Sections = slices.Clone(b.Sections)
	s := &b.Sections[i]
	switch c.Action {
	case EditTitle:
		// A heading is in no page but as its section's title, so once the
		// title no longer says it, it stays in the text
		if !strings.Contains(plain(value), plain(s.Title)) {
			s.Head = 0
		}
		s.Title = value
	case EditKind:
		if !slices.Contains([]string{manuscript.KindPart, manuscript.KindChapter, manuscript.KindScene, manuscript.KindMatter}, value) {
			return l, "a section is a part, a chapter, a scene or front and back matter"
		}
		s.Kind = value
	case EditJoin:
		if i == 0 || b.Sections[i-1].File != s.File || b.Sections[i-1].To != s.From {
			return l, "only what directly follows in the same file can be joined to what is above it"
		}
		b.Sections[i-1].To = s.To
		b.Sections[i-1].Words += s.Words
		b.Sections = slices.Delete(b.Sections, i, i+1)
	case EditUp, EditDown:
		j := i - 1
		if c.Action == EditDown {
			j = i + 1
		}
		if j < 0 || j >= len(b.Sections) {
			return l, "it is at the end already"
		}
		b.Sections[i], b.Sections[j] = b.Sections[j], b.Sections[i]
	case EditOut:
		l.Out = append(l.Out, Span{File: s.File, From: s.From, To: s.To, Words: s.Words, Why: WhyAuthor})
		if b.Sections = slices.Delete(b.Sections, i, i+1); len(b.Sections) == 0 {
			l.Books = slices.Delete(l.Books, c.Book, c.Book+1)
		}
	default:
		return l, "there is no such change: " + c.Action
	}
	return l, ""
}
