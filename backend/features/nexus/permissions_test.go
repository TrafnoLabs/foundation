package nexus_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"github.com/SgtFlame/foundation/backend/features/nexus/spaceaccess"
)

// customRole makes one of the tenant's own roles, as the Role Editor does.
func (s *stack) customRole(name string, perms ...string) string {
	s.t.Helper()
	encoded, _ := json.Marshal(perms)
	row := authz.CustomRole{TenantID: 1, Name: name, Permissions: string(encoded), Revision: 1}
	if err := s.pol.DB().Create(&row).Error; err != nil {
		s.t.Fatal(err)
	}
	s.pol.Changed()
	return fmt.Sprint("role:", row.ID)
}

// Forge 68x-1: what each space role may do, command by command, through a
// membership and through an audience, is what the four ranks gave before.
func TestSpacePermissionMatrix(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	if _, err := s.pol.Grant(ctx, nil, authz.GrantArgs{UserID: cy, RoleID: authz.RoleEditor, Resource: "tenant:1"}); err != nil {
		t.Fatal(err)
	}
	editor := fmt.Sprint("role:", authz.RoleEditor)
	// Each command and the least role it takes; the refusal is about the
	// role, whatever else is wrong with the arguments
	commands := []struct {
		command string
		args    map[string]any
		from    int // 1 viewer, 2 writer, 3 moderator, 4 owner
	}{
		{"message.post", map[string]any{"channel": "%s-general", "text": "hi"}, 2},
		{"message.pin", map[string]any{}, 3},
		{"channel.create", map[string]any{"name": "more", "space": "%s"}, 3},
		{"space.addMember", map[string]any{"user": "77", "role": "viewer"}, 3},
		{"space.setDoc", map[string]any{"title": "Read me"}, 3},
		{"space.setDMs", map[string]any{"dms": "members"}, 3},
		{"invite.create", map[string]any{"role": "viewer"}, 3},
		{"badge.save", map[string]any{"space": "%s", "name": "Helper", "icon": "star"}, 3},
		{"space.addMember", map[string]any{"user": "78", "role": "moderator"}, 4},
		{"space.setPermissions", map[string]any{"role": "writer", "permissions": map[string]any{"pin": true}}, 4},
		{"space.setAudiences", map[string]any{"audiences": []any{}}, 4},
		{"channel.move", map[string]any{"after": "%s-second"}, 4},
		{"channel.rename", map[string]any{"name": "lobby"}, 4},
		{"channel.archive", map[string]any{}, 4},
		{"space.setRole", map[string]any{"user": "79", "role": "owner"}, 4},
	}
	n := 0
	for rank, role := range []string{"", "viewer", "writer", "moderator", "owner"} {
		if role == "" {
			continue
		}
		for via, who := range map[string]uint64{"member": bo, "audience": cy} {
			if role == "owner" && via == "audience" {
				continue // an audience never makes an owner
			}
			sp := "mx-" + role + "-" + via
			s.ok(ana, "space.create", sp, map[string]any{"name": sp, "private": true})
			s.ok(ana, "space.addMember", sp, map[string]any{"user": "79", "role": "viewer"})
			if role == "owner" { // a second owner does exactly what the first may (forge 68x-3)
				s.ok(ana, "space.addMember", sp, map[string]any{"user": fmt.Sprint(who), "role": "viewer"})
				s.ok(ana, "space.setRole", sp, map[string]any{"user": fmt.Sprint(who), "role": role})
			} else if via == "member" {
				s.ok(ana, "space.addMember", sp, map[string]any{"user": fmt.Sprint(who), "role": role})
			} else {
				s.ok(ana, "space.setAudiences", sp, map[string]any{"audiences": []any{map[string]any{"who": editor, "role": role}}})
				s.ok(who, "space.join", sp, map[string]any{})
			}
			until(t, "in general of "+sp, func() bool {
				return s.get(ana, nexus.EntityMember, fmt.Sprint(sp, "-general-", who)) != nil
			})
			s.ok(ana, "channel.create", sp+"-second", map[string]any{"name": "second", "space": sp})
			s.ok(ana, "message.post", sp+"-first", map[string]any{"channel": sp + "-general", "text": "Read me first"})
			for _, c := range commands {
				n++
				raw, _ := json.Marshal(c.args)
				var args map[string]any
				_ = json.Unmarshal([]byte(strings.ReplaceAll(string(raw), "%s", sp)), &args)
				target := sp
				switch c.command {
				case "message.post", "badge.make":
					target = fmt.Sprint("mx", n)
				}
				if c.command == "message.pin" {
					target = sp + "-first"
				}
				if slices.Contains([]string{"channel.move", "channel.rename", "channel.archive"}, c.command) {
					target = sp + "-general"
				}
				if c.command == "channel.create" {
					target = sp + "-more"
				}
				res := s.do(who, c.command, target, args)
				if got := res.Common.Code < 300; got != (rank >= c.from) {
					t.Errorf("%s as %s by %s: allowed %v, want %v (%s %v)", c.command, role, via, got, rank >= c.from, res.Common.Message, res.Problems)
				}
			}
		}
	}

	// A tenant's Editor, whose role takes every write in it, holds none of
	// them in a space they are not in
	p := user(cy).Principal
	s.ok(ana, "space.create", "mx-none", map[string]any{"name": "None"})
	for _, a := range spaceaccess.ResourceType().Actions {
		if authz.May(ctx, p, "space."+a.Name, "mx-none") {
			t.Errorf("an Editor holds space.%s in a space they are not in", a.Name)
		}
	}
}

// Forge 68x-2: a tenant's custom role in a space holds exactly its
// permissions there, given to a person, by an audience and by an invite;
// and a space's owner turns single permissions on or off for a role there,
// and nowhere else.
func TestSpaceCustomRoles(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	janitor := s.customRole("Janitor", "space.react", "space.removePosts", "space.resolveReports")
	helper := s.customRole("People helper", "space.post", "space.manageMembers")
	plain := s.customRole("Not for spaces", "conversation.read")
	may := func(who uint64, perm, sp string) bool {
		s.settle()
		return authz.May(ctx, user(who).Principal, "space."+perm, sp)
	}
	s.ok(ana, "space.create", "cr", map[string]any{"name": "Custom"})
	s.ok(ana, "space.create", "other", map[string]any{"name": "Other"})

	// Given to a person
	s.refused(ana, "space.addMember", "cr", map[string]any{"user": fmt.Sprint(bo), "role": plain}, "one of the tenant's space roles")
	s.ok(ana, "space.addMember", "cr", map[string]any{"user": fmt.Sprint(bo), "role": janitor})
	if m := s.get(ana, nexus.EntitySpaceMember, "cr-8"); str(m, "role") != "custom" || "role:"+str(m, "customRole") != janitor {
		t.Fatalf("Bo's membership: %s", m)
	}
	for perm, want := range map[string]bool{"removePosts": true, "resolveReports": true, "react": true, "post": false, "invite": false, "makeChannels": false, "block": false} {
		if may(bo, perm, "cr") != want {
			t.Errorf("a janitor's %s: want %v", perm, want)
		}
	}
	if may(bo, "removePosts", "other") {
		t.Error("the role reaches another space")
	}
	until(t, "Bo in general", func() bool { return s.get(ana, nexus.EntityMember, "cr-general-8") != nil })
	s.refused(bo, "message.post", "cr-m1", map[string]any{"channel": "cr-general", "text": "hi"}, "does not let you start messages")
	s.refused(bo, "invite.create", "cr", map[string]any{"role": "viewer"}, "your role in this space")
	acc := s.query(bo, "access", map[string]any{"space": "cr"})
	if acc["roleName"] != "Janitor" {
		t.Errorf("Bo's access: %v", acc)
	}

	// Someone who manages members, but not roles, gives only what they hold
	s.ok(ana, "space.addMember", "cr", map[string]any{"user": fmt.Sprint(cy), "role": helper})
	s.refused(cy, "space.addMember", "cr", map[string]any{"user": fmt.Sprint(dee), "role": "moderator"}, "may not give the role")
	s.refused(cy, "space.setRole", "cr", map[string]any{"user": fmt.Sprint(bo), "role": "viewer"}, "you may not")
	s.refused(cy, "space.setPermissions", "cr", map[string]any{"role": helper, "permissions": map[string]any{"invite": true}}, "does not let you change what roles may do")

	// Per space: writers of cr no longer post, those of other do
	s.ok(ana, "space.setRole", "cr", map[string]any{"user": fmt.Sprint(bo), "role": "writer"})
	s.ok(ana, "space.addMember", "other", map[string]any{"user": fmt.Sprint(bo), "role": "writer"})
	s.refused(ana, "space.setPermissions", "cr", map[string]any{"role": "owner", "permissions": map[string]any{"post": false}}, "owner's role never changes")
	s.refused(ana, "space.setPermissions", "cr", map[string]any{"role": "writer", "permissions": map[string]any{"fly": true}}, "there is no permission fly")
	s.refused(ana, "space.setPermissions", "cr", map[string]any{"role": plain, "permissions": map[string]any{"post": true}}, "there is no space role")
	s.ok(ana, "space.setPermissions", "cr", map[string]any{"role": "writer", "permissions": map[string]any{"post": false, "resolveReports": true, "react": true}})
	if may(bo, "post", "cr") || !may(bo, "resolveReports", "cr") || !may(bo, "post", "other") || may(bo, "resolveReports", "other") {
		t.Error("the change did not hold there and only there")
	}
	if got, _ := json.Marshal(s.get(ana, nexus.EntitySpace, "cr")["rolePermissions"]); string(got) != `{"writer":{"post":false,"resolveReports":true}}` {
		t.Errorf("only differences are kept: %s", got)
	}
	s.refused(bo, "message.post", "cr-m2", map[string]any{"channel": "cr-general", "text": "hi"}, "does not let you start messages")

	// Writers now help manage the space: the app's Space moderator follows,
	// and goes again with a reset
	mods := func() bool { return authz.HasRole(ctx, user(bo).Principal, "spaceModerator", "cr") }
	until(t, "Bo holds Space moderator", mods)
	s.ok(ana, "space.setPermissions", "cr", map[string]any{"role": "writer", "reset": true})
	until(t, "Bo holds it no more", func() bool { return !mods() })
	if !may(bo, "post", "cr") {
		t.Error("the reset did not bring post back")
	}

	// By an audience, and by an invite
	if _, err := s.pol.Grant(ctx, nil, authz.GrantArgs{UserID: dee, RoleID: authz.RoleEditor, Resource: "tenant:1"}); err != nil {
		t.Fatal(err)
	}
	s.ok(ana, "space.setAudiences", "cr", map[string]any{"audiences": []any{map[string]any{"who": fmt.Sprint("role:", authz.RoleEditor), "role": janitor}}})
	if !may(dee, "removePosts", "cr") || may(dee, "post", "cr") {
		t.Error("the audience's custom role")
	}
	s.ok(ana, "invite.create", "cr", map[string]any{"role": helper, "email": "eve@example.com"})
	s.refused(ana, "invite.create", "cr", map[string]any{"role": helper, "kind": "open"}, "never invited by link")
	if i := s.find(ana, nexus.EntityInvite, map[string]any{"space": "cr"}); len(i) != 1 || "role:"+str(i[0], "customRole") != helper {
		t.Errorf("the invite: %s", i)
	}

	// A role that no longer exists gives nothing at the next request
	s.ok(ana, "space.setRole", "cr", map[string]any{"user": fmt.Sprint(bo), "role": janitor})
	if !may(bo, "removePosts", "cr") {
		t.Fatal("Bo is a janitor again")
	}
	s.pol.DB().Where("name = ?", "Janitor").Delete(&authz.CustomRole{})
	s.pol.Changed()
	if may(bo, "removePosts", "cr") {
		t.Error("a deleted role still gives its permissions")
	}
	s.ok(ana, "space.setRole", "cr", map[string]any{"user": fmt.Sprint(bo), "role": "viewer"})

	// A guest never holds what gives roles, whatever their role
	g := user(bo).Principal
	g.Guest = true
	held := spaceaccess.Find(ctx, g, map[string]any{"_id": "cr", "owner": "7", "rolePermissions": map[string]any{"viewer": map[string]any{"manageRoles": true, "attach": true}}}, map[string]any{"role": "viewer"})
	can := spaceaccess.Can(ctx, g, "cr", held)
	if can["manageRoles"] || !can["attach"] {
		t.Errorf("a guest's: %v", can)
	}
}
