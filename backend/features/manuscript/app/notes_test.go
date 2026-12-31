package manuscriptapp_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
)

// Notes that came in as scenes of their own (forge 81a-7) go into the notes
// of the chapter or part they are under, one or many at once, and out of the
// book's text; nobody's words are lost when one is refused or tried twice.
func TestNotesOutOfTheText(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "B", "volume": volumeID})
	part := s.made("createSection", cognition.Values{"parent": book, "title": "Part One", "kind": "part"})
	one := s.made("createSection", cognition.Values{"parent": part, "title": "The Prisoner"})
	scene := s.made("createSection", cognition.Values{"parent": one, "title": "Iron", "markdown": "The first sound was always iron."})
	const text = "A few notes:\n\n- **The young guard:** he left the bolt short.\n- **Your images:** the clock."
	few := s.made("createSection", cognition.Values{"parent": one, "title": "A few notes", "markdown": text})
	notes := func(id string) string { return str(s.record("msSection", id)["notes"]) }
	move := func(in cognition.Values) string {
		return str(s.call("fn-manuscript-moveToNotes", in)["error"])
	}
	until(t, "the words are counted", func() bool { return s.outline(s.args(), book).Words > 6 })

	s.do("manuscript.section.set", one, map[string]any{"notes": "Mine."})
	if e := move(cognition.Values{"page": few}); e != "" {
		t.Fatal(e)
	}
	if n := notes(one); !strings.HasPrefix(n, "Mine.\n\nA few notes:") || !strings.Contains(n, "- **The young guard:** he left the bolt short.") || strings.Contains(n, "**A few notes**") {
		t.Fatalf("the chapter's notes: %q", n)
	}
	until(t, "the page is out of the text", func() bool {
		o := s.outline(s.args(), book)
		return len(o.Sections) == 3 && o.Words == 6
	})

	// Put back from the trash and moved again, it is not there twice
	s.do("docs.page.restore", few, map[string]any{})
	until(t, "it is back", func() bool { return len(s.outline(s.args(), book).Sections) == 4 })
	if e := move(cognition.Values{"page": few}); e != "" {
		t.Fatal(e)
	}
	if n := notes(one); strings.Count(n, "The young guard") != 1 {
		t.Errorf("twice: %q", n)
	}

	// To a scene by name; a title the text does not say is kept
	guard := s.made("createSection", cognition.Values{"parent": one, "title": "Guard", "markdown": "He has a sister."})
	if e := move(cognition.Values{"page": guard, "to": scene}); e != "" {
		t.Fatal(e)
	}
	if n := notes(scene); n != "**Guard**\n\nHe has a sister." {
		t.Errorf("the scene's notes: %q", n)
	}

	// What cannot be a note stays where it is
	bare := s.made("createSection", cognition.Values{"parent": one, "title": "Nothing yet"})
	for _, c := range []struct {
		in   cognition.Values
		want string
	}{
		{cognition.Values{"page": part}, "pages under it"},
		{cognition.Values{"page": bare}, "no words"},
		{cognition.Values{"page": scene, "to": scene}, "its own notes"},
		{cognition.Values{"page": scene, "to": book}, "no part, chapter or scene"},
		{cognition.Values{"page": s.made("createSection", cognition.Values{"parent": book, "title": "Loose", "markdown": "Alone."})}, "under no chapter"},
	} {
		if e := move(c.in); !strings.Contains(e, c.want) {
			t.Errorf("%v: %q, want %q", c.in, e, c.want)
		}
	}

	// Two people write: the later one is told, and nothing is overwritten
	if r := s.try("manuscript.section.set", one, map[string]any{"notes": "Other", "notesWas": "Mine."}); len(r.Problems) == 0 && r.Common.Code < 300 {
		t.Error("notes somebody changed meanwhile were overwritten")
	}
	s.do("manuscript.section.set", one, map[string]any{"notes": "", "notesWas": notes(one)})
	if n := notes(one); n != "" {
		t.Errorf("cleared: %q", n)
	}
}

// A book whose every chapter came in with notes: one press moves them all.
func TestManyNotesOutOfTheText(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "B", "volume": volumeID})
	var chapters, pages []string
	for i := range 34 {
		c := s.made("createSection", cognition.Values{"parent": book, "title": fmt.Sprintf("Chapter %d", i+1)})
		chapters = append(chapters, c)
		pages = append(pages, s.made("createSection", cognition.Values{"parent": c, "title": "A few notes", "markdown": fmt.Sprintf("A few notes: number %d.", i+1)}))
	}
	bare := s.made("createSection", cognition.Values{"parent": chapters[0], "title": "Bare notes"})
	press := map[string]any{"pages": append(pages, bare)}
	if r := s.tryAs(person(member), "manuscript.book.moveNotes", book, press); r.Common.Code < 300 {
		t.Fatal("somebody who may not write in the book moved its notes")
	}
	if r := s.tryAs(person(owner), "manuscript.book.moveNotes", book, press); r.Common.Code >= 300 {
		t.Fatal(r.Common.Message, r.Problems)
	}
	until(t, "every note is moved", func() bool { return len(s.outline(s.args(), book).Sections) == 35 })
	for i, c := range chapters {
		if n := str(s.record("msSection", c)["notes"]); n != fmt.Sprintf("A few notes: number %d.", i+1) {
			t.Errorf("chapter %d: %q", i+1, n)
		}
	}
	until(t, "she is told what went and what stayed", func() bool {
		var told any
		s.ask(person(owner), "notifications.mine", map[string]any{}, &told)
		said := fmt.Sprint(told)
		return strings.Contains(said, "34 notes moved out of the text of “B”") && strings.Contains(said, "Still in the text: Bare notes.")
	})
}
