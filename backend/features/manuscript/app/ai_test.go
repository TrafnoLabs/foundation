package manuscriptapp_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	docstools "github.com/SgtFlame/foundation/backend/features/docs/tools"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// ai is what an AI may do with a page's book, as someone reads it.
func (s *stack) ai(as features.ServiceArgs, page string) *story.AIView {
	s.t.Helper()
	var v *story.AIView
	if msg := s.ask(as, story.AIQuery, map[string]any{"page": page}, &v); msg != "" {
		s.t.Fatalf("what an AI may do with %s: %s", page, msg)
	}
	return v
}

// closed are the ids of the Volumes closed to AI.
func (s *stack) closed() map[uint64]bool {
	return volumeservice.ClosedVolumes(kbservice.TenantRoot(s.root, features.LocalTenantID))
}

func (s *stack) setAI(as features.ServiceArgs, page, ai string) string {
	s.t.Helper()
	return str(s.callAs(as, "fn-manuscript-setAi", cognition.Values{"page": page, "ai": ai})["error"])
}

// A book gets a Volume of its own, and what an AI may do with it is chosen
// when it is made or after; off closes the Volume.
func TestWhatAnAIMayDo(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "The Salt Road"})
	volume := str(s.record("docsPage", book)["volume"])
	if volume == "" || volume == volumeID {
		t.Fatalf("the book is in the Library %q", volume)
	}
	if v := s.ai(s.args(), book); v == nil || v.AI != story.AIAdvise || v.Project != book || v.Series || !v.Write || v.Beside != "" {
		t.Fatalf("a new book: %+v", v)
	}
	if v := s.ai(person(guest), book); v != nil {
		t.Errorf("someone who may not read it is told %+v", v)
	}

	hidden := s.made("createBook", cognition.Values{"title": "The Salt Road", "ai": "off"})
	other := str(s.record("docsPage", hidden)["volume"])
	id, _ := strconv.ParseUint(other, 10, 64)
	_, err := os.Stat(filepath.Join(kbservice.TenantRoot(s.root, features.LocalTenantID), "Books", "The Salt Road 2", "pages", hidden+".doc.json"))
	if other == volume || err != nil || !s.closed()[id] {
		t.Errorf("a book off from the start is in %q (%v), and %v are closed", other, err, s.closed())
	}
	scene := s.made("createSection", cognition.Values{"parent": hidden, "title": "One", "markdown": "Salt, tar and rope."})
	if v := s.ai(s.args(), scene); v == nil || v.AI != story.AIOff || v.Project != hidden {
		t.Errorf("a scene of it: %+v", v)
	}

	// Turned on, then off again; the project says it too
	if why := s.setAI(s.args(), scene, "draft"); why != "" {
		t.Fatal(why)
	}
	if v, p := s.ai(s.args(), scene), s.record("docsProject", hidden); v.AI != story.AIDraft || p["draft"] != true || str(p["ai"]) != "draft" || len(s.closed()) != 0 {
		t.Errorf("draft too: %+v %v %v", v, p, s.closed())
	}
	if why := s.setAI(s.args(), scene, "off"); why != "" {
		t.Fatal(why)
	}
	if v, p := s.ai(s.args(), scene), s.record("docsProject", hidden); v.AI != story.AIOff || p["draft"] != false || str(p["ai"]) != "off" || len(s.closed()) != 1 {
		t.Errorf("off again: %+v %v %v", v, p, s.closed())
	}
	// draft set in Docs keeps the two together
	s.do("docs.project.set", book, map[string]any{"draft": true})
	if v, p := s.ai(s.args(), book), s.record("docsProject", book); v.AI != story.AIDraft || str(p["ai"]) != "draft" {
		t.Errorf("draft in Docs: %+v %v", v, p)
	}

	// A series' books share its Volume, and what is said for one holds for all
	series := s.made("createSeries", cognition.Values{"title": "Two Harbours", "ai": "off"})
	first := s.made("createBook", cognition.Values{"title": "One", "series": series})
	if v := s.ai(s.args(), first); v.AI != story.AIOff || !v.Series || v.Project != series {
		t.Errorf("a book of a series that is off: %+v", v)
	}

	// Beside other things it cannot be off alone
	s.made("createBook", cognition.Values{"title": "Shared", "volume": volumeID})
	beside := s.made("createBook", cognition.Values{"title": "Beside", "volume": volumeID})
	if v := s.ai(s.args(), beside); v.Beside != "“Shared”" {
		t.Errorf("beside: %+v", v)
	}
	if why := s.setAI(s.args(), beside, "off"); !strings.Contains(why, "“Shared”") {
		t.Errorf("turned off beside another: %q", why)
	}
	if out := s.call("fn-manuscript-createBook", cognition.Values{"title": "No", "volume": volumeID, "ai": "off"}); !strings.Contains(str(out["error"]), "Library of its own") {
		t.Errorf("off in a shared Library: %v", out)
	}
	// Only a person says it, and only one who may write there
	if why := s.setAI(features.ServiceArgs{Ctx: t.Context(), Principal: features.AppPrincipal(features.LocalTenantID, "manuscript")}, hidden, "draft"); !strings.Contains(why, "only a person") {
		t.Errorf("an app turned it on: %q", why)
	}
	if why := s.setAI(person(guest), hidden, "draft"); why == "" || len(s.closed()) != 2 {
		t.Errorf("a guest turned it on: %q %v", why, s.closed())
	}
}

// No tool gives a model a word of a book that is off, and nothing an AI
// writes goes into it; advise mends and drafts nothing new.
func TestToolsKeepOut(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	s.rooms()
	off := s.made("createBook", cognition.Values{"title": "Sealed", "ai": "off"})
	shut := s.made("createSection", cognition.Values{"parent": off, "title": "The hidden quay", "markdown": "Salt, tar and rope."})
	on := s.made("createBook", cognition.Values{"title": "Open"})
	if shutTo := data.ClosedRefs(s.args(), s.data, []data.Ref{{Entity: "docsPage", ID: shut}, {Entity: "msBook", ID: off}, {Entity: "docsPage", ID: on}, {Entity: "nothing", ID: "1"}}); !slices.Equal(shutTo, []bool{true, true, false, false}) {
		t.Errorf("which are closed to AI: %v", shutTo)
	}
	open := s.made("createSection", cognition.Values{"parent": on, "title": "The quay", "markdown": "She waited at the gate."})
	d := docstools.Deps{Root: s.root, Records: s.data, Collab: s.collab}
	call := tools.Call{ServiceArgs: s.args()}

	if _, err := docstools.Suggest(call, d, shut, []docstools.SuggestItem{{Find: "tar", Replace: "pitch"}}); err == nil || !strings.Contains(err.Error(), "closed to AI") {
		t.Errorf("suggested in a book that is off: %v", err)
	}
	long := strings.Repeat("The tide went out and nobody came. ", 20)
	if _, err := docstools.Suggest(call, d, open, []docstools.SuggestItem{{Markdown: long}}); err == nil || !strings.Contains(err.Error(), "Draft too") {
		t.Errorf("advise drafted a scene: %v", err)
	}
	if _, err := docstools.Suggest(call, d, open, []docstools.SuggestItem{{Find: "She waited at the gate.", Replace: "At the gate, she waited."}}); err != nil {
		t.Errorf("advise mended a sentence: %v", err)
	}
	if why := s.setAI(s.args(), open, "draft"); why != "" {
		t.Fatal(why)
	}
	if _, err := docstools.Suggest(call, d, open, []docstools.SuggestItem{{Markdown: long}}); err != nil {
		t.Errorf("draft too refused a scene: %v", err)
	}

	// What a run reads of it closes every model to the run
	for page, want := range map[string]bool{shut: true, open: false} {
		ctx, held := dataclass.With(t.Context())
		args := s.args()
		args.Ctx = ctx
		for _, q := range []struct {
			name   string
			params map[string]any
		}{{"records.get", map[string]any{"entity": "docsPage", "id": page}}, {"records.find", map[string]any{"entity": "docsPage", "where": map[string]any{"_id": page}, "fields": []string{"title"}}}} {
			var got any
			if msg := s.ask(args, q.name, q.params, &got); msg != "" {
				t.Fatalf("%s: %s", q.name, msg)
			}
			if held.Set().Has(dataclass.Closed) != want {
				t.Errorf("%s of %s: held %v", q.name, page, held.Set())
			}
		}
	}
}

// Files brought in for a book that is off are read by no model.
func TestImportClosedToAI(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	id := s.made("startImport", cognition.Values{"files": []any{s.upload(owner, "Sealed.txt", []byte("Chapter One\n\nSalt, tar and rope.\n\nChapter Two\n\nIt ended."))}, "seriesTitle": "Sealed Books", "ai": "off"})
	r := s.settled(id, "ready", "failed")
	if rec := s.record("msImport", id); r.State != "ready" || rec["closedToAi"] != true || str(rec["ai"]) != "off" || str(rec["volume"]) != "" {
		t.Fatalf("an import that is off: %+v %v", r, rec)
	}
	for _, tool := range []string{"helpImport", "readImport", "checkImportPlan"} {
		out := s.call("fn-manuscript-"+tool, cognition.Values{"import": id, "file": "f1", "plan": map[string]any{}})
		if !strings.Contains(str(out["error"]), "AI is off") {
			t.Errorf("%s: %v", tool, out)
		}
	}
	s.made("makeImport", cognition.Values{"import": id})
	if r = s.settled(id, "done", "failed"); r.State != "done" {
		t.Fatalf("made: %+v", r)
	}
	if v := s.ai(s.args(), r.Books[0].ID); v == nil || v.AI != story.AIOff || !v.Series || len(s.closed()) != 1 {
		t.Errorf("the books made: %+v %v", v, s.closed())
	}
	book := s.outline(s.args(), r.Books[0].ID).Sections[0].ID // a chapter with text
	// A page of a book that is off is not copied where an AI may read it
	id = s.made("startImport", cognition.Values{"pages": []any{book}, "volume": volumeID})
	if r = s.settled(id, "ready", "failed"); r.State != "failed" || !strings.Contains(r.Error, "AI is off") {
		t.Errorf("into an open Library: %+v", r)
	}
	id = s.made("startImport", cognition.Values{"pages": []any{book}})
	if r = s.settled(id, "ready", "failed"); r.State != "ready" || str(s.record("msImport", id)["ai"]) != "off" {
		t.Errorf("into a Library of its own: %+v %v", r, s.record("msImport", id))
	}
}
