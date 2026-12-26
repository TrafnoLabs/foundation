package authz

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// TestTypeOfAnApp: a type that belongs to an app is held only where the app
// is installed, a Super Administrator included, and lacking the app stops
// nobody from granting roles (forge 394a).
func TestTypeOfAnApp(t *testing.T) {
	ctx := context.Background()
	pol := testPolicy(t)
	ResourceTypes.Register(pol.registry, ResourceType{
		Descriptor: extensions.Descriptor{ID: "toy"}, Parent: "tenant", App: "toys",
		Actions: []Action{{Name: "read", Class: ClassRead}, {Name: "write", Class: ClassWrite}, {Name: "wind", Class: ClassSelf}},
	})
	for _, g := range []GrantArgs{
		{UserID: 1, RoleID: RoleSuperAdmin, Resource: "app"}, {UserID: 2, RoleID: RoleAdmin, Resource: "tenant:1"},
		{UserID: 2, RoleID: RoleAdmin, Resource: "tenant:3"},
	} {
		if _, err := pol.Grant(ctx, nil, g); err != nil {
			t.Fatal(err)
		}
	}
	in := func(user, tenant uint64) features.Principal {
		return features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: tenant}
	}
	may := func(user, tenant uint64, action string) bool {
		return pol.Explain(ctx, in(user, tenant), action, Resource("tenant", tenant)).Allowed
	}
	if !may(2, 1, "toy.write") {
		t.Fatal("without a catalog the type is held back")
	}

	var three atomic.Bool // whether tenant 3 has the app too
	SetApps(func(tenant uint64, app string) bool {
		return app == "toys" && (tenant == 1 || tenant == 3 && three.Load())
	})
	defer SetApps(nil)
	for _, c := range []struct {
		user, tenant uint64
		allowed      bool
	}{{1, 1, true}, {1, 3, false}, {2, 1, true}, {2, 3, false}} {
		for _, action := range []string{"toy.read", "toy.write", "toy.wind"} {
			if got := may(c.user, c.tenant, action); got != c.allowed {
				t.Errorf("user %d, %s in tenant %d: %v", c.user, action, c.tenant, got)
			}
		}
	}
	if !pol.Explain(ctx, features.ServicePrincipal(3), "toy.write", "tenant:3").Allowed {
		t.Error("background work is held back")
	}
	roles, err := pol.Roles()
	if err != nil {
		t.Fatal(err)
	}
	if d := pol.MayGrant(ctx, in(2, 3), roles[RoleEditor], "tenant:3"); !d.Allowed {
		t.Errorf("an administrator cannot grant Editor without the app: %s", d.Reason)
	}

	// The browser is told the same, and again when the app is installed
	holds := func(tenant uint64) bool {
		e, err := pol.EffectiveFor(in(2, tenant))
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(e.Grants, func(h Held) bool { return slices.Contains(h.Permissions, "toy.read") })
	}
	if !holds(1) || holds(3) {
		t.Errorf("the browser is told %v and %v", holds(1), holds(3))
	}
	Install(pol)
	defer Install(nil)
	told := pol.WatchAccess(ctx, in(2, 3))
	three.Store(true)
	AppsChanged()
	select {
	case <-told:
	case <-time.After(5 * time.Second):
		t.Fatal("nobody was told the app was installed")
	}
	if !holds(3) || !may(2, 3, "toy.write") {
		t.Error("the app gives nothing once installed")
	}
}
