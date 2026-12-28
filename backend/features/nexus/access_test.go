package nexus_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"github.com/SgtFlame/foundation/backend/features/notifications"
)

// Forge 68f-1: what a space's Access tab reads and does beyond 68a's and
// 68c's commands. Owners and moderators get the tenant's facts (allowance,
// guests, members, roles, the invite sender) and everyone their own role; a
// viewer asks to write, the moderators are told, and an answer either way
// clears the ask; Block on People blocks a guest's own address.
func TestSpaceAccess(t *testing.T) {
	s := newStack(t)
	s.ok(ana, "space.create", "acc", map[string]any{"name": "Access"})
	s.ok(ana, "space.addMember", "acc", map[string]any{"user": fmt.Sprint(bo), "role": "viewer"})
	s.ok(ana, "space.addMember", "acc", map[string]any{"user": fmt.Sprint(cy), "role": "moderator"})
	s.ok(ana, "space.addMember", "acc", map[string]any{"user": "53", "role": "writer"}) // a guest
	until(t, "Cy's moderator role", func() bool { return authz.HasRole(t.Context(), user(cy).Principal, "spaceModerator", "acc") })

	// The facts: the owner's and a moderator's in full, a viewer's role only
	until(t, "the owner's facts", func() bool {
		a := s.query(ana, "access", map[string]any{"space": "acc"})
		return a["manage"] == true && a["owner"] == true && a["role"] == "owner" && fmt.Sprint(a["guests"]) == "2" && fmt.Sprint(a["members"]) == "3" &&
			fmt.Sprint(a["allowance"]) == "100" && a["sender"] == "deployment" && a["joinBase"] == "https://chat.example.com/join/" && fmt.Sprint(a["guestUsers"]) == "[53]" && fmt.Sprint(a["outsiders"]) == "[53]"
	})
	if a := s.query(cy, "access", map[string]any{"space": "acc"}); a["manage"] != true || a["owner"] != false || a["role"] != "moderator" {
		t.Fatalf("the moderator's facts: %v", a)
	}
	v := s.query(bo, "access", map[string]any{"space": "acc"})
	if v["role"] != "viewer" || v["manage"] != false || v["guests"] != nil || v["roles"] != nil {
		t.Fatalf("a viewer's facts: %v", v)
	}
	if a := s.query(bo, "access", map[string]any{"space": "nowhere"}); a["found"] != false {
		t.Fatalf("a missing space: %v", a)
	}

	// Ask to write: the moderators are told; declining clears the ask
	s.refused(cy, "space.askToWrite", "acc", nil, "you can already write here")
	s.ok(bo, "space.askToWrite", "acc", nil)
	s.ok(bo, "space.askToWrite", "acc", nil) // asked already: nothing changes
	until(t, "Bo's ask", func() bool { return s.query(bo, "access", map[string]any{"space": "acc"})["asked"] == true })
	if q := s.query(bo, "channels", map[string]any{}); !strings.Contains(fmt.Sprint(q["spaces"]), "asked:true") {
		t.Fatalf("Bo's channels do not say he asked: %v", q["spaces"])
	}
	if blank(str(s.get(ana, nexus.EntitySpaceMember, fmt.Sprintf("acc-%d", bo)), "askedAt")) {
		t.Fatal("the ask is not on the membership")
	}
	told := func(who uint64) bool {
		v, _, fail := s.subs.Once(user(who), notifications.MineQuery, []byte("{}"))
		if fail != nil {
			t.Fatal(fail.Message)
		}
		b, _ := json.Marshal(v)
		return strings.Contains(string(b), "A viewer asks to write in Access")
	}
	until(t, "the moderator told", func() bool { return told(cy) })
	until(t, "the owner told", func() bool { return told(ana) })
	s.ok(cy, "space.setRole", "acc", map[string]any{"user": fmt.Sprint(bo), "role": "viewer"})
	until(t, "the ask declined", func() bool {
		m := s.get(ana, nexus.EntitySpaceMember, fmt.Sprintf("acc-%d", bo))
		return blank(str(m, "askedAt")) && str(m, "role") == "viewer"
	})

	// Asked again, and let write
	s.ok(bo, "space.askToWrite", "acc", nil)
	until(t, "asked again", func() bool { return s.query(bo, "access", map[string]any{"space": "acc"})["asked"] == true })
	s.ok(cy, "space.setRole", "acc", map[string]any{"user": fmt.Sprint(bo), "role": "writer"})
	until(t, "Bo writes", func() bool {
		m := s.get(ana, nexus.EntitySpaceMember, fmt.Sprintf("acc-%d", bo))
		return blank(str(m, "askedAt")) && str(m, "role") == "writer"
	})
	s.refused(bo, "space.askToWrite", "acc", nil, "you can already write here")

	// Block on People: a guest's own address, never a member's
	s.refused(cy, "block.create", "acc", map[string]any{"user": fmt.Sprint(bo)}, "only a guest's address")
	s.refused(bo, "block.create", "acc", map[string]any{"user": "60"}, "does not let you block")
	s.ok(cy, "block.create", "acc", map[string]any{"user": "60", "reason": "spam"})
	until(t, "the guest's address blocked", func() bool {
		got := s.find(ana, nexus.EntityBlock, map[string]any{"space": "acc"})
		return len(got) == 1 && str(got[0], "email") == "dee@outside.org"
	})
}
