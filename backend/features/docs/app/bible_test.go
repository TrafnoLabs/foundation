package docsapp_test

import (
	"context"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/docs"
)

// A project's story bible goes with its page (forge 81b-1): whoever Docs
// lets write the page keeps it, whoever may only read the page reads it,
// and a page moved under a shared one takes its bible along.
func TestStoryBibleFollowsThePage(t *testing.T) {
	s := newStack(t)
	shelf := s.create("", "Shelf")
	novel := s.create("", "Novel")
	chapter := s.create(novel, "Chapter 1")
	diary := s.create("", "Diary")
	for _, page := range []string{novel, diary} {
		s.do("docs.project.set", page, map[string]any{"page": page, "kind": "fiction"})
	}
	bibles := func(who uint64) []chronicle.ProjectGrant {
		got := docs.ProjectAccess(authz.WithoutVouchers(context.Background()), s.data, person(who).Principal)
		slices.SortFunc(got, func(a, b chronicle.ProjectGrant) int {
			return slices.Index([]string{"project:" + novel, "project:" + diary}, a.Scope) - slices.Index([]string{"project:" + novel, "project:" + diary}, b.Scope)
		})
		return got
	}
	want := func(what string, who uint64, grants ...chronicle.ProjectGrant) {
		t.Helper()
		if got := bibles(who); !slices.Equal(got, grants) {
			t.Errorf("%s: %v, want %v", what, got, grants)
		}
	}
	want("the owner", owner, chronicle.ProjectGrant{Scope: "project:" + novel, Write: true}, chronicle.ProjectGrant{Scope: "project:" + diary, Write: true})
	want("someone it is not shared with", member)
	// A tenant's administrators read and write every page, and so its bible
	const admin = uint64(909)
	if _, err := s.pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: admin, RoleID: authz.RoleAdmin, Resource: "tenant:1", By: owner}); err != nil {
		t.Fatal(err)
	}
	s.pol.Changed()
	want("an administrator", admin, chronicle.ProjectGrant{Scope: "project:" + novel, Write: true}, chronicle.ProjectGrant{Scope: "project:" + diary, Write: true})
	s.share(guest, docs.RoleGuest, chapter)
	want("a reader of one chapter", guest)
	s.share(member, docs.RoleMember, novel)
	want("a co-author", member, chronicle.ProjectGrant{Scope: "project:" + novel, Write: true})
	s.share(guest, docs.RoleGuest, shelf)
	want("a reader of the shelf", guest)
	s.do("docs.page.move", novel, map[string]any{"parent": shelf})
	want("a reader of the shelf the novel went on", guest, chronicle.ProjectGrant{Scope: "project:" + novel})
}
