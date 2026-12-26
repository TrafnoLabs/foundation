package impl

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
)

const testBible = "project:novel"

// shareBible lets user 1 and 4 keep the project's bible, 3 read it and
// nobody else, and gives a call's args as one of them.
func shareBible(t *testing.T, more ...chronicle.ProjectGrant) func(user uint64) features.ServiceArgs {
	t.Helper()
	chronicle.SetProjectAccess(func(_ context.Context, p features.Principal) []chronicle.ProjectGrant {
		switch p.UserID {
		case 1, 4:
			return append([]chronicle.ProjectGrant{{Scope: testBible, Write: true}}, more...)
		case 3:
			return []chronicle.ProjectGrant{{Scope: testBible}}
		}
		return nil
	})
	t.Cleanup(func() { chronicle.SetProjectAccess(nil) })
	return func(user uint64) features.ServiceArgs {
		return features.ServiceArgs{Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: 1}}
	}
}

func bibleEntry(typ, title, fields string) chronicleservice.EntryInput {
	return chronicleservice.EntryInput{Type: typ, Title: title, Scope: testBible, Fields: json.RawMessage(fields)}
}

// TestBibleIsShared is forge 81b-1: what one writer keeps another reads and
// changes, a reader only reads, and nobody else, guests and agents
// included, learns that it exists.
func TestBibleIsShared(t *testing.T) {
	s, _, _ := newTestService(t)
	changes := chronicle.NewChanges()
	s.changes = changes
	var told []chronicle.Changed
	defer changes.Subscribe(func(c chronicle.Changed) { told = append(told, c) })()
	as := shareBible(t)

	if code := s.CopyStarter(chronicleservice.CopyStarterArgs{ServiceArgs: as(3), Starter: "fiction", Scope: testBible}).Common.Code; code < 400 {
		t.Errorf("a reader added types: %d", code)
	}
	if c := s.CopyStarter(chronicleservice.CopyStarterArgs{ServiceArgs: as(1), Starter: "fiction", Scope: testBible}).Common; c.Code != http.StatusOK {
		t.Fatalf("fiction: %+v", c)
	}
	ada := create(t, s, bibleEntry("character", "Ada Okafor", `{"also_called": "Ada; the Lamplighter"}`))
	if !slices.Equal(ada.Names(), []string{"Ada Okafor", "Ada", "the Lamplighter"}) {
		t.Errorf("names %q", ada.Names())
	}
	// Several societies, one real and one invented
	for title, real := range map[string]string{"Hanseatic League": `{"real_or_not": "real"}`, "The Tidewrights": `{"real_or_not": "fictional"}`} {
		create(t, s, bibleEntry("society", title, real))
	}

	// The other writer reads and changes it, and it stays the project's
	other := "Keeps the harbour lamps"
	changed := s.Change(chronicleservice.ChangeArgs{ServiceArgs: as(4), ID: ada.ID, ShortSummary: &other, Fields: map[string]json.RawMessage{"also_called": json.RawMessage(`null`)}})
	if changed.Common.Code != http.StatusOK || changed.Entry.Scope != testBible || changed.Entry.ShortSummary != other || len(changed.Entry.Names()) != 1 || changed.Entry.Title != "Ada Okafor" {
		t.Errorf("the co-author's change: %+v %+v", changed.Common, changed.Entry)
	}
	if len(told) == 0 || told[len(told)-1] != (chronicle.Changed{TenantID: 1, Scope: testBible, EntryID: ada.ID}) {
		t.Errorf("told %+v", told)
	}

	// A reader reads what is accepted, and changes nothing
	proposed := s.Create(chronicleservice.CreateArgs{ServiceArgs: as(1), Proposed: true, EntryInput: bibleEntry("place", "The Salt Stair", `{}`)})
	if proposed.Common.Code != http.StatusOK {
		t.Fatalf("propose: %+v", proposed.Common)
	}
	count := func(user uint64) (int, bool, uint16) {
		b := s.Bible(chronicleservice.BibleArgs{ServiceArgs: as(user), Scope: testBible})
		return len(b.Entries), b.Write, b.Common.Code
	}
	if n, write, code := count(4); n != 4 || !write || code != http.StatusOK {
		t.Errorf("a writer: %d %v %d", n, write, code)
	}
	if n, write, code := count(3); n != 3 || write || code != http.StatusOK {
		t.Errorf("a reader: %d %v %d", n, write, code)
	}
	if code := s.Change(chronicleservice.ChangeArgs{ServiceArgs: as(3), ID: ada.ID, ShortSummary: &other}).Common.Code; code < 400 {
		t.Errorf("a reader changed an entry: %d", code)
	}
	if code := s.Delete(chronicleservice.DeleteArgs{ServiceArgs: as(3), ID: ada.ID}).Common.Code; code < 400 {
		t.Errorf("a reader deleted an entry: %d", code)
	}

	// Nobody else: an outsider, a guest, an agent
	guest, agent := as(1), as(1)
	guest.Principal.Guest = true
	agent.Principal.Kind = features.PrincipalAgent
	for name, who := range map[string]features.ServiceArgs{"an outsider": as(2), "a guest": guest, "an agent": agent} {
		if code := s.Bible(chronicleservice.BibleArgs{ServiceArgs: who, Scope: testBible}).Common.Code; code < 400 {
			t.Errorf("%s read the bible: %d", name, code)
		}
		if code := s.Get(chronicleservice.GetArgs{ServiceArgs: who, ID: ada.ID}).Common.Code; code < 400 {
			t.Errorf("%s read an entry: %d", name, code)
		}
		if n := len(s.List(chronicleservice.ListArgs{ServiceArgs: who}).Entries); n != 0 {
			t.Errorf("%s lists %d entries", name, n)
		}
	}
	// Once the book is not shared with its maker, the entry is not theirs
	chronicle.SetProjectAccess(func(context.Context, features.Principal) []chronicle.ProjectGrant { return nil })
	if code := s.Get(chronicleservice.GetArgs{ServiceArgs: as(1), ID: ada.ID}).Common.Code; code < 400 {
		t.Errorf("its maker still reads it: %d", code)
	}
}

// Every starter goes in beside every other, as a book's genre changes.
func TestStartersGoTogether(t *testing.T) {
	s, _, _ := newTestService(t)
	as := shareBible(t)
	for _, set := range chronicle.Starters {
		resp := s.CopyStarter(chronicleservice.CopyStarterArgs{ServiceArgs: as(1), Starter: set.ID, Scope: testBible})
		if resp.Common.Code != http.StatusOK {
			t.Errorf("%s: %+v", set.ID, resp.Common)
		}
	}
	b := s.Bible(chronicleservice.BibleArgs{ServiceArgs: as(1), Scope: testBible})
	if offered := b.View().Offered; len(offered) != 0 {
		t.Errorf("still offered %+v", offered)
	}
	if !slices.ContainsFunc(b.Types, func(t chronicle.EntryType) bool { return t.ID == "society" }) {
		t.Error("no societies")
	}
}

// Two writers changing different fields of one entry at once lose nothing.
func TestChangesAtOnce(t *testing.T) {
	s, _, _ := newTestService(t)
	as := shareBible(t)
	s.CopyStarter(chronicleservice.CopyStarterArgs{ServiceArgs: as(1), Starter: "fiction", Scope: testBible})
	e := create(t, s, bibleEntry("character", "Bram", `{}`))
	var wg sync.WaitGroup
	for user, set := range map[uint64]map[string]json.RawMessage{1: {"age": json.RawMessage(`"40"`)}, 4: {"also_called": json.RawMessage(`"Old Bram"`)}} {
		wg.Go(func() {
			if c := s.Change(chronicleservice.ChangeArgs{ServiceArgs: as(user), ID: e.ID, Fields: set}).Common; c.Code != http.StatusOK {
				t.Errorf("user %d: %+v", user, c)
			}
		})
	}
	wg.Wait()
	got := s.Get(chronicleservice.GetArgs{ServiceArgs: as(1), ID: e.ID}).Entry
	if !strings.Contains(string(got.Fields), `40`) || !strings.Contains(string(got.Fields), "Old Bram") {
		t.Errorf("fields %s", got.Fields)
	}
}

// Links hold from scene to scene, tie one life to the next, and never
// leave their project.
func TestLinksHoldFromSceneToScene(t *testing.T) {
	s, _, _ := newTestService(t)
	as := shareBible(t, chronicle.ProjectGrant{Scope: "project:other", Write: true})
	s.CopyStarter(chronicleservice.CopyStarterArgs{ServiceArgs: as(1), Starter: "fiction", Scope: testBible})
	s.CopyStarter(chronicleservice.CopyStarterArgs{ServiceArgs: as(1), Starter: "fiction", Scope: "project:other"})
	first := create(t, s, bibleEntry("character", "Ysolde", `{}`))
	next := create(t, s, bibleEntry("character", "Mira", `{}`))
	elsewhere := bibleEntry("character", "Stranger", `{}`)
	elsewhere.Scope = "project:other"
	stranger := create(t, s, elsewhere)

	link := func(user uint64, args chronicleservice.LinkArgs) chronicleservice.LinkResponse {
		args.ServiceArgs = as(user)
		return s.Link(args)
	}
	ally := func(begins, ends string) chronicleservice.LinkArgs {
		return chronicleservice.LinkArgs{FromID: first.ID, ToID: next.ID, Kind: "ally of", Details: &chronicleservice.LinkDetails{Begins: begins, Ends: ends}}
	}
	link(1, ally("scene1", "scene4"))
	link(4, ally("scene9", ""))
	if r := link(4, ally("scene9", "scene12")); len(r.Links) != 2 { // the same tie, given an end
		t.Fatalf("links %+v %+v", r.Common, r.Links)
	}
	r := link(1, chronicleservice.LinkArgs{FromID: first.ID, ToID: next.ID, Kind: chronicle.LinkReborn, Details: &chronicleservice.LinkDetails{Ends: "scene4", Begins: "scene5", Secret: true, Revealed: "scene20"}})
	i := slices.IndexFunc(r.Links, func(l chronicle.EntryLink) bool { return l.Kind == chronicle.LinkReborn })
	if i < 0 || !r.Links[i].Secret || r.Links[i].Scope != testBible {
		t.Fatalf("reborn: %+v %+v", r.Common, r.Links)
	}
	// One link changed by its id, by the other writer; a reader may not
	id := r.Links[i].ID
	if c := link(3, chronicleservice.LinkArgs{ID: id, Remove: true}).Common.Code; c < 400 {
		t.Errorf("a reader removed a link: %d", c)
	}
	if c := link(4, chronicleservice.LinkArgs{ID: id, Details: &chronicleservice.LinkDetails{Ends: "scene4", Begins: "scene6"}}).Common; c.Code != http.StatusOK {
		t.Errorf("change by id: %+v", c)
	}
	if r := link(1, chronicleservice.LinkArgs{ID: id, Remove: true}); len(r.Links) != 2 {
		t.Errorf("after its removal: %+v", r.Links)
	}
	if c := link(1, chronicleservice.LinkArgs{FromID: first.ID, ToID: stranger.ID, Kind: "knows"}).Common.Code; c != http.StatusBadRequest {
		t.Errorf("a link between two books: %d", c)
	}
	if c := link(1, ally("no such scene!", "")).Common.Code; c != http.StatusBadRequest {
		t.Errorf("a link beginning nowhere: %d", c)
	}
}
