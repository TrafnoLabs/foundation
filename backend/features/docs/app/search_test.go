package docsapp_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/docs"
	indexsource "github.com/SgtFlame/foundation/backend/features/index/source"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/retrievaltest"
)

// Passages of pages are cited as pages (forge 84a-1): by title, opening the
// page; none from the trash, however many match better; and one shared with
// someone who may not read the Volume, without its neighbours.
func volumeUint(t *testing.T) uint64 {
	t.Helper()
	n, err := strconv.ParseUint(volumeID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPagesCitedAsPages(t *testing.T) {
	s := newStack(t)
	lib := retrievaltest.Contribute(s.reg, s.root).Library
	docs.ContributeSearch(s.reg, func() docs.Deps { return docs.Deps{Root: s.root, Records: s.data} })
	var library retrieval.Source
	for _, src := range retrieval.Sources.All(s.reg) {
		if src.ID == indexsource.ID {
			library = src
		}
	}
	add := func(id, text string) {
		t.Helper()
		if err := lib.AddFile(s.root, volumeUint(t), "handbook/pages/"+id+".doc.json", "Flights", 3, text); err != nil {
			t.Fatal(err)
		}
	}
	find := func(who features.ServiceArgs) []retrieval.Segment {
		t.Helper()
		_ = s.page("1") // settled
		got, err := library.KeywordSearch(who.CallContext(), "flown trips miles policy", 5, retrieval.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	policy := s.create("", "Travel [policy]")
	child := s.create(policy, "Hotels")
	other := s.create("", "Payroll")
	add(policy, "## Flights\n\nTrips over **400 miles** are flown, whoever goes.")
	add(child, "Hotels on trips are booked by the office.")
	add(other, "Miles walked to the bank on trips are paid.")
	got := find(s.args())
	if len(got) != 3 {
		t.Fatalf("found %+v", got)
	}
	first := got[0]
	if first.Title != "Travel [policy] › Flights" || first.Location.RecordID != policy || first.Location.Entity != docs.EntityPage ||
		first.Location.Link != "workbench:docsPage/"+policy+"?quote=Trips+over+400+miles+are+flown%2C+whoever+goes." {
		t.Fatalf("cited as %q, %+v", first.Title, first.Location)
	}

	// Someone given one page finds it and what is under it
	if got := find(person(guest)); len(got) != 0 {
		t.Fatalf("someone with nothing found %+v", got)
	}
	s.share(guest, docs.RoleGuest, policy)
	got = find(person(guest))
	if len(got) != 2 || got[0].Location.RecordID != policy || got[1].Location.RecordID != child {
		t.Fatalf("a page's guest found %+v", got)
	}

	// Trashed pages that match better hide nothing
	for i := range 60 {
		id := s.create("", fmt.Sprintf("Old policy %d", i))
		add(id, fmt.Sprintf("Policy %d: trips of any miles are flown.", i))
		s.do("docs.page.trash", id, map[string]any{})
	}
	s.do("docs.page.trash", other, map[string]any{})
	got = find(s.args())
	if len(got) != 2 || got[0].Location.RecordID != policy {
		var titles []string
		for _, g := range got {
			titles = append(titles, g.Title)
		}
		t.Fatalf("with a full trash found %s", strings.Join(titles, "; "))
	}
	s.do("docs.page.restore", other, map[string]any{})
	if got = find(s.args()); len(got) != 3 {
		t.Fatalf("restored: %+v", got)
	}
	s.do("docs.page.trash", policy, map[string]any{})
	if got = find(person(guest)); len(got) != 0 {
		t.Fatalf("a guest found a trashed page: %+v", got)
	}
}
