package manuscriptapp_test

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/SgtFlame/foundation/backend/features/retrieval/retrievaltest"
)

// What a workspace says of a whole book holds for its text and its story
// bible (forge 16e-6): on, both are used unnamed and marked as fiction; off,
// they are given nowhere; with nothing said a novel is given only where it
// is named or worked in.
func TestBooksFollowTheWorkspace(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	found := retrievaltest.Contribute(s.reg, s.root)
	s.retrieval = retrievaltest.Service(s.reg, nil)
	kbtools.Contribute(s.reg, func() kbtools.Deps { return kbtools.Deps{Root: s.root, Retrieval: s.retrieval} })
	chronicletools.Contribute(s.reg, func() chronicletools.Deps {
		return chronicletools.Deps{Retrieval: s.retrieval, Entries: s.entries}
	})
	docs.ContributeSearch(s.reg, func() docs.Deps { return docs.Deps{Root: s.root, Volumes: s.volumes, Records: s.data} })
	fiction.Set(story.Teller(func() story.Deps {
		return story.Deps{Docs: docs.Deps{Root: s.root, Volumes: s.volumes, Records: s.data}}
	}))
	chronicle.SetProjectAccess(func(ctx context.Context, p features.Principal) []chronicle.ProjectGrant {
		return docs.ProjectAccess(ctx, s.data, p)
	})
	// What each workspace says
	said, down := map[string]chronicle.Switches{}, false
	offBy := func(args features.ServiceArgs, now chronicle.Switches) (map[uint64]bool, error) {
		got, err := chronicle.OffIn(args.Context(), s.db, args.Principal.TenantID, now)
		off := map[uint64]bool{}
		for _, id := range got {
			off[id] = true
		}
		return off, err
	}
	of := func(args features.ServiceArgs) (chronicle.Switches, error) {
		if down {
			return chronicle.Switches{}, errors.New("down")
		}
		return said[args.Meta.Workspace.ID], nil
	}
	chronicle.SetSaid(&chronicle.Said{Of: of, Off: offBy})
	chronicle.SetSwitched(func(args features.ServiceArgs) (map[uint64]bool, error) {
		now, err := of(args)
		if err != nil {
			return nil, err
		}
		return offBy(args, now)
	})
	t.Cleanup(func() {
		fiction.Set(nil)
		chronicle.SetProjectAccess(nil)
		chronicle.SetSaid(nil)
		chronicle.SetSwitched(nil)
	})
	me := s.args()

	book := s.made("createBook", cognition.Values{"title": "The Salt Road", "ai": "advise"})
	scene := s.made("createSection", cognition.Values{"parent": book, "title": "The fire", "markdown": "The harbour burned on Tuesday, said Ada."})
	put := func(title string) uint64 {
		id, _ := strconv.ParseUint(s.entry(book, "place", title, `{}`), 10, 64)
		_ = found.Memory.Put(t.Context(), chronicle.Row{EntryID: id, TenantID: me.Principal.TenantID, OwnerID: owner, Title: title, Text: "The harbour of the road", Scope: chronicle.ScopeProject + book, Hash: title})
		return id
	}
	salt, low := put("Saltmouth"), put("Lowmouth")
	own, _ := strconv.ParseUint(str(s.record("docsPage", book)["volume"]), 10, 64)
	path := "Books/The Salt Road/pages/" + scene + ".doc.json"
	found.Library.Add(own, path, "The harbour burned on Tuesday, said Ada.")
	n, _ := strconv.ParseUint(volumeID, 10, 64)
	found.Library.Add(n, "veritas/news.md", "The harbour burned on Tuesday, said the news.")
	scope := chronicle.ScopeProject + book
	said["novel"] = chronicle.Switches{Projects: map[string]bool{scope: true}}
	said["off"] = chronicle.Switches{Projects: map[string]bool{scope: false}}
	said["one"] = chronicle.Switches{Entries: map[uint64]bool{salt: true}}
	said["offbutone"] = chronicle.Switches{Projects: map[string]bool{scope: false}, Entries: map[uint64]bool{salt: true}}
	in := func(ws string) features.ServiceArgs {
		a := me
		a.Meta.Workspace = features.WorkspaceRef{UserID: a.Principal.UserID, ID: ws}
		return a
	}
	search := func(ws, tool, named string) string {
		t.Helper()
		args := map[string]any{"query": "harbour"}
		if named != "" {
			args["book"] = named
		}
		got, _, err := s.use(in(ws), tool, args)
		if err != nil {
			t.Fatalf("%s in %s: %v", tool, ws, err)
		}
		return got
	}
	mark := "(fiction, from “The Salt Road”)"

	wants(t, "nothing said", search("default", "kb.search", ""), []string{"said the news", fiction.NotSearched}, []string{"Ada"})
	wants(t, "nothing said, memory", search("default", "chronicle.search", ""), nil, []string{"Saltmouth", "Lowmouth"})
	wants(t, "nothing said, named", search("default", "kb.search", book), []string{"said Ada", mark}, nil)
	wants(t, "on", search("novel", "kb.search", ""), []string{"said the news", "said Ada", mark}, []string{fiction.NotSearched})
	wants(t, "on, memory", search("novel", "chronicle.search", ""), []string{"Saltmouth " + mark, "Lowmouth"}, nil)
	wants(t, "off", search("off", "kb.search", ""), []string{"said the news"}, []string{"Ada", fiction.NotSearched})
	wants(t, "off, named", search("off", "kb.search", book), []string{fiction.SwitchedOff}, []string{"Ada"})
	wants(t, "off, its bible named", search("off", "chronicle.search", book), nil, []string{"Saltmouth", "Lowmouth"})
	for _, ws := range []string{"one", "offbutone"} {
		wants(t, ws+": somebody of it alone", search(ws, "chronicle.search", ""), []string{"Saltmouth " + mark}, []string{"Lowmouth"})
		wants(t, ws+": its text", search(ws, "kb.search", ""), []string{"said the news"}, []string{"Ada"})
	}
	wants(t, "off but one, named", search("offbutone", "chronicle.search", book), []string{"Saltmouth"}, []string{"Lowmouth"})

	// What is read by its id
	for ws, refused := range map[string]bool{"default": false, "novel": false, "off": true, "offbutone": true} {
		for tool, args := range map[string]map[string]any{"docs.read": {"page": scene}, companion.SearchID: {"query": "harbour", "at": scene}} {
			got, _, err := s.use(in(ws), tool, args)
			if (err != nil || !strings.Contains(got, "said Ada")) != refused || strings.Contains(got, "said Ada") == refused {
				t.Errorf("%s in %s: %v %s", tool, ws, err, got)
			}
		}
		if err := chronicle.FileOff(in(ws), own, path); (err != nil) != refused {
			t.Errorf("its file in %s: %v", ws, err)
		}
	}
	if _, _, err := s.use(in("off"), "chronicle.getEntry", map[string]any{"id": strconv.FormatUint(low, 10)}); err == nil {
		t.Error("an entry of a book that is off was read")
	}
	// What its page starts there is told why nothing is read
	for tool, state := range map[string]func() map[string]any{
		"checkStory":  func() map[string]any { return s.checked(book) },
		"findInStory": func() map[string]any { v, _ := s.record("msBook", book)["look"].(map[string]any); return v },
	} {
		if out := s.callAs(in("off"), "fn-manuscript-"+tool, cognition.Values{"book": book}); str(out["error"]) != "" {
			t.Fatalf("%s: %v", tool, out)
		}
		until(t, tool+" says so", func() bool { return strings.Contains(str(state()["error"]), "switched off in this workspace") })
	}
	if calls := s.chat.calls(); len(calls) > 0 {
		t.Errorf("a model was asked %d times", len(calls))
	}
	// Whoever reads the pages themselves still does
	if out := readStory[map[string]any](s, in("off"), story.WorksQuery, map[string]any{}); !strings.Contains(asText(out), "The Salt Road") {
		t.Errorf("the works: %v", out)
	}
	// Its author says it is true: it is used as a note is, unless it is off
	if out := s.call("fn-manuscript-setFactual", cognition.Values{"project": book, "factual": true}); str(out["error"]) != "" {
		t.Fatal(out)
	}
	until(t, "it is kept", func() bool { return !s.ai(me, book).Fiction })
	wants(t, "a memoir", search("default", "kb.search", ""), []string{"said Ada"}, []string{mark})
	wants(t, "a memoir that is off", search("off", "kb.search", ""), []string{"said the news"}, []string{"Ada"})

	// What cannot be told is not given
	down = true
	wants(t, "not known", search("default", "kb.search", ""), []string{"said the news"}, []string{"Ada"})
	if _, _, err := s.use(in("default"), "docs.read", map[string]any{"page": scene}); err == nil {
		t.Error("a page was read while it could not be told whether its book is off")
	}
}

func asText(v any) string { raw, _ := json.Marshal(v); return string(raw) }
