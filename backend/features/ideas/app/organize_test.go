package ideasapp_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/live"
)

type sorted struct{ Shelves, Ideas int }

func (s *stack) sorted(who uint64) *sorted {
	var out *sorted
	s.ask(who, "sorted", map[string]any{}, &out)
	return out
}

// A pile of ideas is sorted onto shelves in one step, which is taken back
// whole; what a person did since is theirs and stays (forge 73c-1).
func TestOrganize(t *testing.T) {
	s := newStack(t)
	var ids []string
	item := func(n int) map[string]any { return map[string]any{"id": ids[n], "title": fmt.Sprintf("Idea %d", n)} }
	items := func(from, to int) (l []any) {
		for n := from; n < to; n++ {
			l = append(l, item(n))
		}
		return l
	}
	for n := range 37 {
		ids = append(ids, s.idea(ana, map[string]any{"title": fmt.Sprintf("Idea %d", n)}))
	}
	old := s.catalog(ana, "Old")
	s.as(ana, "catalog.put", old, map[string]any{"idea": ids[36]})
	theirs := s.idea(bo, map[string]any{"title": "Bo's"})

	apply := func(shelves ...any) map[string]any { return map[string]any{"shelves": shelves} }
	shelf := func(name string, l []any) map[string]any { return map[string]any{"name": name, "ideas": l} }
	s.refused(ana, "organize.apply", me(bo), apply(shelf("A", items(0, 1))), "")
	s.refused(ana, "organize.apply", me(ana), apply(shelf("A", []any{map[string]any{"id": theirs, "title": "Bo's"}})), "no idea")
	s.refused(ana, "organize.apply", me(ana), apply(shelf("A", []any{map[string]any{"id": ids[0], "title": "Idea 1"}})), "is called")
	s.refused(ana, "organize.apply", me(ana), apply(shelf(" ", items(0, 1))), "needs a name")
	want(t, "her shelves", s.names(ana), "Old")

	// All 37 on three new shelves and one there already, by the chat's tool
	out := s.callAs(person(ana), "fn-ideas-list", cognition.Values{"which": "loose"})
	if raw := fmt.Sprint(out); !strings.Contains(raw, "36 ideas") || !strings.Contains(raw, ids[0]) || !strings.Contains(raw, "Old") || strings.Contains(raw, "Bo's") {
		t.Fatalf("the list says %s", raw)
	}
	four := items(30, 37)
	inChat := person(ana)
	inChat.Meta.RoundID = 9
	out = s.callAs(inChat, "fn-ideas-organize", cognition.Values{"shelves": []any{
		map[string]any{"name": "Night", "emoji": "🌙", "question": "What wakes late?", "ideas": items(0, 12)}, shelf("Paper", items(10, 20)), shelf("Street", items(20, 30)),
		map[string]any{"name": "Old", "shelf": old, "ideas": four}}})
	if out["done"] != true || out["summary"] != "Sorted onto 4 shelves" {
		t.Fatalf("the tool said %v", out)
	}
	// The chat did it, so it is no gesture of hers in her recent activity
	stream, err := s.p.Stream(t.Context(), 1, live.AreaRecords)
	if err != nil {
		t.Fatal(err)
	}
	last, err := stream.GetLastMsgForSubject(t.Context(), "evt.1.rec.ideaSorting."+me(ana)+".>")
	if err != nil || !strings.Contains(string(last.Data), `"actor":"chat"`) {
		t.Errorf("the sorting's event does not say the chat sent it: %v", err)
	}
	want(t, "her shelves", s.names(ana), "Old, Night, Paper, Street")
	want(t, "none is loose", s.list(ana, map[string]any{"loose": true}), "")
	want(t, "the old shelf", titles(s.open(ana, old).Ideas), "Idea 36, Idea 30, Idea 31, Idea 32, Idea 33, Idea 34, Idea 35")
	if got := s.sorted(ana); got == nil || got.Shelves != 4 || got.Ideas != 36 {
		t.Fatalf("sorted: %+v", got)
	}
	if s.sorted(owner) != nil || s.sorted(bo) != nil {
		t.Error("somebody else learns of it")
	}

	// Taken back whole
	if out = s.callAs(person(ana), "fn-ideas-takeBackSorting", nil); out["done"] != true {
		t.Fatalf("taken back: %v", out)
	}
	want(t, "her shelves", s.names(ana), "Old")
	want(t, "the old shelf", titles(s.open(ana, old).Ideas), "Idea 36")
	var loose cards
	s.ask(ana, "list", map[string]any{"loose": true}, &loose)
	if len(loose.Ideas) != 36 || s.sorted(ana) != nil {
		t.Errorf("%d are loose again, sorted %v", len(loose.Ideas), s.sorted(ana))
	}
	s.refused(ana, "organize.undo", me(ana), map[string]any{}, "nothing was sorted")

	// What she did since stays: a shelf she shared, and one she put more on
	s.as(ana, "organize.apply", me(ana), apply(shelf("Shared", items(0, 2)), shelf("Filled", items(2, 4)), shelf("Neither", items(4, 6))))
	by := map[string]string{}
	var shelves struct{ Catalogs []struct{ ID, Name string } }
	s.ask(ana, "catalogs", map[string]any{}, &shelves)
	for _, c := range shelves.Catalogs {
		by[c.Name] = c.ID
	}
	s.as(ana, "catalog.share", by["Shared"], map[string]any{"everyone": "read"})
	s.as(ana, "catalog.put", by["Filled"], map[string]any{"idea": ids[9]})
	s.refused(ana, "organize.apply", me(ana), apply(map[string]any{"name": "Shared", "shelf": by["Shared"], "ideas": items(7, 8)}), "others read")
	s.as(ana, "organize.undo", me(ana), map[string]any{})
	want(t, "her shelves", s.names(ana), "Old, Shared, Filled")
	want(t, "the shared one", titles(s.open(ana, by["Shared"]).Ideas), "Idea 0, Idea 1")
	want(t, "the filled one", titles(s.open(ana, by["Filled"]).Ideas), "Idea 9")

	// Kept, it is no longer offered
	s.as(ana, "organize.apply", me(ana), apply(shelf("Kept", items(12, 13))))
	s.as(ana, "organize.keep", me(ana), map[string]any{})
	if s.sorted(ana) != nil {
		t.Error("it is still offered")
	}
	want(t, "her shelves", s.names(ana), "Old, Shared, Filled, Kept")

	if out = s.callAs(person(ana), "fn-ideas-link", cognition.Values{"idea": ids[0], "to": ids[1], "word": "feeds"}); out["done"] != true {
		t.Errorf("joined: %v", out)
	}
	if out = s.callAs(person(bo), "fn-ideas-link", cognition.Values{"idea": theirs, "to": ids[20]}); out["done"] == true || !strings.Contains(fmt.Sprint(out["summary"]), "no idea") {
		t.Errorf("bo joined ana's: %v", out)
	}
}
