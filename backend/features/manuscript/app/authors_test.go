package manuscriptapp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

type authorPage struct {
	Found                         bool
	Me                            bool
	User, Space, SpaceName, About string
	Books                         []struct {
		ID, Title, Label, Channel, Message string
		Words                              int
		Adult, Download                    bool
	}
}

// Forge 81n-3: in a space for authors, only somebody whose tenant has the
// writing app shares; what they shared stays when it has the app no more,
// and they can still take it back.
func TestAuthorsSpace(t *testing.T) {
	s := newStack(t, withChannels)
	s.runTriggers()
	s.town()
	s.there(owner, "space.setAuthors", "town", map[string]any{"authors": true, "markAdult": true})

	book := s.made("createBook", cognition.Values{"title": "The Salt Road", "volume": volumeID})
	var chapters []string
	for i, title := range []string{"Low water", "High water", "Slack"} {
		id := s.made("createSection", cognition.Values{"parent": book, "title": title, "kind": "chapter"})
		s.save(id, paragraphs(fmt.Sprintf("These are the words of chapter %d.", i+1)), owner)
		chapters = append(chapters, id)
	}
	until(t, "every word is counted", func() bool { return s.outline(s.args(), book).Words >= 21 })
	edition := s.made("newEdition", cognition.Values{"book": book})
	want := map[string]any{"book": book, "volume": volumeID, "edition": edition, "tenant": "2", "channel": "town-general", "place": "Authors › general", "title": "The Salt Road", "author": "A. Writer", "chapters": chapters[:1], "adult": true}

	// a guest has no road to share a book: no command, no record of one, and
	// no message with a card of it
	guest := inGlobal(gina)
	tries := map[string]struct {
		target string
		args   any
	}{
		"manuscript.share.make": {"G1", want},
		"record.create":         {"G2", map[string]any{"entity": "nexusBook", "values": map[string]any{"channel": "town-general", "user": fmt.Sprint(gina), "title": "Mine"}}},
		"nexus.message.post":    {"G3", map[string]any{"channel": "town-general", "text": "x", "card": map[string]any{"entity": "nexusBook", "id": "G2", "view": nexusfiles.BookView}}},
	}
	for typ, c := range tries {
		res := s.bus.Execute(bus.Request{ServiceArgs: guest, ID: "guest-" + c.target, Type: typ, Target: c.target, Args: mustJSON(c.args)})
		if res.Common.Code < 300 && typ != "nexus.message.post" {
			t.Errorf("a guest: %s was taken", typ)
		}
	}
	if b, ok, _ := s.channels().SharedBook(context.Background(), global, "G2"); ok {
		t.Errorf("a guest made a book: %+v", b)
	}

	// marked for adults, and on its author's page for whoever reads it
	s.do("manuscript.share.make", "S1", want)
	v := s.sent("the chapter is there")
	if v.Problem != "" || !v.Adult {
		t.Fatalf("shared: %+v", v)
	}
	id := nexusfiles.BookID(1, "S1")
	b, _, _ := s.channels().SharedBook(context.Background(), global, id)
	if !b.Adult || b.Space != "town" {
		t.Errorf("the shared book: %+v", b)
	}
	s.there(owner, "author.setAbout", "town", map[string]any{"about": "I write about the sea."})
	page := func(as uint64) (p authorPage) {
		if msg := s.ask(inGlobal(as), "nexus.author", map[string]any{"id": fmt.Sprintf("town-%d", owner)}, &p); msg != "" {
			t.Fatalf("%d: %s", as, msg)
		}
		return p
	}
	p := page(gina)
	if !p.Found || p.Me || p.About != "I write about the sea." || len(p.Books) != 1 || p.Books[0].ID != id || !p.Books[0].Adult || p.Books[0].Message != id+"-1" || p.Books[0].Label != "Chapter 1 of 3: Low water" {
		t.Errorf("the author's page: %+v", p)
	}
	if p := page(owner); !p.Me {
		t.Error("the author's own page is not theirs")
	}
	var none authorPage
	if msg := s.ask(inGlobal(hank), "nexus.author", map[string]any{"id": fmt.Sprintf("town-%d", owner)}, &none); msg == "" && none.Found {
		t.Errorf("who is not in the space sees the page: %+v", none)
	}
	s.do("manuscript.share.set", "S1", map[string]any{"adult": false})
	if v = s.sent("the mark is off"); v.Adult || page(gina).Books[0].Adult {
		t.Error("the mark for adults is still there")
	}

	// the tenant has the app no more
	s.lapsed.Store(true)
	var all story.SharesView
	if s.ask(s.args(), story.SharesQuery, map[string]any{}, &all); !all.Lapsed {
		t.Error("its author is not told")
	}
	s.do("manuscript.share.next", "S1", map[string]any{"chapter": chapters[1]})
	if v = s.sent("the next chapter is refused"); !strings.Contains(v.Problem, "sharing more waits") {
		t.Errorf("the next chapter: %+v", v)
	}
	s.do("manuscript.share.make", "S2", want)
	if v = s.sent("a new book is refused"); v.ID != "S2" || !strings.Contains(v.Problem, "sharing more waits") {
		t.Errorf("a new book: %+v", v)
	}
	if n := s.epubs(); n != 1 {
		t.Errorf("%d copies are kept", n)
	}
	if got := s.atChannel(gina).everything(id); !strings.Contains(got, "words of chapter 1") || strings.Contains(got, "chapter 2") {
		t.Errorf("what was shared before: %.200s", got)
	}

	// taken back on its card, by its author alone
	take := func(as uint64, dry bool) cognition.Values {
		in := inGlobal(as)
		if dry {
			in.Ctx = bus.WithDry(in.Ctx, &bus.Dry{})
		}
		return s.node(in, nexusfiles.TakeBackID, cognition.Values{"book": id})
	}
	if out := take(gina, false); !strings.Contains(fmt.Sprint(out["message"]), "somebody else's") {
		t.Errorf("Gina takes the book back: %v", out)
	}
	take(owner, true)
	if s.atChannel(gina).book(id, "/p/0").Code != 200 {
		t.Error("a dry run took the book back")
	}
	if out := take(owner, false); out["message"] != "" {
		t.Errorf("its author: %v", out)
	}
	if code := s.atChannel(gina).book(id, "/p/0").Code; code != 410 {
		t.Errorf("after it was taken back: %d", code)
	}
	if n := s.epubs(); n != 0 {
		t.Errorf("%d copies are kept", n)
	}
	until(t, "its author's list says so", func() bool {
		for _, v := range s.shares(s.args()) {
			if v.ID == "S1" {
				return v.Ended
			}
		}
		return false
	})
	if p := page(gina); len(p.Books) != 0 {
		t.Errorf("a book taken back is on its author's page: %+v", p.Books)
	}
	_ = s.p.Settle(context.Background(), 1, data.Projector)
	if out := s.node(s.args(), story.NextToGiveID, cognition.Values{"share": "S1"}); out["chapter"] != "" {
		t.Errorf("a schedule would share more of it: %v", out)
	}
}

// node runs one node by itself, as somebody.
func (s *stack) node(as features.ServiceArgs, id string, in cognition.Values) cognition.Values {
	s.t.Helper()
	for _, n := range cognition.Nodes.All(s.reg) {
		if n.ID == id {
			out, _, err := n.Run(cognition.NewExec(as, 1, cognition.Node{ID: "n", Type: id}, nil), in)
			if err != nil {
				s.t.Fatal(err)
			}
			return out
		}
	}
	s.t.Fatalf("there is no node %s", id)
	return nil
}
