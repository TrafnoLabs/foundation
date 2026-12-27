package manuscriptapp_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/nexus/files"
)

// A book from its file to its readers (forge 81e-1): the first planted book
// comes in as a Word file, is checked, has one mistake mended over the whole
// book and another meant, is checked again, goes out as Word and as an EPUB
// and is read by the chapter by a guest; and closed to AI, it still goes
// out. That no AI is told a word of it then is TestNoWordOfABookThatIsOff.
func TestABookFromFileToReaders(t *testing.T) {
	s := newStack(t, withChannels)
	s.rooms()
	s.runTriggers()
	s.town()
	b := readPlanted(t, "planted.json")[0]

	// In
	var md strings.Builder
	var words []string
	for _, sc := range b.Scenes {
		fmt.Fprintf(&md, "# %s\n\n%s\n\n", sc.Title, sc.Text)
		words = append(words, strings.Fields(sc.Text)...)
	}
	in := s.made("startImport", cognition.Values{"files": []any{s.upload(owner, b.Title+".docx", word(t, md.String()))}, "volume": volumeID})
	if r := s.settled(in, "ready", "failed"); r.State != "ready" || len(r.Layout.Books) != 1 {
		t.Fatalf("read: %+v", r)
	}
	s.made("makeImport", cognition.Values{"import": in})
	r := s.settled(in, "done", "failed")
	if r.State != "done" || len(r.Books) != 1 {
		t.Fatalf("made: %+v", r)
	}
	book := r.Books[0].ID
	if got := s.written(book); strings.Join(got, " ") != strings.Join(words, " ") {
		t.Fatalf("%d words are in the book, not the file's %d", len(got), len(words))
	}
	scenes := map[string]string{}
	var chapters []string
	for _, x := range s.outline(s.args(), book).Sections {
		scenes[x.Title], chapters = x.ID, append(chapters, x.ID)
	}
	if len(chapters) != len(b.Scenes) {
		t.Fatalf("%d chapters: %v", len(chapters), scenes)
	}
	s.bibleOf(b, book, scenes)

	// Checked, one mistake mended everywhere, another meant, checked again
	s.chat.answers = b.reader(t, true)
	if c := s.check(book, nil, "done"); c["read"] != float64(len(chapters)) || c["found"] != float64(len(b.Planted)) {
		t.Fatalf("the check: %v", c)
	}
	const slip, mended, custom = "eyes as grey as the slate roof", "eyes as green as the harbour weed", "cut it through, and they were away"
	if got := open(s.findings(book)); !slices.Equal(got, b.want()) {
		t.Fatalf("found\n%s", strings.Join(got, "\n"))
	}
	s.do("manuscript.replace.start", "900000000000000001", map[string]any{"book": book, "words": slip, "with": mended})
	if done := s.replaced(book, "done"); done.Count != 1 || len(done.Left) != 0 {
		t.Fatalf("mended: %+v", done)
	}
	v := s.findings(book)
	i := slices.IndexFunc(v.Findings, func(f story.FindingView) bool { return f.Quote == custom })
	s.do("manuscript.section.finding", v.Findings[i].In.ID, map[string]any{"finding": v.Findings[i].ID, "meant": true})
	s.chat.answers = nil
	s.chat.plays()
	b.Planted = slices.DeleteFunc(b.Planted, func(p plant) bool { return p.Quote == slip })
	s.chat.answers = b.reader(t, true)
	if c := s.check(book, nil, "done"); c["read"] != 1.0 || len(s.chat.calls()) != 1 {
		t.Errorf("read again: %v, asked %d times", c, len(s.chat.calls()))
	}
	want := slices.DeleteFunc(b.want(), func(w string) bool { return strings.HasSuffix(w, custom) })
	if got := open(s.findings(book)); !slices.Equal(got, want) {
		t.Errorf("left open\n%s", strings.Join(got, "\n"))
	}

	// Out
	s.do("manuscript.book.set", book, map[string]any{"author": "A. Writer"})
	manuscript, _ := unzipped(t, s.out(book, story.BookOptions{Standard: true}))
	edition := s.made("newEdition", cognition.Values{"book": book})
	s.made("makeEpub", cognition.Values{"edition": edition})
	ebook, _ := unzipped(t, s.kept(s.edition(s.args(), book, edition)))
	for name, text := range map[string]string{"the manuscript": manuscript, "the EPUB": ebook} {
		if !strings.Contains(text, mended) || strings.Contains(text, slip) || !strings.Contains(text, custom) {
			t.Errorf("%s is not the book as it is now", name)
		}
	}

	// To its readers: three chapters, and nothing of the fourth
	s.do("manuscript.share.make", "W1", map[string]any{"book": book, "volume": volumeID, "edition": edition, "tenant": "2", "channel": "town-general", "place": "Authors › general", "title": b.Title, "author": "A. Writer", "chapters": chapters[:3], "text": "The first three."})
	if v := s.sent("three chapters are in the channel"); v.Problem != "" || v.Cards != 1 {
		t.Fatalf("shared: %+v", v)
	}
	got := s.atChannel(gina).everything(files.BookID(1, "W1"))
	if !strings.Contains(got, mended) || strings.Contains(got, "passed for grey") {
		t.Errorf("a guest reads %.300s", got)
	}

	// Closed to AI, the rest goes on
	if failed := s.setAI(s.args(), book, "off"); failed != "" {
		t.Fatal(failed)
	}
	if v := s.ai(s.args(), book); v.AI != story.AIOff || len(s.closed()) != 1 {
		t.Errorf("it is not closed to AI: %+v, %v", v, s.closed())
	}
	if text, _ := unzipped(t, s.out(book, story.BookOptions{})); !strings.Contains(text, mended) {
		t.Error("closed to AI, it cannot be sent out")
	}
}
