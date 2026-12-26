package ideasapp_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ideas/imports"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Bringing a list in (forge 73b-3).

type bringing struct {
	ID, State, Name, Error, Shelf string
	Rows                          []imports.Row
	Out, There                    []string
	Known, More, Total, Made      int
	Left                          []imports.Left
}

func (s *stack) bringing(who uint64) *bringing {
	s.t.Helper()
	var b *bringing
	s.ask(who, "import", map[string]any{}, &b)
	return b
}

func rowTitles(b *bringing) string {
	var l []string
	for _, r := range b.Rows {
		l = append(l, r.Title)
	}
	return strings.Join(l, ", ")
}

// give starts an import and waits until it was read.
func (s *stack) give(who uint64, args map[string]any) *bringing {
	s.t.Helper()
	id := s.as(who, "import.start", fmt.Sprint(features.NewTSID()), args)
	var b *bringing
	until(s.t, "the list is read", func() bool { b = s.bringing(who); return b != nil && b.ID == id && b.State != "reading" })
	return b
}

func (s *stack) bring(who uint64, b *bringing, args map[string]any) *bringing {
	s.t.Helper()
	s.as(who, "import.make", b.ID, args)
	var now *bringing
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if now = s.bringing(who); now != nil && now.State == "done" {
			return now
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.t.Fatalf("the ideas were not brought in: %+v", now)
	return nil
}

func (s *stack) upload(who uint64, name string, content []byte) map[string]any {
	s.t.Helper()
	ref, err := s.files.Put(context.Background(), features.LocalTenantID, who, name, "application/octet-stream", bytes.NewReader(content), 1<<26)
	if err != nil {
		s.t.Fatal(err)
	}
	return map[string]any{"id": ref.ID, "name": ref.Name, "size": ref.Size, "contentType": ref.ContentType}
}

func TestImport(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	s.setPage("https://owls.example/night", page{Title: "Owls at night"})
	s.idea(ana, map[string]any{"title": "Lamp oil"})
	shelf := s.catalog(ana, "Shop")
	first := s.idea(ana, map[string]any{"title": "First"})
	s.as(ana, "catalog.put", shelf, map[string]any{"idea": first})

	b := s.give(ana, map[string]any{"text": "# Shop\n- Candles\n    - old paper\n    - beeswax\n- lamp  OIL\n- Bench\n- https://owls.example/night\n- Never mind"})
	if b.State != "ready" || rowTitles(b) != "Candles, Bench, https://owls.example/night, Never mind" || strings.Join(b.There, ",") != "lamp OIL" || b.Known != 1 {
		t.Fatalf("it would make %+v", b)
	}
	if b.Rows[0].Excerpt != "old paper beeswax" || strings.Join(b.Rows[0].Tags, ",") != "Shop" {
		t.Errorf("the first is %+v", b.Rows[0])
	}
	want(t, "before saying yes", s.list(ana, nil), "First, Lamp oil")
	s.refused(bo, "import.make", b.ID, nil, "no import")
	s.refused(owner, "import.discard", b.ID, nil, "no import")
	if s.bringing(bo) != nil || s.bringing(owner) != nil {
		t.Error("someone else reads the list")
	}
	s.refused(ana, "import.make", b.ID, map[string]any{"shelf": s.catalog(bo, "Bo's")}, "that shelf")
	s.as(ana, "import.leave", b.ID, map[string]any{"ids": []string{b.Rows[0].ID, b.Rows[3].ID}})
	s.as(ana, "import.leave", b.ID, map[string]any{"take": []string{b.Rows[0].ID}, "leave": []string{b.Rows[3].ID}})
	if n := s.bringing(ana).Total; n != 3 {
		t.Errorf("%d are to be made", n)
	}
	done := s.bring(ana, b, map[string]any{"shelf": shelf})
	if done.Made != 3 || len(done.Rows) != 0 {
		t.Errorf("done says %+v", done)
	}
	until(t, "the page was read", func() bool { return titles(s.open(ana, shelf).Ideas) == "First, Candles, Bench, Owls at night" })
	if w := s.read(ana, b.Rows[0].ID); w.Body != "- old paper\n- beeswax" || w.State != "loose" || len(w.Catalogs) != 1 {
		t.Errorf("the first is %+v", w)
	}

	// Again: what is there stays as it is now, and only what is new comes
	s.as(ana, "idea.set", b.Rows[0].ID, map[string]any{"body": "mine now"})
	b = s.give(ana, map[string]any{"text": "Candles\nBench\nClock"})
	want(t, "new the second time", rowTitles(b), "Clock")
	s.bring(ana, b, map[string]any{})
	if got := s.list(ana, map[string]any{"loose": true}); !strings.Contains(got, "Clock") || strings.Contains(got, "Bench") {
		t.Errorf("the loose ones are %s", got)
	}
	want(t, "Candles", s.read(ana, func() string {
		for _, i := range s.open(ana, shelf).Ideas {
			if i.Title == "Candles" {
				return i.ID
			}
		}
		return ""
	}()).Body, "mine now")

	// An idea made between the look and the yes is not made again, and a
	// batch sent twice makes nothing twice
	b = s.give(ana, map[string]any{"text": "Rug"})
	s.as(ana, "import.make", b.ID, nil)
	until(t, "the rug is there", func() bool { return s.bringing(ana).State == "done" })
	s.refused(ana, "import.add", b.ID, map[string]any{"ideas": []any{map[string]any{"id": b.Rows[0].ID, "title": "Rug"}}}, "not being brought in")

	// Files
	b = s.give(ana, map[string]any{"file": s.upload(ana, "ideas.csv", []byte("Name,Notes,Price\nTin whistle,plays itself,12\nBench,x,3\n"))})
	want(t, "the sheet", rowTitles(b), "Tin whistle")
	if b.Rows[0].Excerpt != "plays itself Price: 12" || b.Name != "ideas.csv" {
		t.Errorf("the sheet says %+v", b)
	}
	var z bytes.Buffer
	w := zip.NewWriter(&z)
	for name, says := range map[string]string{"notes/Owl.md": "---\ntags: [night]\n---\nWho cooks for you", "notes/owl.png": "\x89PNG"} {
		f, _ := w.Create(name)
		_, _ = f.Write([]byte(says))
	}
	_ = w.Close()
	b = s.give(ana, map[string]any{"file": s.upload(ana, "notes.zip", z.Bytes())})
	if rowTitles(b) != "Owl" || strings.Join(b.Rows[0].Tags, "") != "night" || len(b.Left) != 1 || b.Left[0].Name != "notes/owl.png" {
		t.Errorf("the zip says %+v", b)
	}
	s.as(ana, "import.discard", b.ID, nil)
	if s.bringing(ana) != nil {
		t.Error("the list is still there")
	}
	s.refused(ana, "import.start", fmt.Sprint(features.NewTSID()), map[string]any{"file": s.upload(bo, "theirs.md", []byte("Secret of bo"))}, "you uploaded")
	if b = s.give(ana, map[string]any{"text": "---"}); b.Error != "there was no idea in it" {
		t.Errorf("nothing gave %+v", b)
	}
	s.refused(ana, "import.start", fmt.Sprint(features.NewTSID()), map[string]any{}, "give a list")
	s.refused(ana, "import.start", fmt.Sprint(features.NewTSID()), map[string]any{"file": s.upload(ana, "x.exe", []byte("x"))}, "only a CSV")
	s.night(time.Now().Add(49 * time.Hour))
	if s.bringing(ana) != nil {
		t.Error("an old list is still there")
	}

	// Two people's ideas of one name are two ideas
	other := s.give(bo, map[string]any{"text": "Candles"})
	if rowTitles(other) != "Candles" {
		t.Errorf("bo's list gives %+v", other)
	}
	s.bring(bo, other, map[string]any{})
	want(t, "bo's", s.list(bo, nil), "Candles")

	// Nobody else learns a word of it
	for _, who := range []uint64{owner, bo} {
		for _, e := range []string{"ideaImport", "ideaPerson"} {
			found, _ := data.Find(person(who), s.data, data.Query{Entity: e})
			for _, r := range found.Records {
				if raw, _ := json.Marshal(r); !strings.Contains(string(raw), fmt.Sprintf(`"owner":"%d"`, who)) {
					t.Errorf("%d reads %s", who, raw)
				}
			}
		}
	}
	told := s.traces()
	for _, j := range s.allJobs() {
		raw, _ := json.Marshal(j)
		told = append(told, string(raw))
	}
	for _, run := range told {
		for _, word := range []string{"Candles", "beeswax", "Tin whistle", "cooks", "Never mind"} {
			if strings.Contains(run, word) {
				t.Errorf("an administrator reads %q in %s", word, run)
			}
		}
	}
}

// A long list: 1200 ideas of which one import takes 1000 and the next the
// rest, in the order of the list, no idea twice.
func TestImportMany(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	shelf := s.catalog(ana, "Everything")
	var l []string
	for i := range 1200 {
		l = append(l, fmt.Sprintf("- Idea %d\n    - words of it", i))
	}
	list := map[string]any{"text": strings.Join(l, "\n")}
	start := time.Now()
	b := s.give(ana, list)
	t.Logf("read in %s", time.Since(start))
	if len(b.Rows) != 1000 || b.More != 200 {
		t.Fatalf("%d rows, %d more", len(b.Rows), b.More)
	}
	start = time.Now()
	if d := s.bring(ana, b, map[string]any{"shelf": shelf}); d.Made != 1000 {
		t.Fatalf("%d made", d.Made)
	}
	t.Logf("1000 made in %s", time.Since(start))
	b = s.give(ana, list)
	if len(b.Rows) != 200 || b.Known != 1000 {
		t.Fatalf("the second time %d rows, %d known", len(b.Rows), b.Known)
	}
	s.bring(ana, b, map[string]any{"shelf": shelf})
	got := s.open(ana, shelf).Ideas
	var in []string
	for _, c := range got {
		in = append(in, c.Title)
	}
	if len(in) != 1200 || in[0] != "Idea 0" || in[1199] != "Idea 1199" || !slices.IsSortedFunc(in, func(a, b string) int { return len(a) - len(b) }) {
		t.Errorf("%d are on the shelf, %s to %s", len(in), in[0], in[len(in)-1])
	}
	if b = s.give(ana, list); b.State != "ready" || len(b.Rows) != 0 || b.Known != 1200 {
		t.Errorf("the third time: %s, %d rows, %d known", b.State, len(b.Rows), b.Known)
	}
}
