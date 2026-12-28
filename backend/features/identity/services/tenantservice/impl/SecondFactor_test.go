package impl

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
)

// Only a tenant's Owner, who has a second step, asks for one there; those it
// asks and who have none are told once, when it is widened (forge 88l-6).
func TestTenantSecondFactor(t *testing.T) {
	ctx := context.Background()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, append(identity.Models(), authz.Models()...)...); err != nil {
		t.Fatal(err)
	}
	const owner, admin, member, guest = 3, 4, 5, 6
	for _, row := range []any{
		&identity.Tenant{Model: db.Model{ID: 4}, Name: "Bakery"},
		&identity.User{Model: db.Model{ID: owner}, Username: "olive"}, &identity.User{Model: db.Model{ID: admin}, Username: "ada"},
		&identity.User{Model: db.Model{ID: member}, Username: "max"}, &identity.User{Model: db.Model{ID: guest}, Username: "gus"},
		&identity.Membership{TenantID: 4, UserID: owner}, &identity.Membership{TenantID: 4, UserID: admin}, &identity.Membership{TenantID: 4, UserID: member},
		&identity.Membership{TenantID: 4, UserID: guest, Kind: identity.KindGuest},
	} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	identity.ContributeAccess(reg)
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	for user, role := range map[uint64]uint64{owner: authz.RoleOwner, admin: authz.RoleAdmin, member: authz.RoleEditor} {
		if _, err := pol.Grant(ctx, gdb, authz.GrantArgs{UserID: user, RoleID: role, Resource: "tenant:4"}); err != nil {
			t.Fatal(err)
		}
	}
	pol.Changed()
	var told []uint64
	factors.Install(func(_ context.Context, u identity.User, n factors.Notice) {
		if n.Kind != factors.TenantAsks || n.Tenant != "Bakery" {
			t.Errorf("told %+v", n)
		}
		told = append(told, u.ID)
	})
	t.Cleanup(func() { factors.Install(nil) })

	s := newService(WithDB(gdb))
	do := func(user uint64, whom string, code uint, why string, tells ...uint64) tenantservice.SecondFactorResponse {
		t.Helper()
		told = nil
		args := tenantservice.SecondFactorArgs{TenantID: 4}
		// Signed in to another tenant: the Owner is asked about this one
		args.Principal = features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: 9}
		if whom != "read" {
			args.For = &whom
		}
		r := s.SecondFactor(args)
		if uint(r.Common.Code) != code || r.Common.ErrorCode != why || !slices.Equal(told, tells) {
			t.Fatalf("%q by %d: %d %s, told %v", whom, user, r.Common.Code, r.Common.ErrorCode, told)
		}
		return r
	}
	do(member, "read", 403, "access_denied")
	if r := do(admin, "read", 200, ""); r.Owner || r.Without != nil {
		t.Fatalf("an administrator reads %+v", r)
	}
	do(admin, identity.AsksMembers, 403, "not_owner")
	do(owner, identity.AsksMembers, 403, identity.NeedsSecondStep)
	now := time.Now()
	if err := gdb.Create(&identity.Factor{UserID: owner, Kind: identity.FactorApp, Name: "Phone", ConfirmedAt: &now}).Error; err != nil {
		t.Fatal(err)
	}
	do(owner, "everybody", 400, "invalid_tenant")
	r := do(owner, identity.AsksAdministrators, 200, "", admin)
	if !r.Owner || !slices.Equal(r.Without, []uint64{admin, member}) || r.From == nil || r.From.Before(now.AddDate(0, 0, 13)) {
		t.Fatalf("asking administrators: %+v", r)
	}
	do(owner, identity.AsksAdministrators, 200, "")
	do(owner, identity.AsksMembers, 200, "", admin, member)
	if r := do(owner, identity.AsksNobody, 200, ""); r.From != nil {
		t.Fatalf("asking nobody: %+v", r)
	}
}
