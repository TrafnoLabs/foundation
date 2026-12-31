package manuscriptapp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	manuscriptapp "github.com/SgtFlame/foundation/backend/features/manuscript/app"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

const (
	guest  = 3
	member = 4
)

func paragraphs(texts ...string) string {
	var blocks []string
	for _, t := range texts {
		blocks = append(blocks, fmt.Sprintf(`{"type":"paragraph","content":[{"type":"text","text":%q}]}`, t))
	}
	return `{"format":1,"doc":{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}}`
}

func (s *stack) file(page string) string {
	return filepath.Join(s.volume, "pages", page+".doc.json")
}

// save writes a page's document as a room's writer does.
func (s *stack) save(page, doc string, by ...uint64) {
	s.t.Helper()
	was, _ := os.ReadFile(s.file(page))
	if err := os.WriteFile(s.file(page), []byte(doc), 0o644); err != nil {
		s.t.Fatal(err)
	}
	s.events.Publish(volumeservice.FileEvent{Op: volumeservice.FileChanged, File: s.file(page), By: by, Was: was})
}

// made runs a tool that makes a page and gives its id.
func (s *stack) made(tool string, in cognition.Values) string {
	s.t.Helper()
	out := s.call("fn-manuscript-"+tool, in)
	id, _ := out["id"].(string)
	if id == "" {
		s.t.Fatalf("%s %v: %v", tool, in, out)
	}
	return id
}

// ask reads one of the app's queries once as someone, into to.
func (s *stack) ask(as features.ServiceArgs, name string, params, to any) string {
	s.t.Helper()
	raw, _ := json.Marshal(params)
	v, _, failed := s.subs.Once(as, name, raw)
	if failed != nil {
		return failed.Message
	}
	b, _ := json.Marshal(v)
	var wrapped map[string]json.RawMessage
	if json.Unmarshal(b, &wrapped) == nil && len(wrapped) == 1 && wrapped["result"] != nil {
		b = wrapped["result"]
	}
	if err := json.Unmarshal(b, to); err != nil {
		s.t.Fatalf("%s gave %s", name, b)
	}
	return ""
}

type section struct {
	ID, Title, Parent, Kind, Status, Synopsis, StoryRank string
	Depth, Words, Total, Number                          int
	InBook                                               bool
}
type outline struct {
	Book     map[string]any
	Words    int
	Outside  int
	Counts   map[string]int
	Sections []section
}

func (s *stack) outline(as features.ServiceArgs, book string) *outline {
	s.t.Helper()
	var o *outline
	if failed := s.ask(as, "manuscript.outline", map[string]any{"book": book}, &o); failed != "" {
		s.t.Fatalf("outline: %s", failed)
	}
	return o
}

func (o *outline) lines() []string {
	out := []string{}
	for _, x := range o.Sections {
		out = append(out, fmt.Sprintf("%s%s %s", strings.Repeat("  ", x.Depth), x.Kind, x.Title))
	}
	return out
}

func (s *stack) record(entity, id string) map[string]any {
	_ = s.p.Settle(context.Background(), features.LocalTenantID, data.Projector)
	r, _, err := data.Get(s.args(), s.data, entity, id)
	if err != nil || r == nil {
		return nil
	}
	raw, _ := json.Marshal(r)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// The manifest names only parts the app holds, and every graph is used.
func TestDocument(t *testing.T) {
	d, err := manuscriptapp.Document()
	if err != nil {
		t.Fatal(err)
	}
	var graphs, need []string
	for _, g := range d.Parts.Graphs {
		graphs = append(graphs, g.ID)
		if g.Graph.Owner != "app:"+manuscriptapp.AppID {
			t.Errorf("graph %s is owned by %q", g.ID, g.Graph.Owner)
		}
	}
	for _, c := range d.Manifest.Commands {
		need = append(need, c.Graph)
	}
	for _, c := range d.Manifest.Queries {
		need = append(need, c.Graph)
	}
	for _, c := range d.Manifest.Tools {
		need = append(need, c.Graph)
	}
	for _, c := range d.Manifest.Triggers {
		need = append(need, c.Graph)
	}
	// the import's jobs, and what they run (forge 81a-3)
	need = append(need, "manuscript-importRead", "manuscript-importHelp", "manuscript-importHelper", "manuscript-importMake", "fn-manuscript-importPages",
		"manuscript-importList", "manuscript-importFetch", "fn-manuscript-importCopy", // a drive's folder (forge 81a-4)
		"manuscript-storyLook", "manuscript-storyFinder", // who is new in a story (forge 81b-1)
		"manuscript-storyCheck", "manuscript-sceneChecker", // what contradicts what (forge 81b-2)
		"manuscript-naming", "manuscript-nameMaker", // names an AI gives (forge 81b-4)
		"manuscript-shareSend", "manuscript-shareNext", // a book in a channel (forge 81n-2)
		"manuscript-replace",                              // words over a whole book (forge 81a-2)
		"manuscript-moveNotes",                            // notes out of the text (forge 81a-7)
		"fn-manuscript-setAi", "fn-manuscript-setFactual") // a person says it, never a model, so it is no tool (forge 81c-1)
	slices.Sort(graphs)
	slices.Sort(need)
	if !slices.Equal(graphs, need) {
		t.Errorf("graphs %v, the manifest names %v", graphs, need)
	}
}

// A graph's file holds its nodes as importing completes them (a *Call graph*
// the signature of the graph it calls), so seeding the app again publishes
// nothing new.
func TestGraphsAreAsImported(t *testing.T) {
	s := newStack(t)
	d, err := manuscriptapp.Document()
	if err != nil {
		t.Fatal(err)
	}
	catalog := cognition.CatalogOf(s.reg)
	graphs := map[string]cognition.Graph{}
	for _, g := range d.Parts.Graphs {
		graphs[g.ID] = g.Graph
	}
	for id, g := range graphs {
		for _, n := range g.Nodes {
			nt, ok := catalog.Type(n.Type)
			if !ok || nt.Normalize == nil {
				continue
			}
			got, err := nt.Normalize(cognition.Normalizing{ServiceArgs: s.args(), Config: n.Config,
				Graph:     func(id string) (cognition.Graph, bool) { g, ok := graphs[id]; return g, ok },
				Signature: func(g cognition.Graph) (in, out []cognition.Pin) { return cognition.SignatureOf(g, catalog.Types) }})
			if err != nil {
				t.Errorf("%s %s: %v", id, n.ID, err)
				continue
			}
			var file bytes.Buffer // the seeder compares them as written, their keys' order too
			_ = json.Compact(&file, n.Config)
			if file.String() != string(got) {
				t.Errorf("%s %s is\n%s\nimported it is\n%s", id, n.ID, file.String(), got)
			}
		}
	}
}

// A series, a book in it, its parts, chapters and scenes made by the tools,
// and pages added in Docs, which the app takes in by itself.
func TestBookTree(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	series := s.made("createSeries", cognition.Values{"title": "Two Harbours", "volume": volumeID, "genre": "fantasy"})
	book := s.made("createBook", cognition.Values{"title": "The Salt Road", "series": series, "author": "A. Writer", "target": 90000.0})
	if p := s.record("docsProject", series); str(p["kind"]) != "fantasy" {
		t.Errorf("the series' writing project: %v", p)
	}
	if p := s.record("docsProject", book); p != nil {
		t.Errorf("a book in a series has a project of its own: %v", p)
	}
	one := s.made("createSection", cognition.Values{"parent": book, "title": "One"})
	three := s.made("createSection", cognition.Values{"parent": book, "title": "Three"})
	two := s.made("createSection", cognition.Values{"parent": book, "title": "Two", "after": one, "synopsis": "They reach the harbour."})
	s.made("createSection", cognition.Values{"parent": two, "title": "The quay", "markdown": "Salt, tar and rope."})
	s.made("createSection", cognition.Values{"parent": book, "title": "For my mother", "kind": "matter"})
	// Added in Docs: the app makes its section
	inDocs := s.call("fn-docs-createPage", cognition.Values{"volume": volumeID, "parent": three, "title": "Written in Docs", "markdown": "Four words are here."})
	until(t, "the page added in Docs has its section", func() bool { return str(s.record("msSection", str(inDocs["id"]))["book"]) == book })
	want := []string{"chapter One", "chapter Two", "  scene The quay", "chapter Three", "  scene Written in Docs", "matter For my mother"}
	o := s.outline(s.args(), book)
	if !slices.Equal(o.lines(), want) {
		t.Fatalf("outline %q, want %q", o.lines(), want)
	}
	if o.Words != 8 || o.Counts["chapter"] != 3 || o.Counts["scene"] != 2 || o.Sections[1].Total != 4 || o.Sections[1].Synopsis != "They reach the harbour." || o.Sections[3].Number != 3 {
		t.Errorf("counts: %+v", o)
	}
	// Left out of the printed book, with all under it
	s.do("manuscript.section.set", three, map[string]any{"export": false})
	if o = s.outline(s.args(), book); o.Words != 4 || o.Outside != 4 || o.Sections[4].InBook || o.Sections[3].Total != 4 {
		t.Errorf("with a chapter left out: %+v", o)
	}
	// The shelf
	var shelf struct {
		Series []map[string]any
		Books  []map[string]any
	}
	if failed := s.ask(s.args(), "manuscript.books", map[string]any{}, &shelf); failed != "" {
		t.Fatal(failed)
	}
	if len(shelf.Series) != 1 || len(shelf.Books) != 1 || shelf.Books[0]["series"] != series || shelf.Books[0]["title"] != "The Salt Road" || fmt.Sprint(shelf.Books[0]["words"]) != "4" {
		t.Errorf("the shelf: %+v", shelf)
	}
	// What cannot be
	for _, bad := range []struct{ cmd, page string }{{"book", series}, {"series", book}, {"book", one}, {"series", one}, {"section", book}, {"section", series}, {"section", "nothing"}} {
		if res := s.try("manuscript."+bad.cmd+".set", bad.page, map[string]any{}); res.Common.Code < 300 {
			t.Errorf("%s.set on %s was taken", bad.cmd, bad.page)
		}
	}
	// A page trashed in Docs leaves the outline, and comes back with what
	// was said about it
	s.do("docs.page.trash", two, map[string]any{})
	until(t, "the section knows it is in the trash", func() bool { return s.record("msSection", two)["trashed"] == true })
	if o = s.outline(s.args(), book); len(o.Sections) != 4 {
		t.Errorf("after a chapter was trashed: %q", o.lines())
	}
	s.do("docs.page.restore", two, map[string]any{})
	if o = s.outline(s.args(), book); len(o.Sections) != 6 {
		t.Errorf("after it was restored: %q", o.lines())
	}
	// The book itself trashed leaves the shelf
	s.do("docs.page.trash", book, map[string]any{})
	until(t, "the book leaves the shelf", func() bool {
		shelf.Books = nil
		s.ask(s.args(), "manuscript.books", map[string]any{}, &shelf)
		return len(shelf.Books) == 0
	})
}

// Pages that were in Docs before become a book: every page under it, and
// one moved to another book goes with everything under it.
func TestPagesBecomeABook(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	page := func(parent, title string) string {
		return str(s.call("fn-docs-createPage", cognition.Values{"volume": volumeID, "parent": parent, "title": title})["id"])
	}
	draft := page("", "Old draft")
	ch := page(draft, "Chapter 1")
	sc := page(ch, "Scene 1")
	s.do("manuscript.book.set", draft, map[string]any{"settled": true, "storyNumber": 2})
	until(t, "its pages are sections", func() bool {
		return str(s.record("msSection", sc)["kind"]) == "scene" && s.record("msSection", ch) != nil
	})
	if r := s.record("msSection", ch); str(r["kind"]) != "chapter" || str(r["book"]) != draft {
		t.Errorf("the chapter: %v", r)
	}
	other := s.made("createBook", cognition.Values{"title": "Another", "volume": volumeID})
	if s.record("docsProject", other) == nil {
		t.Error("a book in no series has no writing project")
	}
	last := s.made("createSection", cognition.Values{"parent": other, "title": "Its own"})
	s.do("manuscript.section.set", sc, map[string]any{"synopsis": "Kept."})
	s.do("docs.page.move", ch, map[string]any{"parent": other, "after": last})
	until(t, "both went to the other book", func() bool {
		return str(s.record("msSection", ch)["book"]) == other && str(s.record("msSection", sc)["book"]) == other
	})
	if r := s.record("msSection", sc); str(r["synopsis"]) != "Kept." || str(r["storyRank"]) <= str(s.record("msSection", last)["storyRank"]) {
		t.Errorf("the moved scene: %v", r)
	}
	// Out of any book: what was said is kept, and it is in no outline
	s.do("docs.page.move", sc, map[string]any{})
	until(t, "the scene is in no book", func() bool { return str(s.record("msSection", sc)["book"]) == "" })
	if r := s.record("msSection", sc); str(r["synopsis"]) != "Kept." {
		t.Errorf("the scene moved out: %v", r)
	}
}

// Scenes are put in the order things happen, whatever order they are told in.
func TestStoryOrder(t *testing.T) {
	s := newStack(t)
	book := s.made("createBook", cognition.Values{"title": "B", "volume": volumeID})
	ids := map[string]string{}
	for _, n := range []string{"a", "b", "c", "d"} {
		ids[n] = s.made("createSection", cognition.Values{"parent": book, "title": n})
	}
	order := func() string {
		o := s.outline(s.args(), book)
		slices.SortFunc(o.Sections, func(a, b section) int { return strings.Compare(a.StoryRank, b.StoryRank) })
		out := ""
		for _, x := range o.Sections {
			out += x.Title
		}
		return out
	}
	for _, step := range []struct {
		move string
		args map[string]any
		want string
	}{
		{"d", map[string]any{"before": ids["a"]}, "dabc"},
		{"a", map[string]any{"after": ids["b"]}, "dbac"},
		{"d", map[string]any{}, "bacd"},
		{"c", map[string]any{"before": ids["a"]}, "bcad"},
	} {
		s.do("manuscript.section.place", ids[step.move], step.args)
		if got := order(); got != step.want {
			t.Fatalf("%s %v: story order %s, want %s", step.move, step.args, got, step.want)
		}
	}
	if got := strings.Join(s.outline(s.args(), book).lines(), " "); got != "chapter a chapter b chapter c chapter d" {
		t.Errorf("the book's own order changed: %s", got)
	}
	if res := s.try("manuscript.section.place", ids["a"], map[string]any{"after": "elsewhere"}); res.Common.Code < 300 {
		t.Error("placed after a page of no book")
	}
}

// Split at any place and merged again, a scene is as it was, its comments on
// their pages, and nobody is said to have written the words that moved.
func TestSplitAndMerge(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "B", "volume": volumeID})
	scene := s.made("createSection", cognition.Values{"parent": book, "title": "The quay", "synopsis": "They land.", "status": "drafted"})
	after := s.made("createSection", cognition.Values{"parent": book, "title": "After"})
	s.save(scene, paragraphs("The boat came in at dusk.", "She stepped onto the quay and looked back once.", "Nobody followed."), owner)
	until(t, "its words are counted", func() bool { return s.outline(s.args(), book).Words == 17 })
	day := func() int {
		var days []map[string]any
		s.ask(s.args(), "manuscript.days", map[string]any{"book": book}, &days)
		if len(days) == 0 {
			return 0
		}
		return int(days[0]["words"].(float64))
	}
	s.save(scene, paragraphs("The boat came in at dusk.", "She stepped onto the quay and looked back once.", "Nobody followed her there."), owner)
	until(t, "the day has every word added", func() bool { return day() == 19 })
	comment := func(id, quote string) {
		s.do("docs.comment.add", id, map[string]any{"page": scene, "body": "Note", "quote": quote, "anchor": "x"})
	}
	comment("c1", "came in at dusk")
	comment("c2", "Nobody followed")
	before, _ := os.ReadFile(s.file(scene))

	// Not where the caller thinks, nothing happens
	if out := s.call("fn-manuscript-splitSection", cognition.Values{"page": scene, "block": 1.0, "offset": 26.0, "before": "somewhere else"}); str(out["error"]) == "" {
		t.Fatalf("split at the wrong place: %v", out)
	}
	if n := len(s.outline(s.args(), book).Sections); n != 2 {
		t.Fatalf("a refused split left %d sections", n)
	}

	half := s.made("splitSection", cognition.Values{"page": scene, "block": 1.0, "offset": 25.0, "before": "onto the quay"})
	o := s.outline(s.args(), book)
	if got, want := o.lines(), []string{"chapter The quay", "chapter The quay (2)", "chapter After"}; !slices.Equal(got, want) {
		t.Fatalf("after the split %q", got)
	}
	head, _ := os.ReadFile(s.file(scene))
	tail, _ := os.ReadFile(s.file(half))
	if !strings.Contains(string(head), "onto the quay") || strings.Contains(string(head), "looked back") || !strings.Contains(string(tail), "and looked back once.") || !strings.Contains(string(tail), "Nobody") {
		t.Fatalf("the halves:\n%s\n%s", head, tail)
	}
	if r := s.record("msSection", half); str(r["status"]) != "drafted" || str(r["splitFrom"]) != scene || str(r["seam"]) == "" {
		t.Errorf("the new section: %v", r)
	}
	if str(s.record("docsComment", "c1")["page"]) != scene || str(s.record("docsComment", "c2")["page"]) != half {
		t.Error("the comments are not with their text")
	}
	if a, b, c := s.record("msSection", scene), s.record("msSection", half), s.record("msSection", after); !(str(a["storyRank"]) < str(b["storyRank"]) && str(b["storyRank"]) < str(c["storyRank"])) {
		t.Errorf("story order %v %v %v", a["storyRank"], b["storyRank"], c["storyRank"])
	}
	until(t, "the first half is counted again", func() bool { return s.outline(s.args(), book).Words == 19 })

	s.made("mergeSection", cognition.Values{"page": scene})
	back, _ := os.ReadFile(s.file(scene))
	var x, y any
	_ = json.Unmarshal(before, &x)
	_ = json.Unmarshal(back, &y)
	if !reflect.DeepEqual(x, y) {
		t.Errorf("split and merged:\n%s\nwas\n%s", back, before)
	}
	if str(s.record("docsComment", "c2")["page"]) != scene || s.record("docsPage", half)["trashedAt"] == nil {
		t.Error("the second half is not in the trash, or kept its comment")
	}
	until(t, "the merge is counted", func() bool {
		return s.outline(s.args(), book).Words == 19 && s.record("msSection", scene)["carried"] == nil
	})
	time.Sleep(500 * time.Millisecond)
	if got := day(); got != 19 {
		t.Errorf("the day has %d words after moving them about, want 19", got)
	}
	if r := s.record("msSection", scene); str(r["synopsis"]) != "They land." {
		t.Errorf("synopsis %q", r["synopsis"])
	}
	// A page with pages under it is neither split nor merged
	s.made("createSection", cognition.Values{"parent": scene, "title": "Under"})
	for _, tool := range []string{"splitSection", "mergeSection"} {
		if out := s.call("fn-manuscript-"+tool, cognition.Values{"page": scene, "block": 1.0}); str(out["error"]) == "" {
			t.Errorf("%s of a page with pages under it: %v", tool, out)
		}
	}
}

// A day's words are each person's own, on the day it is where they are,
// and one change is counted once.
func TestDays(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "B", "volume": volumeID})
	scene := s.made("createSection", cognition.Values{"parent": book, "title": "S"})
	credit := map[string]any{"user": "1", "book": book, "date": "2026-01-02", "words": 10, "seq": "77"}
	if res := s.try("manuscript.day.credit", "1_"+book+"_2026-01-02", credit); res.Common.Code < 300 {
		t.Error("a person counted words for themselves")
	}
	app := features.ServiceArgs{Ctx: context.Background(), Principal: features.AppPrincipal(features.LocalTenantID, manuscriptapp.AppID)}
	for range 2 {
		if res := s.tryAs(app, "manuscript.day.credit", "1_"+book+"_2026-01-02", credit); res.Common.Code >= 300 {
			t.Fatal(res.Common.Message, res.Problems)
		}
	}
	if r := s.record("msDay", "1_"+book+"_2026-01-02"); fmt.Sprint(r["words"]) != "10" {
		t.Errorf("counted twice: %v", r)
	}
	// Kiritimati is 14 hours ahead of UTC: its day is not always UTC's
	zone, err := time.LoadLocation("Pacific/Kiritimati")
	if err != nil {
		t.Skip(err)
	}
	s.do("people.zone.set", "1", map[string]any{"zone": zone.String()})
	s.save(scene, paragraphs("One two three."), owner)
	until(t, "the first save is counted", func() bool { return s.outline(s.args(), book).Words == 3 })
	s.save(scene, paragraphs("One two three four five."), owner, member)
	type entry struct {
		Date  string
		Words int
	}
	mine := func(who uint64) []entry {
		var out []entry
		if failed := s.ask(person(who), "manuscript.days", map[string]any{"from": "2026-02-01"}, &out); failed != "" {
			t.Fatal(failed)
		}
		return out
	}
	until(t, "both wrote today", func() bool { return len(mine(owner)) == 1 && len(mine(member)) == 1 })
	until(t, "each has their share", func() bool { return mine(owner)[0].Words == 4 && mine(member)[0].Words == 1 })
	if got, want := mine(owner)[0].Date, time.Now().In(zone).Format("2006-01-02"); got != want {
		t.Errorf("the day is %s, want %s", got, want)
	}
	if got, want := mine(member)[0].Date, time.Now().UTC().Format("2006-01-02"); got != want {
		t.Errorf("without a zone the day is %s, want %s", got, want)
	}
}

// Who Docs lets reach the page reaches what is said about it, and nobody
// else learns anything, by query, record or tool.
func TestAccessIsDocs(t *testing.T) {
	s := newStack(t)
	book := s.made("createBook", cognition.Values{"title": "Secret", "volume": volumeID})
	ch := s.made("createSection", cognition.Values{"parent": book, "title": "One", "synopsis": "The butler did it."})
	nothing := func(who uint64) {
		t.Helper()
		if o := s.outline(person(who), book); o != nil {
			t.Errorf("%d reads the outline: %+v", who, o)
		}
		var shelf struct{ Books []any }
		if failed := s.ask(person(who), "manuscript.books", map[string]any{}, &shelf); failed != "" || len(shelf.Books) != 0 {
			t.Errorf("%d's shelf: %v %s", who, shelf.Books, failed)
		}
		var found struct{ Records []any }
		s.ask(person(who), "records.find", map[string]any{"entity": "msSection"}, &found)
		if len(found.Records) != 0 {
			t.Errorf("%d finds %v", who, found.Records)
		}
		if res := s.tryAs(person(who), "manuscript.section.set", ch, map[string]any{"status": "done"}); res.Common.Code < 300 {
			t.Errorf("%d changed it", who)
		}
	}
	nothing(member)
	s.share(guest, "pageGuest", book)
	s.share(member, "pageMember", book)
	if o := s.outline(person(guest), book); o == nil || len(o.Sections) != 1 || o.Book["access"] != "read" {
		t.Errorf("shared to read: %+v", o)
	}
	if res := s.tryAs(person(guest), "manuscript.section.set", ch, map[string]any{"status": "done"}); res.Common.Code < 300 {
		t.Error("a reader changed it")
	}
	if res := s.tryAs(person(member), "manuscript.section.set", ch, map[string]any{"status": "done"}); res.Common.Code >= 300 {
		t.Errorf("a member of the page may not change it: %s %v", res.Common.Message, res.Problems)
	}
	// never past the app's own commands
	if res := s.tryAs(person(member), "record.update", ch, map[string]any{"entity": "msSection", "set": map[string]any{"book": "other"}}); res.Common.Code < 300 {
		t.Error("the record was changed by hand")
	}
	nothing(9)
}

// Two people moving a book of 120 scenes about at once end with one order,
// the same in the outline as in Docs' own tree.
func TestManyScenesMoved(t *testing.T) {
	s := newStack(t)
	book := s.made("createBook", cognition.Values{"title": "Long", "volume": volumeID})
	var chapters, scenes []string
	for c := range 12 {
		ch := s.made("createSection", cognition.Values{"parent": book, "title": fmt.Sprintf("C%d", c)})
		chapters = append(chapters, ch)
		for n := range 10 {
			scenes = append(scenes, s.made("createSection", cognition.Values{"parent": ch, "title": fmt.Sprintf("S%d.%d", c, n)}))
		}
	}
	done := make(chan struct{})
	for w := range 2 {
		go func() {
			defer func() { done <- struct{}{} }()
			r := rand.New(rand.NewSource(int64(w)))
			for range 60 {
				// a move that conflicts too often may be refused; the tree is
				// what is checked
				s.try("docs.page.move", scenes[r.Intn(len(scenes))], map[string]any{"parent": chapters[r.Intn(len(chapters))]})
			}
		}()
	}
	<-done
	<-done
	_ = s.p.Settle(context.Background(), features.LocalTenantID, data.Projector)
	var tree []string
	level := func(parent string) []map[string]any {
		var out []map[string]any
		if failed := s.ask(s.args(), "docs.tree", map[string]any{"volume": volumeID, "parent": parent}, &out); failed != "" {
			t.Fatal(failed)
		}
		return out
	}
	for _, c := range level(book) {
		tree = append(tree, str(c["_id"]))
		for _, x := range level(str(c["_id"])) {
			tree = append(tree, str(x["_id"]))
		}
	}
	var got []string
	for _, x := range s.outline(s.args(), book).Sections {
		got = append(got, x.ID)
	}
	if len(got) != 132 || !slices.Equal(got, tree) {
		t.Errorf("%d in the outline, %d in Docs, the same order: %v", len(got), len(tree), slices.Equal(got, tree))
	}
}
