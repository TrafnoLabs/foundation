package impl

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
)

// Deleting a tenant (forge 88k-10) closes it at once for everybody in
// it, and bringing it back gives each of them what they had.
func TestDeleteAndRestore(t *testing.T) {
	ctx := context.Background()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, append(append(identity.Models(), authz.Models()...), catalog.Models()...)...); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tenancy.Set(nil) })
	const admin, olive, max, gus, claude, shop, other = 1, 3, 4, 5, 6, 5000, 50001
	add := func(rows ...any) {
		t.Helper()
		for _, row := range rows {
			if err := gdb.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	add(&identity.Tenant{Model: db.Model{ID: 1}, Name: "Axiom"}, &identity.Tenant{Model: db.Model{ID: shop}, Name: "Shop"}, &identity.Tenant{Model: db.Model{ID: other}, Name: "Other"},
		&identity.Membership{TenantID: 1, UserID: admin},
		&identity.Membership{TenantID: shop, UserID: olive}, &identity.Membership{TenantID: shop, UserID: max},
		&identity.Membership{TenantID: shop, UserID: gus, Kind: identity.KindGuest}, &identity.Membership{TenantID: shop, UserID: claude, Kind: identity.KindHelper},
		&identity.Membership{TenantID: other, UserID: max})
	for id, name := range map[uint64]string{admin: "ada", olive: "olive", max: "max", gus: "gus", claude: "claude"} {
		add(&identity.User{Model: db.Model{ID: id}, Username: name})
	}
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	identity.ContributeAccess(reg)
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	for _, g := range []authz.GrantArgs{
		{UserID: admin, RoleID: authz.RoleSuperAdmin, Resource: "app"},
		{UserID: olive, RoleID: authz.RoleOwner, Resource: "tenant:5000"},
		{UserID: max, RoleID: authz.RoleEditor, Resource: "tenant:5000"},
		{UserID: max, RoleID: authz.RoleOwner, Resource: "tenant:50001"},
	} {
		if err := identity.Grant(ctx, gdb, g); err != nil {
			t.Fatal(err)
		}
	}
	add(&authz.TenantGroup{Model: db.Model{ID: 70}, TenantID: shop, Name: "Sellers"}, &authz.GroupMember{GroupID: 70, UserID: max})
	pol.Changed()

	s := newService(WithDB(gdb))
	as := func(user, tenant uint64) features.ServiceArgs {
		return features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: tenant}}
	}
	may := func(user, tenant uint64) bool {
		return authz.Check(ctx, as(user, tenant).Principal, "tenant.read", authz.Resource("tenant", tenant)).Allowed
	}
	code := func(r features.ServiceResponse) string {
		if r.Code < 300 {
			return ""
		}
		return r.ErrorCode
	}
	want := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: got %q, want %q", what, got, want)
		}
	}
	remove := func(user, tenant uint64) string {
		return code(s.Delete(tenantservice.DeleteArgs{ServiceArgs: as(user, tenant), TenantID: tenant}).Common)
	}
	count := func(model any, where string, a ...any) (n int64) {
		t.Helper()
		if err := gdb.Model(model).Where(where, a...).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}

	for id, no := range map[uint64]string{1: "default_tenant", features.GlobalTenantID: "global_tenant", features.RootTenantID: "root_tenant"} {
		want("deleting the deployment's own", remove(admin, id), no)
	}
	if remove(max, shop) == "" {
		t.Fatal("an Editor deleted the tenant")
	}
	sub := &catalog.Entitlement{TenantID: shop, SellerID: 1, Subscription: "s1", Item: "shop", Status: "active"}
	add(sub)
	want("a subscription that renews", remove(olive, shop), "tenant_paid")
	gdb.Model(sub).Update("ends", true)

	grants := count(&authz.RoleGrant{}, "resource LIKE ? AND helping = ?", "tenant:5000%", false)
	want("deleting", remove(olive, shop), "")
	if may(olive, shop) || may(max, shop) || !tenancy.Closed(shop) || tenancy.Gone(shop) {
		t.Fatal("a deleted tenant is still open")
	}
	if !may(max, other) || tenancy.Closed(other) {
		t.Fatal("another tenant closed too")
	}
	if n := count(&identity.Membership{}, "tenant_id = ?", shop); n != 0 {
		t.Fatalf("%d are still in it", n)
	}
	if n := count(&authz.TenantGroup{}, "tenant_id = ?", shop); n != 0 {
		t.Fatal("its groups are still there")
	}

	list := func(user uint64) tenantservice.RemovalsResponse {
		t.Helper()
		r := s.Removals(tenantservice.RemovalsArgs{ServiceArgs: as(user, 1)})
		want("listing", code(r.Common), "")
		return r
	}
	mine, all := list(olive), list(admin)
	if len(mine.Removals) != 1 || mine.All || !mine.Removals[0].CanRestore || mine.Removals[0].People != 3 || mine.Removals[0].Snapshot != "" || !all.All || len(all.Removals) != 1 {
		t.Fatalf("the lists are %+v and %+v", mine, all)
	}
	if n := len(list(max).Removals); n != 0 {
		t.Fatal("a member who did not own it sees it")
	}
	want("bringing it back as a member", code(s.Restore(tenantservice.RestoreArgs{ServiceArgs: as(max, other), TenantID: shop}).Common), "removal_not_found")
	want("removing it, not confirmed", code(s.RemoveNow(tenantservice.RemoveNowArgs{ServiceArgs: as(olive, 1), TenantID: shop}).Common), "confirm_needed")

	due := func(tenant uint64) time.Time {
		t.Helper()
		var r identity.Removal
		if err := gdb.Where("subject = ?", tenant).Order("id DESC").First(&r).Error; err != nil {
			t.Fatal(err)
		}
		return r.RemoveAt
	}
	if at := due(shop); time.Until(at) < identity.KeepDeleted-time.Hour {
		t.Fatalf("removed on %v", at)
	}

	want("bringing it back", code(s.Restore(tenantservice.RestoreArgs{ServiceArgs: as(olive, 1), TenantID: shop}).Common), "")
	pol.Changed()
	if !may(olive, shop) || !may(max, shop) || tenancy.Closed(shop) || tenancy.OpenSince(shop).IsZero() {
		t.Fatal("it is not as it was")
	}
	if n := count(&authz.RoleGrant{}, "resource LIKE ?", "tenant:5000%"); n != grants {
		t.Fatalf("%d grants of %d came back", n, grants)
	}
	if count(&identity.Membership{}, "tenant_id = ? AND kind = ?", shop, identity.KindGuest) != 1 || count(&identity.Membership{}, "tenant_id = ? AND kind = ?", shop, identity.KindHelper) != 0 {
		t.Fatal("its guest is not back, or who helped is")
	}
	if count(&authz.GroupMember{}, "group_id = 70 AND user_id = ?", max) != 1 {
		t.Fatal("its groups did not come back")
	}
	if n := len(list(olive).Removals); n != 0 {
		t.Fatal("it is still listed")
	}

	// Again, and removed: there is no way back once that began
	want("deleting again", remove(olive, shop), "")
	gdb.Model(&identity.Removal{}).Where("subject = ?", shop).Update("state", identity.RemovalRunning)
	want("bringing it back too late", code(s.Restore(tenantservice.RestoreArgs{ServiceArgs: as(admin, 1), TenantID: shop}).Common), "removal_begun")
	if r := list(olive).Removals; len(r) != 1 || r[0].CanRestore {
		t.Fatalf("while it is removed its owner sees %+v", r)
	}

	// What of a trial was warned of long before goes at once (forge
	// 88k-4b), but only when Axiom itself deletes it
	now := time.Now().UTC().Truncate(time.Second)
	ask := func(p features.Principal) tenantservice.DeleteArgs {
		return tenantservice.DeleteArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: p}, TenantID: other, RemoveAt: now}
	}
	want("deleting at once as a person", code(s.Delete(ask(as(max, other).Principal)).Common), "")
	if at := due(other); time.Until(at) < identity.KeepDeleted-time.Hour {
		t.Fatalf("a person's is removed on %v", at)
	}
	want("bringing it back", code(s.Restore(tenantservice.RestoreArgs{ServiceArgs: as(max, 1), TenantID: other}).Common), "")
	want("deleting at once", code(s.Delete(ask(features.ServicePrincipal(other))).Common), "")
	if at := due(other); !at.Equal(now) {
		t.Fatalf("Axiom's is removed on %v", at)
	}
}
