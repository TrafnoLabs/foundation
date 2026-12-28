package impl

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
)

// AddGuest (forge 26j-4a) makes a guest who cannot sign in, reuses the user
// of a member elsewhere, refuses a member of the tenant and one guest past
// the cap, and AddMember turns a guest into a member; Members marks guests.
func TestAddGuest(t *testing.T) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, identity.Models()...); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&identity.Tenant{Model: db.Model{ID: 1}, Name: "Northwind"}, &identity.Tenant{Model: db.Model{ID: 4}, Name: "Elsewhere"},
		&identity.User{Model: db.Model{ID: 1}, Username: "ana", Email: "ana@example.com", PasswordHash: "x"},
		&identity.User{Model: db.Model{ID: 2}, Username: "lee", Email: "Lee@Example.com", PasswordHash: "x"},
		&identity.Membership{TenantID: 1, UserID: 1}, &identity.Membership{TenantID: 4, UserID: 2},
	} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	s := newService(WithDB(gdb), WithMaxGuests(2))
	args := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 1, TenantID: 1}}
	add := func(email, name string) tenantservice.AddGuestResponse {
		return s.AddGuest(tenantservice.AddGuestArgs{ServiceArgs: args, TenantID: 1, Email: email, Name: name})
	}
	gil := add(" Gil@Example.com ", "Gil Moreau")
	if gil.Common.Code != 200 || gil.UserID == 0 {
		t.Fatalf("adding Gil: %+v", gil.Common)
	}
	var u identity.User
	gdb.First(&u, gil.UserID)
	if u.Username != "gil@example.com" || u.DisplayName != "Gil Moreau" || identity.VerifyPassword(u.PasswordHash, "") {
		t.Errorf("Gil's user: %+v", u)
	}
	if again := add("gil@example.com", ""); again.Common.Code != 200 || again.UserID != gil.UserID {
		t.Errorf("adding Gil again: %+v", again)
	}
	if lee := add("lee@example.com", "Lee"); lee.Common.Code != 200 || lee.UserID != 2 {
		t.Errorf("Lee, a member elsewhere, as a guest: %+v", lee)
	}
	if one := add("max@example.com", "Max"); one.Common.Code != 409 || one.Common.ErrorCode != "too_many_guests" {
		t.Errorf("a third guest past the cap of 2: %+v", one.Common)
	}
	if ana := add("ana@example.com", "Ana"); ana.Common.Code != 409 || ana.Common.ErrorCode != "already_member" {
		t.Errorf("a member as a guest: %+v", ana.Common)
	}
	if bad := add("not an address", "?"); bad.Common.Code != 400 {
		t.Errorf("a bad address: %+v", bad.Common)
	}
	m := s.Members(tenantservice.MembersArgs{ServiceArgs: args, TenantID: 1})
	if m.Common.Code != 200 || len(m.Users) != 3 || !m.Guests[gil.UserID] || !m.Guests[2] || m.Guests[1] {
		t.Errorf("members: %+v %v", m.Common, m.Guests)
	}
	if r := s.AddMember(tenantservice.AddMemberArgs{ServiceArgs: args, TenantID: 1, UserID: 2}); r.Common.Code != 200 {
		t.Fatalf("making Lee a member: %+v", r.Common)
	}
	if m := s.Members(tenantservice.MembersArgs{ServiceArgs: args, TenantID: 1}); m.Guests[2] || !m.Guests[gil.UserID] {
		t.Errorf("after making Lee a member: %v", m.Guests)
	}
}

// TestGuestAllowance (forge 68c-2): guests who joined a space count against
// the space guests allowance, apart from the other guests' cap; a member
// joining a space is answered as a member, adding nothing; no allowance
// (global spaces) is unlimited.
func TestGuestAllowance(t *testing.T) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, identity.Models()...); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&identity.Tenant{Model: db.Model{ID: 1}, Name: "Northwind"},
		&identity.User{Model: db.Model{ID: 1}, Username: "ana", Email: "ana@example.com", PasswordHash: "x"},
		&identity.Membership{TenantID: 1, UserID: 1},
	} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	s := newService(WithDB(gdb), WithMaxGuests(1))
	args := features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(1)}
	join := func(email string, allowance int) tenantservice.AddGuestResponse {
		return s.AddGuest(tenantservice.AddGuestArgs{ServiceArgs: args, TenantID: 1, Email: email, Space: true, Allowance: allowance})
	}
	for _, e := range []string{"a@x.org", "b@x.org"} {
		if r := join(e, 2); r.Common.Code != 200 || r.Member {
			t.Fatalf("joining %s: %+v", e, r)
		}
	}
	if r := join("c@x.org", 2); r.Common.Code != 409 || r.Common.ErrorCode != "space_full" || r.Common.Message != "This space is full" {
		t.Fatalf("past the allowance: %+v", r.Common)
	}
	if r := join("ana@example.com", 2); r.Common.Code != 200 || !r.Member || r.UserID != 1 {
		t.Fatalf("a member joining: %+v", r)
	}
	// the other guests' cap is apart
	if r := s.AddGuest(tenantservice.AddGuestArgs{ServiceArgs: args, TenantID: 1, Email: "approver@x.org"}); r.Common.Code != 200 {
		t.Fatalf("an approver past the space guests: %+v", r.Common)
	}
	if r := join("d@x.org", 0); r.Common.Code != 200 {
		t.Fatalf("no allowance: %+v", r.Common)
	}
	var via []string
	gdb.Model(&identity.Membership{}).Where("kind = ?", identity.KindGuest).Order("id").Pluck("via", &via)
	if len(via) != 4 || via[0] != identity.ViaSpace || via[2] != "" {
		t.Fatalf("the guests' via: %q", via)
	}
}

// TestSharedGuest (forge 83d-1): somebody a budget is shared with counts in
// the other guests' cap; a member is answered as one; one who then joins a
// space is a space's guest, and stays when the space goes but something is
// still shared.
func TestSharedGuest(t *testing.T) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, identity.Models()...); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&identity.Tenant{Model: db.Model{ID: 1}, Name: "Northwind"},
		&identity.User{Model: db.Model{ID: 1}, Username: "ana", Email: "ana@example.com", PasswordHash: "x"},
		&identity.Membership{TenantID: 1, UserID: 1},
	} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	s := newService(WithDB(gdb), WithMaxGuests(1))
	args := features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(1)}
	add := func(a tenantservice.AddGuestArgs) tenantservice.AddGuestResponse {
		a.ServiceArgs, a.TenantID = args, 1
		return s.AddGuest(a)
	}
	if r := add(tenantservice.AddGuestArgs{Email: "ana@example.com", Share: true}); r.Common.Code != 200 || !r.Member || r.UserID != 1 {
		t.Fatalf("a member: %+v", r)
	}
	lee := add(tenantservice.AddGuestArgs{Email: "lee@example.com", Share: true})
	if lee.Common.Code != 200 || lee.Member || !identity.SharedGuest(t.Context(), gdb, 1, lee.UserID) {
		t.Fatalf("lee: %+v", lee)
	}
	if r := add(tenantservice.AddGuestArgs{Email: "max@example.com", Share: true}); r.Common.ErrorCode != "too_many_guests" {
		t.Fatalf("past the cap: %+v", r.Common)
	}
	if r := add(tenantservice.AddGuestArgs{Email: "lee@example.com", Space: true, Allowance: 1}); r.Common.Code != 200 || !identity.SpaceGuest(t.Context(), gdb, 1, lee.UserID) {
		t.Fatalf("lee joining a space: %+v", r.Common)
	}
	if r := add(tenantservice.AddGuestArgs{Email: "lee@example.com", Share: true}); r.Common.Code != 200 || !identity.SpaceGuest(t.Context(), gdb, 1, lee.UserID) {
		t.Fatalf("shared with a space's guest: %+v", r.Common)
	}
	if err := identity.KeepShared(t.Context(), gdb, 1, lee.UserID); err != nil || !identity.SharedGuest(t.Context(), gdb, 1, lee.UserID) {
		t.Fatalf("out of the space: %v", err)
	}
}
