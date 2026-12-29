package manuscriptapp_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/manuscript/companion"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// told is all the companion is told before a message sent with a page of a
// book open.
func (s *stack) told(as features.ServiceArgs, book, page string) string {
	s.t.Helper()
	snap, _ := json.Marshal(map[string]any{"focused": "chat:main", "previous": "b", "editors": []any{
		map[string]any{"tab": "b", "kind": "app:manuscriptapp:book", "subject": map[string]any{"type": "msBook", "id": book, "details": map[string]any{"book": book, "section": page}}}}})
	for _, p := range conversation.ContextProviders.All(s.reg) {
		if p.ID != companion.ID {
			continue
		}
		items, err := p.Gather(conversation.GatherArgs{ServiceArgs: as, Workbench: snap, Settings: json.RawMessage(`{"enabled":true}`)})
		if err != nil {
			s.t.Fatal(err)
		}
		var b strings.Builder
		for _, i := range items {
			b.WriteString("# " + i.Title + "\n" + i.Text + "\n")
			if i.Segment != nil {
				b.WriteString(i.Segment.Title + i.Segment.Text + i.Segment.Location.Link + "\n")
			}
		}
		return b.String()
	}
	s.t.Fatal("the companion has no context")
	return ""
}

// use calls one of the companion's tools: all it gives the model, and what
// it cites.
func (s *stack) use(as features.ServiceArgs, tool string, args map[string]any) (string, []retrieval.Scored, error) {
	s.t.Helper()
	for _, t := range tools.Tools.All(s.reg) {
		if t.ID == tool {
			raw, _ := json.Marshal(args)
			r, err := t.Run(tools.Call{ServiceArgs: as, Args: raw})
			out, _ := json.Marshal(r.Content)
			said := string(out)
			for _, seg := range r.Segments {
				said += "\n" + seg.Title + "\n" + seg.Text
			}
			return said, r.Segments, err
		}
	}
	s.t.Fatalf("no tool %s", tool)
	return "", nil, nil
}

func wants(t *testing.T, what, got string, has, not []string) {
	t.Helper()
	for _, w := range has {
		if !strings.Contains(got, w) {
			t.Errorf("%s has no %q:\n%s", what, w, got)
		}
	}
	for _, w := range not {
		if strings.Contains(got, w) {
			t.Errorf("%s has %q:\n%s", what, w, got)
		}
	}
}

// The companion answers from the open scene and those before it (forge
// 81c-1): nothing of a later one is in what it is told or what its tools
// give, until it is asked about the whole book.
func TestTheCompanion(t *testing.T) {
	s := newStack(t)
	series := s.made("createSeries", cognition.Values{"title": "The Tide"})
	book := s.made("createBook", cognition.Values{"title": "The Salt Road", "series": series})
	var scenes []string
	for n := 1; n <= 12; n++ {
		text := fmt.Sprintf("Ada counted gulls, day %d.", n)
		switch n {
		case 3:
			text = "The harbour smelled of tar and old rope.\n\nAda promised Will a boat."
		case 11:
			text = "Dorrin burned the harbour. Ada wept for the rope."
		}
		title := fmt.Sprintf("Morning %d", n)
		if n == 11 {
			title = "The burning"
		}
		scenes = append(scenes, s.made("createSection", cognition.Values{"parent": book, "title": title, "markdown": text}))
	}
	prequel := s.made("createBook", cognition.Values{"title": "Low Water", "series": series})
	early := s.made("createSection", cognition.Values{"parent": prequel, "title": "Before", "markdown": "Ada was nine, and had a harbour to herself."})
	s.do("manuscript.book.set", prequel, map[string]any{"storyNumber": 0.5})
	ada := s.entry(series, "character", "Ada", `{}`)
	will := s.entry(series, "character", "Will", `{}`)
	dorrin := s.entry(series, "character", "Dorrin", `{}`)
	s.tie(ada, "loves", will, chronicleservice.LinkDetails{Begins: scenes[2], Secret: true})
	s.tie(ada, "enemy of", dorrin, chronicleservice.LinkDetails{Begins: scenes[10]})
	at, me := scenes[9], s.args()
	later := []string{"burn", "Dorrin", "wept", "Morning 12", "Low Water", scenes[10]}

	told := s.told(me, book, at)
	wants(t, "the context", told, []string{"day 10", "Morning 3", "Ada loves Will", "do not draft new prose", "The Salt Road"}, later)
	if told = s.told(me, book, scenes[2]); !strings.Contains(told, "a secret") || strings.Contains(told, "Morning 4") {
		t.Errorf("at scene 3:\n%s", told)
	}

	// The same of each tool
	got, cited, err := s.use(me, companion.SearchID, map[string]any{"query": "the harbour described", "at": at})
	if err != nil || len(cited) != 1 {
		t.Fatalf("found %s %v", got, err)
	}
	wants(t, "a search", got, []string{"smelled of tar", scenes[2]}, later)
	if link := cited[0].Location.Link; !strings.HasPrefix(link, "workbench:msBook/"+book+"?scene="+scenes[2]+"&quote=The%20harbour%20smelled") {
		t.Errorf("a passage opens at %s", link)
	}
	if got, _, err = s.use(me, companion.ReadID, map[string]any{"page": book, "at": at}); err != nil {
		t.Fatal(err)
	}
	wants(t, "the book so far", got, []string{"day 1.", "day 10", "left out"}, later)
	if _, _, err = s.use(me, companion.ReadID, map[string]any{"page": scenes[10], "at": at}); err == nil || !strings.Contains(err.Error(), "comes after") {
		t.Errorf("a later scene was read: %v", err)
	}
	if got, _, err = s.use(me, companion.EntryID, map[string]any{"name": "ada", "at": at}); err != nil {
		t.Fatal(err)
	}
	wants(t, "Ada", got, []string{"Ada loves Will", scenes[9]}, later)
	if _, _, err = s.use(me, companion.EntryID, map[string]any{"name": "Dorrin", "at": at}); err == nil || !strings.Contains(err.Error(), "not met") {
		t.Errorf("someone of a later scene: %v", err)
	}

	// Asked about the whole book, they give it, and say what is later
	for tool, args := range map[string]map[string]any{
		companion.SearchID: {"query": "harbour", "at": at, "whole": true},
		companion.ReadID:   {"page": scenes[10], "at": at, "whole": true},
	} {
		if got, _, err = s.use(me, tool, args); err != nil {
			t.Fatal(err)
		}
		wants(t, tool+" of the whole", got, []string{"Dorrin burned", "after the page they have open"}, nil)
	}
	if got, _, err = s.use(me, companion.EntryID, map[string]any{"name": "Dorrin", "at": at, "whole": true}); err != nil || !strings.Contains(got, "enemy of") {
		t.Errorf("Dorrin in the whole book: %s %v", got, err)
	}

	// In the prequel, book one is read already and has not happened yet
	told = s.told(me, prequel, early)
	wants(t, "the prequel's context", told, []string{"Low Water: Before", "The burning", "nobody in that scene knows of it"}, nil)

	// Nobody else is told anything, and a scene in a book that is off is not
	bo := s.args()
	bo.Principal.UserID = 77
	if got, _, err = s.use(bo, companion.SearchID, map[string]any{"query": "harbour", "at": at, "whole": true}); err == nil {
		t.Errorf("a stranger found %s", got)
	}
	if why := s.setAI(me, book, "draft"); why != "" {
		t.Fatal(why)
	}
	if told = s.told(me, book, at); !strings.Contains(told, "you may draft") {
		t.Errorf("draft too is not told:\n%s", told)
	}
	if why := s.setAI(me, book, "off"); why != "" {
		t.Fatal(why)
	}
	told = s.told(me, book, at)
	wants(t, "the context of a book that is off", told, []string{"closed to AI"}, []string{"Ada", "Morning", "Salt Road"})
	for tool, args := range map[string]map[string]any{companion.SearchID: {"query": "harbour", "at": at}, companion.ReadID: {"page": at, "at": at}, companion.EntryID: {"name": "Ada", "at": at}} {
		if got, _, err = s.use(me, tool, args); err == nil || !strings.Contains(err.Error(), "closed to AI") {
			t.Errorf("%s of a book that is off: %s %v", tool, got, err)
		}
	}
}

// What the author switched off in the workspace the companion is asked in
// (forge 16e) is neither told to it nor found by it; the bible's readers
// still see it, and in another workspace it is there.
func TestTheCompanionKeepsToTheWorkspace(t *testing.T) {
	s := newStack(t)
	book := s.made("createBook", cognition.Values{"title": "The Salt Road"})
	scene := s.made("createSection", cognition.Values{"parent": book, "title": "Morning", "markdown": "Ada counted gulls. Will did not."})
	ada := s.entry(book, "character", "Ada", `{}`)
	will := s.entry(book, "character", "Will", `{}`)
	s.tie(ada, "loves", will, chronicleservice.LinkDetails{Begins: scene})
	off, err := strconv.ParseUint(will, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	chronicle.SetSwitched(func(args features.ServiceArgs) (map[uint64]bool, error) {
		if args.Meta.Workspace.ID == "spring" {
			return map[uint64]bool{off: true}, nil
		}
		return nil, nil
	})
	defer chronicle.SetSwitched(nil)
	in := func(workspace string) features.ServiceArgs {
		as := s.args()
		as.Meta.Workspace = features.WorkspaceRef{UserID: as.Principal.UserID, ID: workspace}
		return as
	}
	wants(t, "elsewhere", s.told(in("autumn"), book, scene), []string{"Ada loves Will"}, nil)
	wants(t, "in the workspace", s.told(in("spring"), book, scene), []string{"- Ada", "Will did not"}, []string{"loves Will", "- Will"})
	if got, _, err := s.use(in("spring"), companion.EntryID, map[string]any{"name": "Will", "at": scene}); err == nil {
		t.Errorf("it read one switched off: %s", got)
	}
	got, _, err := s.use(in("spring"), companion.EntryID, map[string]any{"name": "Ada", "at": scene})
	if err != nil {
		t.Fatal(err)
	}
	wants(t, "Ada", got, nil, []string{"loves Will"})
}
