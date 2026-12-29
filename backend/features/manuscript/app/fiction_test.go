package manuscriptapp_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	chronicletools "github.com/SgtFlame/foundation/backend/features/chronicle/tools"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	kbtools "github.com/SgtFlame/foundation/backend/features/kb/tools"
	"github.com/SgtFlame/foundation/backend/features/manuscript/companion"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/retrievaltest"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
)

// A novel and a note that say the same are told apart (forge 77g-8): the
// story is left out of what a model finds until its book is named or the
// work is done inside it, and it says that it is one.
func TestFictionIsNoFact(t *testing.T) {
	s := newStack(t)
	found := retrievaltest.Contribute(s.reg, s.root)
	s.retrieval = retrievaltest.Service(s.reg, nil)
	kbtools.Contribute(s.reg, func() kbtools.Deps { return kbtools.Deps{Root: s.root, Retrieval: s.retrieval} })
	chronicletools.Contribute(s.reg, func() chronicletools.Deps {
		return chronicletools.Deps{Retrieval: s.retrieval, Entries: s.entries}
	})
	docs.ContributeSearch(s.reg, func() docs.Deps { return docs.Deps{Root: s.root, Volumes: s.volumes, Records: s.data} })
	storyDeps := func() story.Deps {
		return story.Deps{Docs: docs.Deps{Root: s.root, Volumes: s.volumes, Records: s.data}}
	}
	fiction.Set(story.Teller(storyDeps))
	chronicle.SetProjectAccess(func(ctx context.Context, p features.Principal) []chronicle.ProjectGrant {
		return docs.ProjectAccess(ctx, s.data, p)
	})
	t.Cleanup(func() { fiction.Set(nil); chronicle.SetProjectAccess(nil) })
	me := s.args()

	write := func(ai, title, text, who string) (book, scene, entry string) {
		book = s.made("createBook", cognition.Values{"title": title, "ai": ai})
		scene = s.made("createSection", cognition.Values{"parent": book, "title": "The fire", "markdown": text})
		entry = s.entry(book, "place", who, `{}`)
		n, _ := strconv.ParseUint(str(s.record("docsPage", book)["volume"]), 10, 64)
		found.Library.Add(n, "Books/"+title+"/pages/"+scene+".doc.json", text)
		id, _ := strconv.ParseUint(entry, 10, 64)
		_ = found.Memory.Put(t.Context(), chronicle.Row{EntryID: id, TenantID: me.Principal.TenantID, OwnerID: owner, Title: who, Text: "The harbour of " + title, Scope: chronicle.ScopeProject + book, Hash: entry})
		return book, scene, entry
	}
	novel, scene, entry := write("advise", "The Salt Road", "The harbour burned on Tuesday, said Ada.", "Saltmouth")
	_, _, _ = write("advise", "Low Water", "The harbour burned before Ada was born.", "Lowmouth")
	_, shut, _ := write("off", "Underharbour", "The harbour burned and Zanthe laughed.", "Drownmouth")
	n, _ := strconv.ParseUint(volumeID, 10, 64)
	found.Library.Add(n, "veritas/news.md", "The harbour burned on Tuesday, said the news.")
	_ = found.Memory.Put(t.Context(), chronicle.Row{EntryID: 77, TenantID: me.Principal.TenantID, OwnerID: owner, Title: "My harbour", Text: "I keep a boat in the harbour.", Hash: "x"})

	ask := func(what, tool string, args map[string]any, has, not []string) {
		t.Helper()
		got, _, err := s.use(me, tool, args)
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
		wants(t, what, got, has, append(not, "Zanthe", "Underharbour", "Drownmouth"))
	}
	mark := "(fiction, from “The Salt Road”)"
	ask("a question", "kb.search", map[string]any{"query": "harbour burned"}, []string{"said the news", fiction.NotSearched}, []string{"Ada", "Salt Road", "fiction, from"})
	ask("a question of memory", "chronicle.search", map[string]any{"query": "harbour"}, []string{"My harbour", fiction.NotSearched}, []string{"Saltmouth", "Lowmouth"})
	ask("the book named", "kb.search", map[string]any{"query": "harbour burned", "book": "salt road"}, []string{"said Ada", mark, "Never give them as a fact"}, []string{"said the news", "was born", fiction.NotSearched})
	ask("the book named by its id", "kb.search", map[string]any{"query": "harbour burned", "book": novel}, []string{"said Ada", mark}, []string{"said the news"})
	ask("its bible", "chronicle.search", map[string]any{"query": "harbour", "book": "“The Salt Road”"}, []string{"Saltmouth " + mark}, []string{"My harbour", "Lowmouth"})
	ask("its pages", "docs.search", map[string]any{"query": "harbour burned", "book": "The Salt Road"}, []string{"said Ada", mark}, []string{"was born"})
	ask("a page read", "docs.read", map[string]any{"page": scene}, []string{"said Ada", mark, "This is from the story"}, nil)
	ask("an entry read", "chronicle.getEntry", map[string]any{"id": entry}, []string{"Saltmouth " + mark}, nil)
	for _, name := range []string{"Underharbour", "No Such Book"} { // closed is told as missing is
		if _, _, err := s.use(me, "kb.search", map[string]any{"query": "harbour", "book": name}); err == nil || !strings.Contains(err.Error(), "there is no book of that name") {
			t.Errorf("%s: %v", name, err)
		}
	}

	// So is what else is kept in the book's own Volume, which is no page
	own, _ := strconv.ParseUint(str(s.record("docsPage", novel)["volume"]), 10, 64)
	found.Library.Add(own, "Books/The Salt Road/plan.docx", "Plan: the harbour burned by Dorrin.")
	ask("a question beside a plan", "kb.search", map[string]any{"query": "harbour burned plan"}, []string{"said the news"}, []string{"Dorrin"})
	ask("the plan", "kb.search", map[string]any{"query": "harbour burned plan", "book": novel}, []string{"by Dorrin", "plan.docx " + mark}, nil)

	// Inside one, and with a switch of the reader's own
	in := me
	inside := &fiction.Inside{}
	in.Ctx = retrieval.WithScope(me.Context(), retrieval.Scope{Inside: inside})
	inside.Add(fiction.Work{Project: novel}.Scope())
	got, _, _ := s.use(in, "kb.search", map[string]any{"query": "harbour burned"})
	wants(t, "inside the book", got, []string{"said Ada", mark, "said the news"}, []string{"was born", "Zanthe", "Low Water"})
	in.Ctx = retrieval.WithScope(me.Context(), retrieval.Scope{Fiction: fiction.Rule{Never: []string{"project:" + novel}}})
	if got, cited, err := s.use(in, "kb.search", map[string]any{"query": "harbour burned", "book": novel}); err != nil || len(cited) != 0 {
		t.Errorf("a book switched off for this workspace is found: %v %s", err, got)
	}
	// A person's own search finds all of it, and says which is which
	mine := s.retrieval.Retrieve(retrievalservice.RetrieveArgs{ServiceArgs: me, Query: "harbour burned", TopK: 9, Sources: []string{"library"}, Closed: true})
	if len(mine.Segments) != 5 || slices.Contains(mine.Notes, fiction.NotSearched) {
		t.Errorf("a person's own search gives %d, %v", len(mine.Segments), mine.Notes)
	}
	// The companion searches its story as before
	ask("the companion", companion.SearchID, map[string]any{"query": "harbour burned", "at": scene}, []string{"said Ada"}, []string{"said the news", "was born"})

	// Its author says it is true: it is found as a note is, and back again
	if v := s.ai(me, scene); !v.Fiction || v.Project != novel {
		t.Fatalf("a new book: %+v", v)
	}
	set := func(factual bool) {
		t.Helper()
		if out := s.call("fn-manuscript-setFactual", cognition.Values{"project": novel, "factual": factual}); str(out["error"]) != "" {
			t.Fatal(out)
		}
		until(t, "it is kept", func() bool { return s.ai(me, novel).Fiction == !factual })
	}
	set(true)
	ask("a memoir", "kb.search", map[string]any{"query": "harbour burned"}, []string{"said Ada", "said the news"}, []string{"fiction, from", "was born"})
	ask("a memoir's people", "chronicle.search", map[string]any{"query": "harbour"}, []string{"Saltmouth", "My harbour"}, []string{"fiction, from"})
	set(false)
	ask("a novel again", "kb.search", map[string]any{"query": "harbour burned"}, []string{"said the news"}, []string{"said Ada"})
	if _, _, err := s.use(me, "docs.read", map[string]any{"page": shut}); err == nil {
		t.Error("a page of a book that is off was read")
	}
}
