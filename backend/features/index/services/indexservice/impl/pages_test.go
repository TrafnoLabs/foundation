package impl

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// A chunk is on one page, or on two when a sentence goes on over them (forge
// 84b-3).
func TestChunksOfPages(t *testing.T) {
	text := "# Lease\n\nThe term is a year. " + filler + "\n\n" + // page 1, to line 4
		"Notice is given in writing. " + filler + " The tenant may leave\n" + // page 2, line 5, goes on
		"after ninety days. Rent is due monthly. " + filler + "\n\n" + // page 3, line 6
		"Signed by both.\n" // page 5, line 8; page 4 has no text
	got := (chunker{size: 4096, overlap: 512}).split(text, volumeservice.Pages{1, 5, 6, 8, 8})
	var pages [][2]int
	var all strings.Builder
	for _, c := range got {
		pages = append(pages, [2]int{c.Page, c.PageEnd})
		all.WriteString(c.Text)
	}
	if want := [][2]int{{1, 1}, {2, 3}, {3, 3}, {5, 5}}; len(pages) != 4 || [4][2]int(pages) != [4][2]int(want) {
		t.Fatalf("chunks on pages %v, want %v", pages, want)
	}
	if all.String() != text {
		t.Errorf("text is lost or doubled between pages: %q", all.String())
	}
	if !strings.HasSuffix(got[1].Text, "leave\nafter ninety days. ") || !strings.HasPrefix(got[2].Text, "Rent is due") {
		t.Errorf("cut at %q | %q", got[1].Text[len(got[1].Text)-40:], got[2].Text[:20])
	}
	if got[3].Heading != "Lease" {
		t.Errorf("heading %q", got[3].Heading)
	}
	// A sentence with no end near: the cut is where the page ends
	long := strings.Repeat("word ", 300) + "\n" + strings.Repeat("next ", 300) + "\n\nEnd.\n"
	got = (chunker{size: 4096, overlap: 512}).split(long, volumeservice.Pages{1, 2})
	if len(got) != 2 || got[0].PageEnd != 1 || got[1].Page != 2 {
		t.Errorf("without a sentence's end: %+v", got)
	}
}

// A PDF is found by what it was read to say: not before, not after another
// took its name, and under a new name without paying for its vectors again.
func TestIndexKeptText(t *testing.T) {
	f := newFixture(t)
	file := f.write(t, "vol/Fruit.pdf", "%PDF-1.7 one")
	run := func(file string) {
		t.Helper()
		if _, _, fail := f.svc.indexFile(features.BackgroundArgs(context.Background()), file, false, false); fail != nil && fail.Code != 404 {
			t.Fatalf("index: %+v", fail)
		}
	}
	keep := func(file, text string, pages ...int) {
		t.Helper()
		info, _ := os.Stat(file)
		sum, _ := volumeservice.HashFile(file)
		if err := volumeservice.Keep(file, volumeservice.KeptState{Hash: sum, Size: info.Size(), Modified: info.ModTime(), State: volumeservice.Ready}, &volumeservice.KeptText{Pages: pages, Text: text}, nil); err != nil {
			t.Fatal(err)
		}
	}
	find := func(q string) []indexservice.Match {
		m, _ := f.store.KeywordSearch(context.Background(), q, 10, indexservice.Filter{})
		return m
	}
	desc := f.embedder.Describe(embedservice.DescribeArgs{})
	if run(file); len(f.store.chunks) != 0 || stale(f.root, file, desc) {
		t.Errorf("an unread file is indexed, or asked for again and again")
	}
	keep(file, fruitDoc, 1, 5, 9)
	if !stale(f.root, file, desc) {
		t.Error("a file read since is not indexed")
	}
	run(file)
	if got := find("banana"); len(got) == 0 || stale(f.root, file, desc) {
		t.Fatalf("after reading: %+v", got)
	}
	meta, err := indexservice.ReadMeta(file)
	if err != nil || meta.Chunks[0].Page != 1 || meta.Chunks[len(meta.Chunks)-1].PageEnd != 3 {
		t.Errorf("pages in the sidecar: %+v %v", meta.Chunks, err)
	}

	// Renamed
	made := f.embedder.count()
	to := strings.Replace(file, "Fruit", "Orchard", 1)
	_ = os.Rename(file, to)
	_ = volumeservice.MoveKept(file, to)
	f.svc.moved = map[string]string{to: file}
	run(to)
	run(file)
	if got := find("banana"); len(got) == 0 || got[0].Path != "vol/Orchard.pdf" || len(f.store.chunks) != 1 {
		t.Errorf("under its new name: %+v", got)
	}
	if n := f.embedder.count(); n != made {
		t.Errorf("a rename embedded %d texts", n-made)
	}

	// Another file took its place: the old text is gone before the new is read
	f.write(t, "vol/Orchard.pdf", "%PDF-1.7 another")
	if !stale(f.root, to, desc) {
		t.Error("a replaced file is still found")
	}
	run(to)
	if got := find("banana"); len(got) != 0 {
		t.Errorf("a replaced file still answers: %+v", got)
	}
	if _, err := os.Stat(indexservice.MetaFile(to)); err == nil {
		t.Error("its sidecar stays")
	}
}
