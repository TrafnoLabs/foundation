package impl

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/userservice"
)

// Only a Super Administrator takes somebody's second step away, never
// their own, and it is kept in the audit (forge 88l-2).
func TestResetFactors(t *testing.T) {
	ctx := context.Background()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, append(identity.Models(), authz.Models()...)...); err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	identity.ContributeAccess(reg)
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	now := time.Now()
	for _, row := range []any{
		&identity.Tenant{Model: db.Model{ID: 1}, Name: "Northwind"},
		&identity.User{Model: db.Model{ID: 7}, Username: "sue", PasswordHash: "x"},
		&identity.User{Model: db.Model{ID: 8}, Username: "owen", PasswordHash: "x"},
		&identity.User{Model: db.Model{ID: 9}, Username: "dana", PasswordHash: "x"},
		&identity.Membership{TenantID: 1, UserID: 7}, &identity.Membership{TenantID: 1, UserID: 8}, &identity.Membership{TenantID: 1, UserID: 9},
		&identity.Factor{UserID: 9, Kind: identity.FactorApp, Sealed: "x", ConfirmedAt: &now},
		&identity.RecoveryCode{UserID: 9, Hash: "x"},
	} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []authz.GrantArgs{
		{UserID: 7, RoleID: authz.RoleSuperAdmin, Resource: "app"},
		{UserID: 8, RoleID: authz.RoleOwner, Resource: "tenant:1"},
	} {
		if _, err := pol.Grant(ctx, nil, g); err != nil {
			t.Fatal(err)
		}
	}
	s := newService(WithDB(gdb))
	reset := func(by, who uint64) userservice.ResetFactorsResponse {
		return s.ResetFactors(userservice.ResetFactorsArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: by, TenantID: 1}}, UserID: who})
	}
	for _, by := range []uint64{8, 9} {
		if r := reset(by, 9); r.Common.Code != 403 {
			t.Errorf("user %d: %+v", by, r.Common)
		}
	}
	if r := reset(7, 7); r.Common.Code != 409 {
		t.Errorf("their own: %+v", r.Common)
	}
	if r := reset(7, 9); r.Common.Code != 200 || r.User.SecondStep {
		t.Fatalf("a Super Administrator: %+v", r)
	}
	var n, codes, audits int64
	gdb.Model(&identity.Factor{}).Count(&n)
	gdb.Model(&identity.RecoveryCode{}).Count(&codes)
	gdb.Model(&authz.AccessAudit{}).Where("kind = ? AND user_id = 9 AND actor_id = 7", authz.AuditSecondStep).Count(&audits)
	var u identity.User
	gdb.First(&u, 9)
	if n+codes != 0 || audits != 1 || !u.MustSetUp {
		t.Errorf("%d methods, %d codes and %d audits are left; must set up: %v", n, codes, audits, u.MustSetUp)
	}
	if u.ProveAddress { // no personal tenant: nothing is asked
		t.Error("asked for a private address")
	}

	// With one, neither a reset nor a new password by somebody else opens it
	// (forge 79a-3): the next sign-in asks for a code from the private address
	tx := identity.Agreed(gdb)
	for _, row := range []any{&identity.Tenant{Model: db.Model{ID: 2}, Name: "Dana's own", Kind: identity.TenantPersonal, PersonalOf: 9}, &identity.Membership{TenantID: 2, UserID: 9}, &identity.PrivateAddress{UserID: 9, Address: "dana@home.example"}} {
		if err := tx.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	asked := func() bool {
		var u identity.User
		gdb.First(&u, 9)
		gdb.Model(&identity.User{}).Where("id = 9").Update("prove_address", false)
		return u.ProveAddress
	}
	if r := reset(7, 9); r.Common.Code != 200 || !asked() {
		t.Errorf("a reset does not ask for the address: %+v", r.Common)
	}
	change := func(by uint64, args userservice.UpdateArgs) bool {
		t.Helper()
		args.UserID, args.ServiceArgs = 9, features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: by, TenantID: 1}}
		r := s.Update(args)
		if r.Common.Code != 200 {
			t.Fatalf("%+v", r.Common)
		}
		return asked()
	}
	name := "Dana M"
	if !change(7, userservice.UpdateArgs{Password: "a new long password"}) || change(7, userservice.UpdateArgs{DisplayName: &name}) {
		t.Error("a password set by an administrator asks for the address, and a name does not")
	}
}
