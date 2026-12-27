package manuscriptapp_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

func (s *stack) storyDeps() story.Deps {
	return story.Deps{Docs: docs.Deps{Root: s.root, Volumes: s.volumes, Records: s.data, Files: s.files}, Epub: epub.InProcess}
}

func (s *stack) out(book string, o story.BookOptions) []byte {
	s.t.Helper()
	f, _, err := story.WriteBook(s.args(), s.storyDeps(), book, o)
	if err != nil {
		s.t.Fatal(err)
	}
	return f.Bytes
}

// suggest is a paragraph with a text a model suggests adding.
func suggest(before, id, text string) string {
	return fmt.Sprintf(`{"type":"paragraph","content":[{"type":"text","text":%q},{"type":"text","text":%q,"marks":[{"type":"insertion","attrs":{"id":%q,"author":"1"}}]}]}`, before, text, id)
}

func document(blocks ...string) string {
	return `{"format":1,"doc":{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}}`
}

// A book goes out whole without what is not of it, a check says what is
// worth a look, and what was sent comes back in as the same book.
func TestTheBookOut(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "The Salt Road", "volume": volumeID})
	s.do("manuscript.book.set", book, map[string]any{"author": "A. Writer"})
	section := func(parent, title, kind, status string, texts ...string) string {
		id := s.made("createSection", cognition.Values{"parent": parent, "title": title, "kind": kind, "status": status, "synopsis": "SYNOPSIS"})
		if len(texts) > 0 {
			s.save(id, paragraphs(texts...), owner)
		}
		return id
	}
	one := section(book, "Low water", "chapter", "drafted")
	ferry := section(one, "The ferry", "scene", "done", "The ferry came in late.", "“Late,” she said.")
	section(one, "The wall", "scene", "idea", "The wall was  moved again.", "\"Who?\" he said.")
	cut := section(one, "Cut", "scene", "drafted", "NEVER PRINTED.")
	s.do("manuscript.section.set", cut, map[string]any{"export": false})
	two := section(book, "High water", "chapter", "drafted", "Nobody left on the ferry.")
	s.do("docs.comment.add", "c1", map[string]any{"page": ferry, "body": "COMMENT", "quote": "came in", "anchor": "x"})
	s.save(two, document(suggest("Nobody left on the ferry. ", "round-9.0", "SUGGESTED text.")), owner)
	until(t, "every word is counted", func() bool { return s.outline(s.args(), book).Words == 5+3+5+3+5 })

	v := readStory[story.BookOutView](s, s.args(), story.BookOutQuery, map[string]any{"book": book})
	if v == nil || v.Title != "The Salt Road" || v.Author != "A. Writer" || v.Words != 21 || v.About != "about 100 words" || len(v.Chapters) != 2 || v.Chapters[0].Words != 16 || v.Left != (story.OutLeft{Scenes: 1, Words: 2}) {
		t.Fatalf("the book: %+v", v)
	}
	var got []string
	for _, c := range v.Checks {
		got = append(got, fmt.Sprintf("%s %d %s", c.Kind, c.Count, c.Scenes[0].Title))
	}
	if want := []string{"comments 1 The ferry", "suggestions 1 High water", "ideas 1 The wall", "quotes 2 The wall", "spaces 1 The wall"}; !slices.Equal(got, want) {
		t.Errorf("worth a look: %q, want %q", got, want)
	}
	if v.AI.Words != 0 {
		t.Errorf("from an AI: %+v", v.AI)
	}

	// how to reach the author is their own
	me := fmt.Sprint(s.args().Principal.UserID)
	s.do("manuscript.author.set", me, map[string]any{"name": "Anna Writer", "address": "1 Quay Street\nHarbour Town", "email": "anna@example.com"})
	s.do("manuscript.author.set", me, map[string]any{"phone": "555 0100"})
	if res := s.tryAs(person(member), "manuscript.author.set", me, map[string]any{"name": "X"}); res.Common.Code < 300 {
		t.Error("another person changed how to reach the author")
	}
	if v := readStory[story.BookOutView](s, s.args(), story.BookOutQuery, map[string]any{"book": book}); v.Contact.Name != "Anna Writer" || v.Contact.Phone != "555 0100" {
		t.Errorf("contact %+v", v.Contact)
	}
	s.share(member, "pageMember", book)
	if v := readStory[story.BookOutView](s, person(member), story.BookOutQuery, map[string]any{"book": book}); v == nil || v.Contact != (story.OutContact{}) {
		t.Errorf("another reader is told %+v", v)
	}
	if v := readStory[story.BookOutView](s, person(guest), story.BookOutQuery, map[string]any{"book": book}); v != nil {
		t.Errorf("somebody who may not read it sees %+v", v)
	}
	if _, _, err := story.WriteBook(person(guest), s.storyDeps(), book, story.BookOptions{}); err == nil {
		t.Error("somebody who may not read the book got it")
	}

	read := func(file []byte) (string, []string) {
		p, err := docx.Read(file)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := prosemirror.Parse(p.File)
		if err != nil {
			t.Fatal(err)
		}
		var headings []string
		for _, n := range doc.Content {
			if n.Type == "heading" {
				headings = append(headings, prosemirror.PlainText(prosemirror.Node{Type: "doc", Content: []prosemirror.Node{n}}))
			}
		}
		return prosemirror.PlainText(doc), headings
	}
	for _, standard := range []bool{true, false} {
		text, headings := read(s.out(book, story.BookOptions{Standard: standard}))
		for _, no := range []string{"NEVER", "SYNOPSIS", "COMMENT", "SUGGESTED"} {
			if strings.Contains(text, no) {
				t.Errorf("standard %v holds %s", standard, no)
			}
		}
		if want := []string{"Low water", "High water"}; !slices.Equal(headings, want) || !strings.Contains(text, "ferry came in late") {
			t.Errorf("standard %v: %q in %s", standard, headings, text)
		}
		if standard != strings.Contains(text, "1 Quay Street") || standard != strings.Contains(text, "about 100 words") || standard != strings.HasSuffix(text, "END") {
			t.Errorf("standard %v: the title page and end in %s", standard, text)
		}
	}
	if text, headings := read(s.out(book, story.BookOptions{Only: []string{two}, Numbered: true})); strings.Contains(text, "came in") || !slices.Equal(headings, []string{"Chapter 2\nHigh water"}) {
		t.Errorf("one chapter: %q %s", headings, text)
	}

	// out and back in is the same book, after its title page
	const whole = "The ferry came in late. “Late,” she said. The wall was moved again. \"Who?\" he said. Nobody left on the ferry."
	for _, standard := range []bool{true, false} {
		file := s.out(book, story.BookOptions{Standard: standard})
		id := s.made("startImport", cognition.Values{"files": []any{s.upload(owner, "The Salt Road.docx", file)}, "volume": volumeID})
		if r := s.settled(id, "ready", "failed"); r.State != "ready" {
			t.Fatalf("read back: %+v", r)
		}
		s.made("makeImport", cognition.Values{"import": id})
		r := s.settled(id, "done", "failed")
		if r.State != "done" || len(r.Books) != 1 {
			t.Fatalf("back in: %+v", r)
		}
		o := s.outline(s.args(), r.Books[0].ID)
		back := strings.TrimSuffix(strings.Join(s.written(r.Books[0].ID), " "), " END")
		if o.Counts["chapter"] != 2 || o.Counts["scene"] != 2 || !strings.HasSuffix(back, "A. Writer "+whole) {
			t.Errorf("standard %v back in: %v, %q\n%s", standard, o.Counts, o.lines(), back)
		}
	}
}

// Words an AI wrote are counted once they are accepted, however often that
// is undone and done again, and go with their scene.
func TestWhatAnAIWrote(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "B", "volume": volumeID})
	a := s.made("createSection", cognition.Values{"parent": book, "title": "A", "kind": "scene"})
	b := s.made("createSection", cognition.Values{"parent": book, "title": "B", "kind": "scene"})
	const rain = "The rain had not let up since noon."
	waits, taken := document(suggest("It was late. ", "round-7.0", rain)), paragraphs("It was late. "+rain)
	said := func() string {
		ai, _ := s.record(manuscript.EntitySection, b)["fromAI"].(map[string]any)
		if ai == nil {
			return ""
		}
		list, _ := ai["list"].([]any) // null when it is empty
		raw, _ := json.Marshal(append([]any{}, list...))
		return string(raw)
	}
	s.save(a, paragraphs("It was early."), owner)
	const one = `[{"id":"round-7.0","words":8}]`
	for i, step := range []struct{ doc, want string }{{waits, `[]`}, {taken, one}, {waits, `[]`}, {taken, one}, {paragraphs("It was late. " + rain + " She waited."), one}} {
		s.save(b, step.doc, owner)
		until(t, fmt.Sprintf("step %d: %s", i, step.want), func() bool { got := said(); return got == step.want })
	}
	total := func() *story.BookOutView {
		return readStory[story.BookOutView](s, s.args(), story.BookOutQuery, map[string]any{"book": book})
	}
	until(t, "the book is counted", func() bool { return total().Words == 16 })
	if v := total(); v.AI.Words != 8 || v.AI.Text != "8 of 16 words came from AI suggestions that were accepted, in 1 scene" {
		t.Errorf("the book: %+v", v.AI)
	}
	s.made("mergeSection", cognition.Values{"page": a})
	until(t, "the scenes are one", func() bool { v := total(); return v.Words == 16 && len(s.outline(s.args(), book).Sections) == 1 })
	if v := total(); v.AI.Words != 8 || v.AI.Scenes[0].ID != a {
		t.Errorf("merged: %+v", v.AI)
	}
	if res := s.try("manuscript.section.fromAI", a, map[string]any{"at": 9e14, "took": []any{}}); res.Common.Code < 300 {
		t.Error("a person said what an AI wrote")
	}
}
