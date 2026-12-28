package manuscriptapp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

type shelf struct {
	Series, Books []struct{ ID, Title, Series string }
	Trash         []struct {
		ID, Title, At, Until string
		Series               bool
		Books                int
	}
}

func (s *stack) shelf() shelf {
	s.t.Helper()
	var v shelf
	if failed := s.ask(s.args(), "manuscript.books", map[string]any{}, &v); failed != "" {
		s.t.Fatal(failed)
	}
	return v
}

// kept is how many records of a type the tenant has, whoever's they are.
func (s *stack) keptOf(entity string) int {
	s.t.Helper()
	_ = s.p.Settle(context.Background(), 1, data.Projector)
	got, err := data.Find(features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipalFor(1, manuscript.AppID)}, s.data, data.Query{Entity: entity, Limit: 100})
	if err != nil {
		s.t.Fatal(err)
	}
	return len(got.Records)
}

// Forge 81e-3: a series is put in the trash with its books and comes back
// whole; while it is there no chapter goes by itself and what readers have
// stays; deleted for good, its bible, its maps, what channels have of it and
// its links go too, and nothing of another book.
func TestDeleteASeries(t *testing.T) {
	s := newStack(t, withChannels)
	s.runTriggers()
	s.town()

	series := s.made("createSeries", cognition.Values{"title": "The Tides", "volume": volumeID})
	book := s.made("createBook", cognition.Values{"title": "The Salt Road", "series": series})
	s.made("createBook", cognition.Values{"title": "Low water", "series": series})
	other := s.made("createBook", cognition.Values{"title": "Somewhere else", "volume": volumeID})
	var chapters []string
	for i, title := range []string{"One", "Two", "Three"} {
		id := s.made("createSection", cognition.Values{"parent": book, "title": title, "kind": "chapter"})
		s.save(id, paragraphs(fmt.Sprintf("Mara walked %d miles.", i+2)), owner)
		chapters = append(chapters, id)
	}
	s.entry(series, "character", "Mara", `{}`)
	s.entry(series, "place", "The ferry", `{}`)
	s.entry(other, "character", "Bram", `{}`)
	until(t, "every word is counted", func() bool { return s.outline(s.args(), book).Words == 12 })

	edition := s.made("newEdition", cognition.Values{"book": book})
	s.do("manuscript.share.make", "S1", map[string]any{"book": book, "volume": volumeID, "edition": edition, "tenant": "2", "channel": "town-general", "place": "Authors › general", "title": "The Salt Road", "author": "A. Writer", "chapters": chapters[:1], "text": "Read this."})
	s.sent("the chapter is in the channel")
	s.do("manuscript.share.set", "S1", map[string]any{"schedule": map[string]any{"frequency": "daily", "hour": 9, "zone": "America/Chicago"}})
	copied, err := story.ReadingCopy(s.args(), s.shareDeps(), book, "", story.BookOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s.do("manuscript.link.make", "L1", map[string]any{"token": "b1_" + strings.Repeat("Ab3_", 10) + "xyz", "file": copied.File, "title": copied.Title, "words": copied.Words, "volume": copied.Volume, "book": book, "to": "Mary", "from": "Anna"})
	s.do("manuscript.goal.set", fmt.Sprintf("%d_%s", owner, book), map[string]any{"book": book, "words": 300})

	// what the author is told first
	with := func(as features.ServiceArgs, page string) *story.WithItView {
		t.Helper()
		return readStory[story.WithItView](s, as, story.WithItQuery, map[string]any{"page": page})
	}
	if v := with(s.args(), series); v == nil || *v != (story.WithItView{Title: "The Tides", Series: true, Books: 2, Chapters: 3, Words: 12, Entries: 2, Shares: 1, Timed: 1, Links: 1, Write: true, Days: 30}) {
		t.Errorf("with the series: %+v", v)
	}
	if v := with(s.args(), book); v == nil || v.Series || v.Books != 0 || v.Chapters != 3 || v.Entries != 0 || v.Shares != 1 {
		t.Errorf("with the book: %+v", v)
	}
	if v := with(person(guest), book); v != nil {
		t.Errorf("a stranger is told %+v", v)
	}
	if v := with(s.args(), chapters[0]); v != nil {
		t.Errorf("a chapter is no book: %+v", v)
	}

	// renamed: a title is its page's
	s.do("record.update", series, map[string]any{"entity": "docsPage", "set": map[string]any{"title": "High tides"}})
	if v := s.shelf(); len(v.Series) != 1 || v.Series[0].Title != "High tides" || len(v.Books) != 3 || len(v.Trash) != 0 {
		t.Fatalf("renamed: %+v", v)
	}

	// in the trash
	s.do("docs.page.trash", series, map[string]any{})
	until(t, "the shelf is without it", func() bool { v := s.shelf(); return len(v.Series) == 0 && len(v.Books) == 1 && len(v.Trash) == 1 })
	if g := s.shelf().Trash[0]; g.ID != series || g.Title != "High tides" || !g.Series || g.Books != 2 || g.Until <= g.At {
		t.Errorf("in the trash: %+v", g)
	}
	id := nexusfiles.BookID(1, "S1")
	next := s.shares(s.args())[0].Next
	s.run("manuscript-shareNext", cognition.Values{"share": "S1", "at": next})
	if v := s.shares(s.args())[0]; v.Cards != 1 || v.Ended || v.Next == "" {
		t.Errorf("a chapter of a book in the trash went by itself: %+v", v)
	}
	if b, ok, _ := s.channels().SharedBook(context.Background(), global, id); !ok || b.Ended {
		t.Error("what readers have went when the series was put in the trash")
	}

	// and back, whole
	s.do("docs.page.restore", series, map[string]any{})
	until(t, "it is on the shelf again", func() bool { v := s.shelf(); return len(v.Series) == 1 && len(v.Books) == 3 && len(v.Trash) == 0 })
	if v := with(s.args(), series); v == nil || v.Entries != 2 || v.Books != 2 || v.Shares != 1 {
		t.Errorf("brought back: %+v", v)
	}

	// deleted for good
	if out := s.callAs(s.args(), "fn-docs-purgePage", cognition.Values{"id": series}); fmt.Sprint(out["error"]) == "" || out["error"] == nil {
		t.Error("a series is deleted for good before it is in the trash")
	}
	s.do("docs.page.trash", series, map[string]any{})
	if out := s.callAs(s.args(), "fn-docs-purgePage", cognition.Values{"id": series}); fmt.Sprint(out["deleted"]) != "6" {
		t.Fatalf("deleted for good: %+v", out)
	}
	left := map[string]int{"msSeries": 0, "msBook": 1, "msSection": 0, "msShare": 0, "msLink": 0, "msEdition": 0, "msGoal": 0, "docsProject": 1}
	until(t, "nothing is kept about it", func() bool {
		for entity, n := range left {
			if s.keptOf(entity) != n {
				return false
			}
		}
		return true
	})
	if b, ok, _ := s.channels().SharedBook(context.Background(), global, id); !ok || !b.Ended || s.epubs() != 0 {
		t.Errorf("the channel still has it: %+v", b)
	}
	if n := s.bibleRows(series); n != 0 {
		t.Errorf("%d entries of its bible are kept", n)
	}
	if n := s.bibleRows(other); n != 1 {
		t.Errorf("%d entries of the other book are left, not 1", n)
	}
	if v := s.shelf(); len(v.Trash) != 0 || len(v.Books) != 1 || v.Books[0].ID != other {
		t.Errorf("the shelf: %+v", v)
	}

	// only the server itself forgets a bible
	if c := s.entries.ForgetProject(chronicleservice.ForgetProjectArgs{ServiceArgs: s.args(), Scope: chronicle.ScopeProject + other}).Common; c.Code != 403 {
		t.Errorf("a person deleted a whole bible at once: %+v", c)
	}
	if c := s.entries.ForgetProject(chronicleservice.ForgetProjectArgs{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(1)}, Scope: "tenant"}).Common; c.Code != 400 {
		t.Errorf("a tenant's types were deleted: %+v", c)
	}
}

func (s *stack) bibleRows(project string) int {
	s.t.Helper()
	var n int64
	if err := s.db.Model(&chronicle.Entry{}).Where("scope = ?", chronicle.ScopeProject+project).Count(&n).Error; err != nil {
		s.t.Fatal(err)
	}
	return int(n)
}
