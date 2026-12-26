package nexus_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"gorm.io/gorm"
)

// ownersOf reads a space's owners from its memberships, and checks that
// the first owner on the space is one of them.
func (s *stack) ownersOf(space string) []string {
	s.t.Helper()
	s.settle()
	var out []string
	for _, m := range s.find(ana, nexus.EntitySpaceMember, map[string]any{"space": space, "role": "owner"}) {
		out = append(out, str(m, "user"))
	}
	slices.Sort(out)
	if first := str(s.get(ana, nexus.EntitySpace, space), "owner"); !slices.Contains(out, first) {
		s.t.Fatalf("the first owner of %s, %s, is none of its owners %v", space, first, out)
	}
	return out
}

// Forge 68x-3: a space has several owners. An owner makes others owners and
// lowers them, themself included; a space keeps at least one; nobody else
// makes one, and a guest or someone waiting never becomes one.
func TestSpaceOwners(t *testing.T) {
	const gil, wes = uint64(31), uint64(41) // a guest, and someone waiting
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, tenant, user uint64) (bool, error) {
		return tenant == 1 && user == gil, nil
	})
	t.Cleanup(func() { authz.SetGuests(nil) })
	s := newStack(t)
	role := func(who uint64, r string) map[string]any { return map[string]any{"user": fmt.Sprint(who), "role": r} }
	may := func(who uint64, perm, sp string) bool {
		s.settle()
		return authz.May(t.Context(), user(who).Principal, "space."+perm, sp)
	}
	s.ok(ana, "space.create", "own", map[string]any{"name": "Owned", "private": true})
	if got := s.ownersOf("own"); !slices.Equal(got, []string{"7"}) {
		t.Fatalf("a new space's owners: %v", got)
	}
	s.ok(ana, "space.addMember", "own", role(bo, "writer"))
	s.ok(ana, "space.addMember", "own", role(cy, "moderator"))
	s.ok(ana, "space.addMember", "own", role(gil, "viewer"))
	if res := s.asService("record.create", "own-41", map[string]any{"entity": nexus.EntitySpaceMember, "values": map[string]any{"space": "own", "user": "41", "role": "viewer", "status": "requested", "private": true}}); res.Common.Code >= 300 {
		t.Fatal(res.Common.Message)
	}

	until(t, "Cy in the space", func() bool {
		return authz.HasRole(t.Context(), user(cy).Principal, "spaceModerator", "own") && authz.HasRole(t.Context(), user(bo).Principal, "spaceMember", "own")
	})

	// Who may not, and who never becomes one
	s.refused(cy, "space.setRole", "own", role(bo, "owner"), "only an owner, or a tenant administrator, makes")
	s.refused(cy, "space.setRole", "own", role(cy, "owner"), "only an owner, or a tenant administrator, makes")
	s.refused(cy, "space.setRole", "own", role(ana, "writer"), "only an owner, or a tenant administrator, changes")
	s.refused(cy, "space.removeMember", "own", map[string]any{"user": "7"}, "only an owner removes an owner")
	helper := s.customRole("People helper", "space.manageMembers", "space.manageRoles")
	s.ok(ana, "space.setRole", "own", role(cy, helper))
	s.refused(cy, "space.setRole", "own", role(bo, "owner"), "only an owner, or a tenant administrator, makes")
	s.refused(ana, "space.setRole", "own", role(gil, "owner"), "a guest is never")
	s.refused(ana, "space.setRole", "own", role(wes, "owner"), "still waiting")
	s.refused(ana, "space.setRole", "own", role(77, "owner"), "add them first")
	s.refused(ana, "space.addMember", "own", role(77, "owner"), "added as")
	s.refused(ana, "invite.create", "own", map[string]any{"role": "owner"}, "role is")

	// The only owner stays one
	s.refused(ana, "space.setRole", "own", role(ana, "writer"), "keeps at least one owner")
	s.refused(ana, "space.leave", "own", map[string]any{}, "keeps at least one owner")
	s.refused(ana, "space.removeMember", "own", map[string]any{"user": "7"}, "keeps at least one owner")

	// Bo becomes an owner, and may make and unmake others
	s.ok(ana, "space.setRole", "own", role(bo, "owner"))
	if got := s.ownersOf("own"); !slices.Equal(got, []string{"7", "8"}) {
		t.Fatalf("owners: %v", got)
	}
	acc := s.query(bo, "access", map[string]any{"space": "own"})
	if acc["owner"] != true || acc["mayOwn"] != true || acc["manage"] != true || fmt.Sprint(acc["owners"]) != "[7 8]" {
		t.Fatalf("Bo's access: %v", acc)
	}
	until(t, "Bo manages", func() bool { return authz.HasRole(t.Context(), user(bo).Principal, "spaceModerator", "own") })
	s.ok(bo, "space.setRole", "own", role(cy, "owner"))
	s.ok(cy, "space.setRole", "own", role(cy, "writer")) // an owner lowers themself

	// Bo lowers the first owner: the space names Bo, and Ana no longer
	// manages anyone, by command or by writing records
	s.ok(bo, "space.setRole", "own", role(ana, "writer"))
	if got := s.ownersOf("own"); !slices.Equal(got, []string{"8"}) || str(s.get(bo, nexus.EntitySpace, "own"), "owner") != "8" {
		t.Fatalf("owners once Ana is lowered: %v", got)
	}
	for _, perm := range []string{"manageRoles", "manageMembers", "manageLibrary", "manageChannels"} {
		if may(ana, perm, "own") || !may(bo, perm, "own") {
			t.Errorf("space.%s did not move from Ana to Bo", perm)
		}
	}
	s.refused(ana, "space.setRole", "own", role(cy, "viewer"), "your role in this space")
	if res := s.do(ana, "record.update", "own-9", map[string]any{"entity": nexus.EntitySpaceMember, "set": map[string]any{"role": "owner"}}); res.Common.Code < 300 {
		t.Error("a former owner still writes memberships")
	}
	s.refused(bo, "space.setRole", "own", role(bo, "viewer"), "keeps at least one owner")

	// An owner is removed by another, and leaves while one remains
	s.ok(bo, "space.setRole", "own", role(ana, "owner"))
	s.ok(ana, "space.removeMember", "own", map[string]any{"user": "8"})
	until(t, "Bo is out", func() bool { return !authz.HasRole(t.Context(), user(bo).Principal, "spaceMember", "own") })
	if rows := s.find(bo, nexus.EntitySpaceMember, map[string]any{"space": "own"}); len(rows) != 0 {
		t.Errorf("a removed owner of a private space still reads its people: %s", rows)
	}
	s.ok(ana, "space.setRole", "own", role(cy, "owner"))
	s.ok(ana, "space.leave", "own", map[string]any{})
	s.settle()
	if str(s.get(cy, nexus.EntitySpace, "own"), "owner") != "9" {
		t.Error("the space does not name the owner who stayed")
	}
}

// Forge 68x-3: two owners who lower each other at the same moment leave
// one owner, whoever comes first.
func TestSpaceOwnersRace(t *testing.T) {
	s := newStack(t)
	for i := range 4 {
		sp := fmt.Sprint("race", i)
		s.ok(ana, "space.create", sp, map[string]any{"name": sp})
		s.ok(ana, "space.addMember", sp, map[string]any{"user": "8", "role": "writer"})
		s.ok(ana, "space.setRole", sp, map[string]any{"user": "8", "role": "owner"})
		s.settle()
		var wg sync.WaitGroup
		done := make([]bool, 2)
		for n, who := range []uint64{ana, bo} {
			wg.Go(func() {
				done[n] = s.do(who, "space.setRole", sp, map[string]any{"user": fmt.Sprint([]uint64{bo, ana}[n]), "role": "writer"}).Common.Code < 300
			})
		}
		wg.Wait()
		if done[0] == done[1] {
			t.Errorf("%s: both went through, or neither: %v", sp, done)
		}
		if got := s.ownersOf(sp); len(got) != 1 {
			t.Errorf("%s has the owners %v", sp, got)
		}
	}
}

// Forge 68x-3, question 1: a tenant administrator makes owners in a space
// open to the tenant, and in a private one only once none of its owners is
// a member of the tenant any more.
func TestTenantAdministratorMakesOwners(t *testing.T) {
	s := newStack(t)
	if _, err := s.pol.Grant(t.Context(), nil, authz.GrantArgs{UserID: dee, RoleID: authz.RoleAdmin, Resource: "tenant:1"}); err != nil {
		t.Fatal(err)
	}
	s.pol.Changed()
	bob := map[string]any{"user": "8", "role": "owner"}
	for _, private := range []bool{false, true} {
		sp := map[bool]string{false: "open", true: "closed"}[private]
		s.ok(ana, "space.create", sp, map[string]any{"name": sp, "private": private})
		s.ok(ana, "space.addMember", sp, map[string]any{"user": "8", "role": "writer"})
	}
	acc := s.query(dee, "access", map[string]any{"space": "open"})
	if acc["rescue"] != true || acc["mayOwn"] != true || acc["manage"] != false {
		t.Errorf("an administrator's access to an open space: %v", acc)
	}
	s.ok(dee, "space.setRole", "open", bob)
	s.ok(dee, "space.setRole", "open", map[string]any{"user": "7", "role": "writer"})
	s.refused(dee, "space.setRole", "open", map[string]any{"user": "8", "role": "writer"}, "keeps at least one owner")
	s.refused(dee, "space.setRole", "open", map[string]any{"user": "7", "role": "moderator"}, "your role in this space")

	s.refused(dee, "space.setRole", "closed", bob, "your role in this space")
	if s.query(dee, "access", map[string]any{"space": "closed"})["rescue"] == true {
		t.Error("an administrator may let themselves into a private space")
	}
	s.gone.Store(uint64(ana), true)
	s.ok(dee, "space.setRole", "closed", bob)
	if got := s.ownersOf("closed"); !slices.Equal(got, []string{"7", "8"}) {
		t.Errorf("owners: %v", got)
	}
}

// Forge 68x-3: what a second owner does with what others made: lessons
// someone else made, Volumes and a moderator's channel.
func TestSecondOwnerManages(t *testing.T) {
	s := newStack(t)
	s.ok(ana, "space.create", "ac", map[string]any{"name": "Academy", "template": "academy"})
	s.ok(ana, "lessonSection.add", "sec1", map[string]any{"channel": "ac-lessons", "title": "Start"})
	s.ok(ana, "lesson.add", "l1", map[string]any{"channel": "ac-lessons", "section": "sec1", "title": "First"})
	s.ok(ana, "space.addMember", "ac", map[string]any{"user": "8", "role": "writer"})
	s.ok(ana, "space.addMember", "ac", map[string]any{"user": "9", "role": "moderator"})
	until(t, "Cy moderates", func() bool { return authz.HasRole(t.Context(), user(cy).Principal, "spaceModerator", "ac") })
	s.ok(cy, "channel.create", "ac-more", map[string]any{"name": "more", "space": "ac"})
	s.ok(cy, "channel.create", "ac-old", map[string]any{"name": "old", "space": "ac"})
	until(t, "Bo in both", func() bool {
		return s.get(bo, nexus.EntityMember, "ac-more-8") != nil && s.get(bo, nexus.EntityMember, "ac-old-8") != nil
	})
	s.refused(bo, "channel.archive", "ac-old", map[string]any{}, "manages its space's channels")
	s.ok(ana, "space.setRole", "ac", map[string]any{"user": "8", "role": "owner"})
	s.ok(bo, "lesson.add", "l2", map[string]any{"channel": "ac-lessons", "section": "sec1", "title": "Second"})
	s.ok(bo, "lesson.update", "l1", map[string]any{"title": "First, edited"})
	s.ok(bo, "lesson.publish", "l1", map[string]any{})
	s.ok(bo, "lesson.move", "l1", map[string]any{"section": "sec1", "after": "l2"})
	s.ok(bo, "channel.archive", "ac-old", map[string]any{})
	s.ok(bo, "channel.setStyle", "ac-more", map[string]any{"style": "posts"})
	s.ok(bo, "space.setVolumes", "ac", map[string]any{"volumes": []any{}})
	s.ok(bo, "space.setPermissions", "ac", map[string]any{"role": "moderator", "permissions": map[string]any{"manageChannels": true}})
	s.ok(cy, "space.setDoc", "ac", map[string]any{"title": "Read me"})
	if !authz.May(t.Context(), user(cy).Principal, "space.manageChannels", "ac") {
		t.Error("a moderator was not given manageChannels")
	}
}
