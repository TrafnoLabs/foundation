package pages_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/kb/reading"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
	parseimpl "github.com/SgtFlame/foundation/backend/features/text/services/parseservice/impl"
)

const notes = `# Moving in

The keys are at the porter's desk. Bring a passport or a driving licence.

## What it costs

The rent is 1,450 a month. A deposit of two months is held by the bank. It comes back within thirty days of leaving, less what was broken.

- Water is in the rent
- Heating is billed each quarter by the supplier

| Extra | Price |
|---|---|
| Parking space | 60 a month |
`

func word(t *testing.T, markdown string) []byte {
	t.Helper()
	doc, _ := json.Marshal(prosemirror.FromMarkdown(markdown))
	w, err := docx.Write(doc, docx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return w.Bytes
}

func notesAt() kbservice.VolumePath { return *kbservice.NewVolumePath().Folder("legal", "Notes") }

// readWord puts a Word file there and waits until it was read.
func readWord(t *testing.T, content []byte) (*desk, string, []string) {
	t.Helper()
	d := newDesk(t)
	file := filepath.Join(d.dir, "Notes.docx")
	if err := os.WriteFile(file, content, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	reading.New(d.base, volumeservice.NewFileEvents(), func() parseservice.Service { return parseimpl.New() }).Start(ctx)
	for end := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		info, _ := os.Stat(file)
		s := volumeservice.StateOf(file, info)
		if s.HasText() {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the file is not read: %+v", s)
		}
	}
	raw, err := volumeservice.ReadSource(file)
	if err != nil {
		t.Fatal(err)
	}
	text, err := volumeservice.TextOf("word", raw)
	if err != nil {
		t.Fatal(err)
	}
	return d, file, strings.Split(text, "\n")
}

func lineOf(t *testing.T, lines []string, holds string) int {
	t.Helper()
	for i, l := range lines {
		if strings.Contains(l, holds) {
			return i + 1
		}
	}
	t.Fatalf("no line holds %q: %q", holds, lines)
	return 0
}

// TestReadAWordFile: a Word file is shown as a document, and what was cited
// of it is found among its blocks.
func TestReadAWordFile(t *testing.T) {
	d, file, lines := readWord(t, word(t, notes))
	open := func(as features.ServiceArgs) volumeservice.ReadDocumentResponse {
		return d.s.ReadDocument(volumeservice.ReadDocumentArgs{ServiceArgs: as, Path: notesAt()})
	}
	r := open(d.args)
	doc, err := prosemirror.Parse(r.Doc)
	if err != nil || r.Common.Code != 200 || len(r.Version) != 64 || r.Tracked {
		t.Fatalf("%v %+v", err, r)
	}
	mark := func(as features.ServiceArgs, from, to int, starts, claim string) volumeservice.MarkPassageResponse {
		return d.s.MarkPassage(volumeservice.MarkPassageArgs{ServiceArgs: as, Path: notesAt(), Type: "word", StartLine: from, EndLine: to, Starts: starts, Claim: claim})
	}
	said := func(blocks []int) (out string) {
		for _, b := range blocks {
			out += prosemirror.PlainText(prosemirror.Node{Type: "doc", Content: doc.Content[b : b+1]}) + "\n"
		}
		return out
	}
	from, to := lineOf(t, lines, "What it costs"), lineOf(t, lines, "Parking space")
	for _, c := range []struct{ claim, says string }{
		{"You get the deposit back within thirty days after leaving", "It comes back within thirty days of leaving, less what was broken."},
		{"The supplier bills heating each quarter", "Heating is billed each quarter by the supplier"},
		{"A parking space is 60 a month extra", "Parking space 60 a month"},
		{"Bananas are yellow", ""}, {"", ""},
	} {
		got := mark(d.args, from, to, "## What it costs", c.claim)
		if got.Common.Code != 200 || got.Says != c.says {
			t.Errorf("%q: says %q", c.claim, got.Says)
		}
		if s := said(got.Blocks); !strings.HasPrefix(s, "What it costs\n") || !strings.Contains(s, "Parking space") || strings.Contains(s, "porter") {
			t.Errorf("%q: blocks %v %q", c.claim, got.Blocks, s)
		}
	}
	// Lines that hold something else now: found where it went, or nowhere
	if got := mark(d.args, 1, 1, "The rent is 1,450 a month. A deposit of two months is held by…", ""); !strings.HasPrefix(said(got.Blocks), "The rent is") || len(got.Blocks) != 1 {
		t.Errorf("moved: %+v", got)
	}
	if got := mark(d.args, 1, 3, "Someone else's notes, which say that the moon is made of cheese", "keys"); len(got.Blocks) != 0 || got.Says != "" {
		t.Errorf("gone: %+v", got)
	}
	if got := mark(d.args, 900, 901, "", ""); len(got.Blocks) != 0 {
		t.Errorf("past the end: %+v", got)
	}
	nobody := d.args
	nobody.Principal = features.AnonymousPrincipal()
	if a, b := open(nobody).Common.Code, mark(nobody, 1, 2, "", "").Common.Code; a != authz.Status || b != authz.Status {
		t.Errorf("nobody reads it: %d %d", a, b)
	}

	// Replaced: shown at once, and a citation of the old one marks nothing
	if err := os.WriteFile(file, word(t, "# Other notes\n\nThe rent is not said here.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r = open(d.args); !strings.Contains(string(r.Doc), "Other notes") {
		t.Errorf("replaced: %s", r.Doc)
	}
	if got := mark(d.args, from, to, "## What it costs", "deposit"); len(got.Blocks) != 0 {
		t.Errorf("a replaced file is marked: %+v", got)
	}
}

// TestTrackedChangesAreLeftOut: what somebody only suggested is not shown,
// and that there is some is said.
func TestTrackedChangesAreLeftOut(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "text", "docx", "testdata", "docx", "tracked.docx"))
	if err != nil {
		t.Fatal(err)
	}
	d, _, lines := readWord(t, raw)
	r := d.s.ReadDocument(volumeservice.ReadDocumentArgs{ServiceArgs: d.args, Path: notesAt()})
	doc, err := prosemirror.Parse(r.Doc)
	if err != nil || !r.Tracked {
		t.Fatalf("%v %+v", err, r)
	}
	var all any
	_ = json.Unmarshal(r.Doc, &all)
	if s := fmt.Sprint(all); strings.Contains(s, "insertion") || strings.Contains(s, "deletion") {
		t.Errorf("suggestions are shown: %s", s)
	}
	if got := prosemirror.BriefPictures(prosemirror.Markdown(doc)); got != strings.Join(lines, "\n") {
		t.Errorf("shown %q, read %q", got, lines)
	}
}
