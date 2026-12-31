package manuscriptapp_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/manuscript/layout"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// upload keeps a file as someone uploaded it.
func (s *stack) upload(user uint64, name string, content []byte) map[string]any {
	s.t.Helper()
	ref, err := s.files.Put(context.Background(), features.LocalTenantID, user, name, "application/octet-stream", bytes.NewReader(content), 1<<26)
	if err != nil {
		s.t.Fatal(err)
	}
	return map[string]any{"id": ref.ID, "name": ref.Name, "size": ref.Size, "contentType": ref.ContentType}
}

// word is a Word file of Markdown.
func word(t *testing.T, markdown string, comments ...docx.Comment) []byte {
	t.Helper()
	doc := fmt.Appendf(nil, "%s", docs.MarkdownDocument(markdown))
	w, err := docx.Write(doc, docx.Options{Comments: comments})
	if err != nil {
		t.Fatal(err)
	}
	return w.Bytes
}

func zipped(t *testing.T, files ...any) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		w, err := z.Create(files[i].(string))
		if err != nil {
			t.Fatal(err)
		}
		switch c := files[i+1].(type) {
		case string:
			_, _ = w.Write([]byte(c))
		case []byte:
			_, _ = w.Write(c)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type imported struct {
	ID, Title, State, Series, Error string
	Files                           []struct {
		ID, Name, Folder string
		Words, Comments  int
	}
	Left               []struct{ Name, Why string }
	Layout             layout.Layout
	Words, Total, Made int
	Started            bool
	Books              []struct{ ID, Title string }
	Helper             *struct {
		State, Error string
		Turns        []struct{ Who, Text string }
		Back         bool
	}
	Drive *struct {
		Name, Link, Connection string
		More                   bool
		Files                  []struct {
			ID, Name, Folder, Kind, Why string
			Size                        int64
		}
		Taken, Copied int
	}
}

func (s *stack) imported(as features.ServiceArgs, id string) *imported {
	s.t.Helper()
	var r *imported
	if failed := s.ask(as, "manuscript.import", map[string]any{"import": id}, &r); failed != "" {
		s.t.Fatalf("import: %s", failed)
	}
	return r
}

// settled waits until an import is in one of the states.
func (s *stack) settled(id string, states ...string) *imported {
	s.t.Helper()
	deadline := time.Now().Add(40 * time.Second)
	for {
		r := s.imported(s.args(), id)
		if r != nil {
			for _, st := range states {
				if r.State == st {
					return r
				}
			}
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("the import is still %+v", r)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// written is every word of a book's pages in reading order, titles too when
// asked.
func (s *stack) written(book string) []string {
	s.t.Helper()
	var out []string
	for _, x := range s.outline(s.args(), book).Sections {
		raw, err := os.ReadFile(s.file(x.ID))
		if err != nil {
			s.t.Fatal(err)
		}
		doc, err := prosemirror.Parse(raw)
		if err != nil {
			s.t.Fatal(err)
		}
		out = append(out, strings.Fields(prosemirror.PlainText(doc))...)
	}
	return out
}

func (s *stack) pages() int {
	s.t.Helper()
	_ = s.p.Settle(context.Background(), features.LocalTenantID, data.Projector)
	r, err := data.Find(s.args(), s.data, data.Query{Entity: docs.EntityPage, Limit: 500})
	if err != nil {
		s.t.Fatal(err)
	}
	return len(r.Records)
}

// A zip of a folder with two books, notes and a broken file becomes a
// series: every chapter and scene in its place, every word of the files in
// the pages, a Word comment on the page it was made on.
func TestBringSeriesIn(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	var md strings.Builder
	var want []string
	for c := 1; c <= 30; c++ { // 30 chapters of two scenes: more than one job's pages
		fmt.Fprintf(&md, "# Chapter %d\n\n", c)
		for sc := 1; sc <= 2; sc++ {
			line := fmt.Sprintf("Scene %d of %d began “quietly”, and nobody knew why until the %dth bell.", sc, c, c*sc)
			if sc == 2 {
				md.WriteString("\\* \\* \\*\n\n")
			}
			fmt.Fprintf(&md, "%s\n\n", line)
			want = append(want, strings.Fields(line)...)
		}
	}
	folder := zipped(t,
		"Salt/The Long Tide.docx", word(t, md.String(), docx.Comment{ID: "1", Author: "Ruth", Text: "Which bell?", Quote: "until the 14th bell"}),
		"Salt/The First Harbour/02 The boat.txt", "She rowed out alone.\n\nNobody saw.",
		"Salt/The First Harbour/01 The storm.md", "It *rained* for a week.",
		"Salt/The First Harbour/10 The end.txt", "They came home.",
		"Salt/notes.txt", "Remember the lighthouse.",
		"Salt/map.png", "png",
		"Salt/old.docx", "not a Word file")
	id := s.made("startImport", cognition.Values{"files": []any{s.upload(owner, "Salt.zip", folder)}, "volume": volumeID, "seriesTitle": "Salt"})
	r := s.settled(id, "ready", "failed")
	if r.State != "ready" || len(r.Layout.Books) != 2 || len(r.Files) != 5 || len(r.Left) != 2 {
		t.Fatalf("read: %+v", r)
	}
	if before := s.pages(); before != 0 {
		t.Fatalf("%d pages were made before anyone said yes", before)
	}
	tide, harbour := 0, 1
	if r.Layout.Books[0].Title != "The Long Tide" {
		tide, harbour = 1, 0
	}
	if b := r.Layout.Books[harbour]; b.Title != "The First Harbour" || len(b.Sections) != 3 || !strings.Contains(b.Sections[2].Title, "end") {
		t.Fatalf("the book of a folder: %+v", b)
	}

	// a layout that loses a paragraph is refused, one that renames is kept
	bad := r.Layout
	bad.Out = nil
	if out := s.call("fn-manuscript-changeImport", cognition.Values{"import": id, "layout": values(bad)}); !strings.Contains(str(out["error"]), "has no place") {
		t.Fatalf("a layout without the notes: %v", out)
	}
	good := r.Layout
	good.Books[harbour].Title = "First Harbour"
	s.made("changeImport", cognition.Values{"import": id, "layout": values(good)})

	s.made("makeImport", cognition.Values{"import": id})
	r = s.settled(id, "done", "failed")
	if r.State != "done" || len(r.Books) != 2 || r.Made != r.Total || r.Total != 1+1+90+1+1+3 {
		t.Fatalf("made: %+v", r)
	}
	o := s.outline(s.args(), r.Books[tide].ID)
	if o.Counts["chapter"] != 30 || o.Counts["scene"] != 60 || o.Words != text.CountWords(strings.Join(want, " ")) {
		t.Fatalf("the long book: %v, %d words, want %d", o.Counts, o.Words, len(want))
	}
	if got := s.written(r.Books[tide].ID); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("the words are not the file's:\n%v\n%v", got, want)
	}
	h := s.outline(s.args(), r.Books[harbour].ID)
	if h.Book["title"] != "First Harbour" || len(h.Sections) != 3 || h.Words != 5+4+2+3 {
		t.Fatalf("the short book: %+v", h)
	}
	var books struct {
		Series []struct{ ID, Title string }
		Books  []struct{ ID, Series string }
	}
	s.ask(s.args(), "manuscript.books", map[string]any{}, &books)
	if len(books.Series) != 1 || books.Series[0].Title != "Salt" || len(books.Books) != 2 || books.Books[0].Series != books.Series[0].ID {
		t.Fatalf("the series: %+v", books)
	}
	found, err := data.Find(s.args(), s.data, data.Query{Entity: "docsComment"})
	if err != nil || len(found.Records) != 1 {
		t.Fatalf("comments: %v %v", found.Records, err)
	}
	var c map[string]any
	raw, _ := json.Marshal(found.Records[0])
	_ = json.Unmarshal(raw, &c)
	for _, x := range o.Sections {
		if x.ID == str(c["page"]) && !(x.Kind == "scene" && x.Words > 0) || c["quote"] != "until the 14th bell" || !strings.Contains(str(c["body"]), "Ruth") {
			t.Fatalf("the comment %v is on %+v", c, x)
		}
	}
	// nothing brought in was written today
	var days []any
	if s.ask(s.args(), "manuscript.days", map[string]any{}, &days); len(days) != 0 {
		t.Fatalf("days: %v", days)
	}
	// someone else sees none of it, and cannot make it
	other := person(member)
	if r := s.imported(other, id); r != nil {
		t.Fatalf("another person sees the import: %+v", r)
	}
	if res := s.tryAs(other, "manuscript.import.discard", id, map[string]any{}); res.Common.Code < 300 {
		t.Fatal("another person discarded it")
	}
	if res := s.try("manuscript.import.make", id, map[string]any{}); res.Common.Code < 300 {
		t.Fatal("it was made twice")
	}
	s.do("manuscript.import.discard", id, map[string]any{})
	if s.outline(s.args(), r.Books[0].ID) == nil {
		t.Fatal("discarding the import took the book")
	}
}

// A folder with a whole book beside its parts makes one book, of the parts.
func TestBringPartsIn(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	part := func(name, thing string, more ...string) string {
		var md strings.Builder
		fmt.Fprintf(&md, "# Part %s\n\n", name)
		for c := 1; c <= 3; c++ {
			fmt.Fprintf(&md, "# Chapter %s\n\n", []string{"One", "Two", "Three"}[c-1])
			for i := 1; i <= 6; i++ {
				fmt.Fprintf(&md, "The %s of chapter %d was counted %d times before the %s lamp went out over %s number %d.\n\n", thing, c, i*c, thing, thing, i+10*c)
			}
		}
		return md.String() + strings.Join(more, "\n\n")
	}
	ice, thaw := part("One", "ice"), part("Two", "river")
	folder := zipped(t, "Tally/The Tally.docx", word(t, ice+thaw+"A last line that only the whole has, about the bell.\n"),
		"Tally/b.docx", word(t, ice), "Tally/a.docx", word(t, part("Two", "river", "And then the water came up to the door of the mill.")))
	id := s.made("startImport", cognition.Values{"files": []any{s.upload(owner, "Tally.zip", folder)}, "volume": volumeID})
	r := s.settled(id, "ready", "failed")
	if r.State != "ready" || len(r.Layout.Books) != 1 || r.Layout.Books[0].Title != "Tally" || len(r.Layout.Out) != 1 {
		t.Fatalf("read: %+v", r)
	}
	if o := r.Layout.Out[0]; o.Why != "whole" || !strings.HasPrefix(o.Say, "11 words are in none of the parts") {
		t.Fatalf("the whole: %+v", o)
	}
	s.made("makeImport", cognition.Values{"import": id})
	if r = s.settled(id, "done", "failed"); r.State != "done" {
		t.Fatalf("made: %+v", r)
	}
	o := s.outline(s.args(), r.Books[0].ID)
	got := strings.Join(s.written(r.Books[0].ID), " ")
	if o.Counts["part"] != 2 || o.Counts["chapter"] != 6 || !strings.Contains(got, "door of the mill") || strings.Contains(got, "about the bell") || strings.Index(got, "ice") > strings.Index(got, "river") {
		t.Fatalf("the book: %v\n%s", o.Counts, got)
	}
}

// A run that stops halfway and runs again makes each page once.
func TestImportGoesOn(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	md := "# Chapter One\n\nHe left.\n\n# Chapter Two\n\nHe came back.\n\n# Chapter Three\n\nHe stayed."
	id := s.made("startImport", cognition.Values{"files": []any{s.upload(owner, "Leaving.docx", word(t, md))}, "volume": volumeID})
	s.settled(id, "ready", "failed")
	in := cognition.Values{"import": id, "from": 0}
	first := s.call("fn-manuscript-importPages", in)
	n := s.pages()
	if again := s.call("fn-manuscript-importPages", in); str(first["error"]) != "" || fmt.Sprint(again) != fmt.Sprint(first) || n != 4 || s.pages() != n {
		t.Fatalf("run twice: %v then %v, %d then %d pages", first, again, n, s.pages())
	}
	s.made("makeImport", cognition.Values{"import": id})
	r := s.settled(id, "done", "failed")
	if r.State != "done" || s.pages() != n {
		t.Fatalf("made: %+v, %d pages", r, s.pages())
	}
	if got := s.outline(s.args(), r.Books[0].ID).lines(); strings.Join(got, "|") != "chapter Chapter One|chapter Chapter Two|chapter Chapter Three" {
		t.Fatalf("outline: %v", got)
	}
	// a file a run made before it stopped is taken as its own; another's is not
	d := docs.Deps{Root: s.root, Volumes: s.volumes, Records: s.data}
	for _, c := range []struct {
		text string
		ok   bool
	}{{"One.", true}, {"One.", true}, {"Two.", false}} {
		if _, err := d.CreatePageFile(s.args(), volumeID, "7340099999", docs.MarkdownDocument(c.text)); (err == nil) != c.ok {
			t.Fatalf("the file with %q: %v", c.text, err)
		}
	}
}

// What cannot be read is said in words, and nobody brings in another
// person's file. A page of Docs becomes a book and stays.
func TestImportRefusals(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	id := s.made("startImport", cognition.Values{"files": []any{s.upload(owner, "Broken.docx", []byte("junk"))}, "volume": volumeID})
	r := s.settled(id, "ready", "failed")
	if r.State != "failed" || r.Error != "none of the files could be read" || len(r.Left) != 1 || r.Left[0].Name != "Broken.docx" || r.Left[0].Why == "" {
		t.Fatalf("a broken file: %+v", r)
	}
	theirs := s.upload(member, "Theirs.docx", word(t, "# One\n\nSecret."))
	if out := s.call("fn-manuscript-startImport", cognition.Values{"files": []any{theirs}, "volume": volumeID}); str(out["error"]) == "" {
		t.Fatalf("another person's file: %v", out)
	}
	if out := s.callAs(person(guest), "fn-manuscript-startImport", cognition.Values{"files": []any{s.upload(guest, "a.txt", []byte("One."))}, "volume": volumeID}); str(out["error"]) == "" {
		t.Fatalf("someone who may not add pages there: %v", out)
	}
	page := str(s.call("fn-docs-createPage", cognition.Values{"volume": volumeID, "title": "The Whole Thing", "markdown": "# Chapter One\n\nIt began.\n\n# Chapter Two\n\nIt ended."})["id"])
	if page == "" {
		t.Fatal("no page")
	}
	before := s.pages()
	id = s.made("startImport", cognition.Values{"pages": []any{page}, "volume": volumeID})
	if r = s.settled(id, "ready", "failed"); r.State != "ready" {
		t.Fatalf("a page: %+v", r)
	}
	s.made("makeImport", cognition.Values{"import": id})
	r = s.settled(id, "done", "failed")
	if r.State != "done" || r.Books[0].Title != "The Whole Thing" || s.pages() != before+3 {
		t.Fatalf("a page made a book: %+v", r)
	}
}

// values is v as a graph holds it.
func values(v any) any {
	raw, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}
