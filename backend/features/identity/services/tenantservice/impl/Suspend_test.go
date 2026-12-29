package impl

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
)

// Suspending a tenant (forge 88k-5) closes it at once and takes nothing
// away, and lifting it opens it for everybody as it was.
func TestSuspendAndLift(t *testing.T) {
	ctx := context.Background()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, append(append(identity.Models(), authz.Models()...), catalog.Models()...)...); err != nil {
		t.Fatal(err)
	}
	letters := make(chan factors.Letter, 10)
	factors.InstallMail(func(_ context.Context, l factors.Letter) error { letters <- l; return nil })
	t.Cleanup(func() { tenancy.Set(nil); authz.Install(nil); factors.InstallMail(nil) })
	const admin, olive, max, gus, pia, seller, shop, other, own = 1, 3, 4, 5, 6, 4000, 5000, 50001, 6000
	add := func(rows ...any) {
		t.Helper()
		for _, row := range rows {
			if err := gdb.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	for id, name := range map[uint64]string{admin: "ada", olive: "olive", max: "max", gus: "gus", pia: "pia"} {
		add(&identity.User{Model: db.Model{ID: id}, Username: name, Email: name + "@work.example"})
	}
	for id, name := range map[uint64]string{1: "Axiom", seller: "Seller", shop: "Shop", other: "Other"} {
		add(&identity.Tenant{Model: db.Model{ID: id}, Name: name})
	}
	add(&identity.Tenant{Model: db.Model{ID: own}, Name: "Pia at home", Kind: identity.TenantPersonal, PersonalOf: pia},
		&identity.PrivateAddress{UserID: pia, Address: "pia@home.example"},
		&catalog.Seller{TenantID: seller},
		&identity.Membership{TenantID: 1, UserID: admin},
		&identity.Membership{TenantID: shop, UserID: olive}, &identity.Membership{TenantID: shop, UserID: max},
		&identity.Membership{TenantID: shop, UserID: gus, Kind: identity.KindGuest},
		&identity.Membership{TenantID: other, UserID: max})
	if err := identity.Agreed(gdb).Create(&identity.Membership{TenantID: own, UserID: pia}).Error; err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	identity.ContributeAccess(reg)
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	for _, g := range []authz.GrantArgs{
		{UserID: admin, RoleID: authz.RoleSuperAdmin, Resource: "app"},
		{UserID: olive, RoleID: authz.RoleOwner, Resource: "tenant:5000"},
		{UserID: max, RoleID: authz.RoleOwner, Resource: "tenant:50001"},
		{UserID: pia, RoleID: authz.RoleOwner, Resource: "tenant:6000"},
	} {
		if err := identity.Grant(ctx, gdb, g); err != nil {
			t.Fatal(err)
		}
	}
	pol.Changed()
	quieted := []uint64{}
	removal.Parts.Register(reg, removal.Part{Descriptor: extensions.Descriptor{ID: "test"}, Quiet: func(_ context.Context, id uint64) error { quieted = append(quieted, id); return nil }})
	remover := &removal.Remover{DB: gdb, Registry: reg}

	s := newService(WithDB(gdb))
	as := func(user, tenant uint64) features.ServiceArgs {
		return features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: tenant}}
	}
	may := func(user, tenant uint64) bool {
		return authz.Check(ctx, as(user, tenant).Principal, "tenant.read", authz.Resource("tenant", tenant)).Allowed
	}
	want := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: got %q, want %q", what, got, want)
		}
	}
	code := func(r features.ServiceResponse) string {
		if r.Code < 300 {
			return ""
		}
		return r.ErrorCode
	}
	suspend := func(user, in, tenant uint64, why string) string {
		return code(s.Suspend(tenantservice.SuspendArgs{ServiceArgs: as(user, in), TenantID: tenant, Why: why}).Common)
	}
	lift := func(user, tenant uint64) string {
		return code(s.Lift(tenantservice.LiftArgs{ServiceArgs: as(user, 1), TenantID: tenant, Why: "a mistake"}).Common)
	}
	letter := func() factors.Letter {
		t.Helper()
		select {
		case l := <-letters:
			return l
		case <-time.After(5 * time.Second):
			t.Fatal("nobody was told")
			return factors.Letter{}
		}
	}
	startsIn := func(user, asked uint64) uint64 {
		t.Helper()
		var u identity.User
		gdb.First(&u, user)
		id, _, err := identity.TenantFor(gdb, u, asked)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}

	for _, id := range []uint64{1, features.GlobalTenantID, features.RootTenantID, seller} {
		want("the server's own", suspend(admin, 1, id, "x"), "cannot_suspend")
	}
	want("the one she works in", suspend(admin, shop, shop, "x"), "cannot_suspend")
	want("with no reason", suspend(admin, 1, shop, " "), "invalid_tenant")
	if suspend(olive, shop, other, "x") == "" || suspend(max, other, shop, "x") == "" {
		t.Fatal("an Owner suspended somebody else's tenant")
	}

	want("suspending", suspend(admin, 1, shop, "It sends\nspam"), "")
	want("suspending twice", suspend(admin, 1, shop, "again"), "cannot_suspend")
	if l := letter(); l.To != "olive@work.example" || !strings.Contains(l.Subject, "Shop is suspended") || !strings.Contains(l.Body, "It sends spam") {
		t.Fatalf("the Owner was told %+v", l)
	}
	if may(olive, shop) || !tenancy.Closed(shop) || !tenancy.Suspended(shop) || tenancy.Gone(shop) || !may(max, other) {
		t.Fatal("what is closed is not the suspended tenant alone")
	}
	if startsIn(olive, shop) != 0 || startsIn(max, shop) != other {
		t.Fatal("a session starts in the suspended tenant")
	}
	if only, err := identity.OnlySuspended(gdb, olive); err != nil || !only {
		t.Fatal("she has nowhere to sign in, and why is not known")
	}
	if only, _ := identity.OnlySuspended(gdb, max); only {
		t.Fatal("he has another tenant")
	}
	if why := identity.AccessEnded(ctx, gdb, as(olive, shop).Principal); why != "this tenant is suspended" {
		t.Fatalf("her open window is told %q", why)
	}
	if g, err := identity.GuestTenants(ctx, gdb, gus); err != nil || len(g) != 0 {
		t.Fatalf("a guest still sees %+v (%v)", g, err)
	}
	for range 2 {
		if err := remover.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(quieted) != 1 || quieted[0] != shop {
		t.Fatalf("what runs outside was stopped for %v", quieted)
	}

	list := func(user, in uint64) map[uint64]tenantservice.Summary {
		t.Helper()
		r := s.List(tenantservice.ListArgs{ServiceArgs: as(user, in)})
		want("listing", code(r.Common), "")
		out := map[uint64]tenantservice.Summary{}
		for _, x := range r.Tenants {
			out[x.ID] = x
		}
		return out
	}
	if x := list(admin, 1)[shop]; len(x.Suspensions) != 1 || x.Suspensions[0].ByName != "ada" || x.Members != 3 {
		t.Fatalf("the administrator sees %+v", x)
	}

	want("lifting without the right", lift(max, shop), "access_denied")
	want("lifting", lift(admin, shop), "")
	want("lifting twice", lift(admin, shop), "not_suspended")
	if l := letter(); !strings.Contains(l.Subject, "Shop is open again") {
		t.Fatalf("the Owner was told %+v", l)
	}
	if !may(olive, shop) || tenancy.Closed(shop) || tenancy.OpenSince(shop).IsZero() || startsIn(olive, 0) != shop || identity.AccessEnded(ctx, gdb, as(olive, shop).Principal) != "" {
		t.Fatal("it did not open as it was")
	}
	if x := list(admin, 1)[shop].Suspensions; len(x) != 1 || x[0].LiftedByName != "ada" || x[0].LiftedWhy != "a mistake" {
		t.Fatalf("who lifted it is not kept: %+v", x)
	}

	// Somebody's own: nothing of it is shown, and the account's address,
	// which may be a business's, hears nothing of it
	want("suspending a personal one", suspend(admin, 1, own, "x"), "")
	if l := letter(); l.To != "pia@home.example" {
		t.Fatalf("it was told to %s", l.To)
	}
	if name := list(admin, 1)[own].Name; strings.Contains(name, "home") {
		t.Fatalf("it is listed as %q", name)
	}

	// Deleted while suspended, and brought back: still suspended
	want("suspending again", suspend(admin, 1, shop, "again"), "")
	want("deleting it", code(s.Delete(tenantservice.DeleteArgs{ServiceArgs: as(admin, 1), TenantID: shop}).Common), "")
	if tenancy.Suspended(shop) || !tenancy.Closed(shop) {
		t.Fatal("a deleted one is only suspended")
	}
	want("bringing it back", code(s.Restore(tenantservice.RestoreArgs{ServiceArgs: as(admin, 1), TenantID: shop}).Common), "")
	if !tenancy.Suspended(shop) {
		t.Fatal("deleting it lifted it")
	}
}
