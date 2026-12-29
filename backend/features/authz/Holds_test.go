package authz

import (
	"context"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/samber/oops"
)

// What an app that is held owns can be read and not changed, whoever asks
// and whatever they hold, but for the server's own work (forge 88j-3); the
// app itself can still be managed.
func TestHolds(t *testing.T) {
	ctx := context.Background()
	pol := testPolicy(t)
	all := []Action{{Name: "read", Class: ClassRead}, {Name: "write", Class: ClassWrite}, {Name: "delete", Class: ClassDelete}, {Name: "run", Class: ClassExecute}, {Name: "seen", Class: ClassSelf}}
	ResourceTypes.Register(pol.registry, ResourceType{Descriptor: extensions.Descriptor{ID: "toy"}, Parent: "tenant", App: "toys", Actions: all})
	ResourceTypes.Register(pol.registry, ResourceType{Descriptor: extensions.Descriptor{ID: "thing"}, Parent: "tenant", Actions: all})
	ResourceTypes.Register(pol.registry, ResourceType{Descriptor: extensions.Descriptor{ID: "app"}, Parent: "tenant", Actions: []Action{{Name: "install", Class: ClassAdmin}}})
	for _, g := range []GrantArgs{{UserID: 1, RoleID: RoleSuperAdmin, Resource: "app"}, {UserID: 2, RoleID: RoleOwner, Resource: "tenant:1"}, {UserID: 2, RoleID: RoleOwner, Resource: "tenant:3"}} {
		if _, err := pol.Grant(ctx, nil, g); err != nil {
			t.Fatal(err)
		}
	}
	SetApps(func(uint64, string) bool { return true })
	defer SetApps(nil)
	before := installed.Load()
	Install(pol)
	defer installed.Store(before)
	SetHolds(func(tenant uint64, app string) string {
		if tenant == 1 && app == "toys" {
			return "Toys can be read and exported but not changed."
		}
		return ""
	})
	defer SetHolds(nil)
	user := func(id, tenant uint64) features.Principal {
		return features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: tenant}
	}
	own, other := "tenant:1/app:toys/entity:x", "tenant:1/app:games/entity:x"
	for _, c := range []struct {
		p                features.Principal
		action, resource string
		held             bool
	}{
		{user(2, 1), "thing.read", own, false}, {user(2, 1), "thing.write", own, true}, {user(2, 1), "thing.delete", own, true},
		{user(2, 1), "thing.run", own, true}, {user(2, 1), "thing.seen", own, false}, {user(1, 1), "thing.write", own, true},
		{user(2, 1), "thing.write", other, false}, {user(2, 1), "thing.write", "tenant:1", false},
		{user(2, 1), "toy.read", "tenant:1", false}, {user(2, 1), "toy.write", "tenant:1", true}, {user(2, 3), "toy.write", "tenant:3", false},
		{user(2, 3), "thing.write", "tenant:3/app:toys", false}, {user(2, 1), "app.install", "tenant:1/app:toys", false},
		{features.ServicePrincipal(1), "thing.write", own, false},
	} {
		d := Check(ctx, c.p, c.action, c.resource)
		if (d.Held != "") != c.held || d.Allowed == c.held {
			t.Errorf("%s on %s by %+v: %+v", c.action, c.resource, c.p, d)
		}
	}
	if err := Check(ctx, user(2, 1), "thing.write", own).Err("thing.write", own); err == nil || !strings.Contains(oops.GetPublic(err, ""), "read and exported") {
		t.Errorf("the refusal says %v", err)
	}
	if !Check(DespiteHolds(ctx), user(2, 1), "thing.write", own).Allowed {
		t.Error("what is theirs to do is refused")
	}
	// nobody is told of a hold on what they may not change anyway
	if d := Check(ctx, user(9, 1), "thing.write", own); d.Allowed || d.Held != "" {
		t.Errorf("a stranger: %+v", d)
	}
}

// One person of a tenant is held where the others go on, and so is an agent
// that works for them; the tenant's own work is not (forge 79b-4).
func TestHeldForOne(t *testing.T) {
	ctx := context.Background()
	pol := testPolicy(t)
	ResourceTypes.Register(pol.registry, ResourceType{Descriptor: extensions.Descriptor{ID: "toy"}, Parent: "tenant", App: "toys", Actions: []Action{{Name: "read", Class: ClassRead}, {Name: "write", Class: ClassWrite}}})
	for _, u := range []uint64{2, 3} {
		if _, err := pol.Grant(ctx, nil, GrantArgs{UserID: u, RoleID: RoleOwner, Resource: "tenant:1"}); err != nil {
			t.Fatal(err)
		}
	}
	SetApps(func(uint64, string) bool { return true })
	defer SetApps(nil)
	before := installed.Load()
	Install(pol)
	defer installed.Store(before)
	SetPersonHolds(func(tenant, user uint64, app string) string {
		if tenant == 1 && user == 2 && app == "toys" {
			return "You can read and export Toys."
		}
		return ""
	})
	defer SetPersonHolds(nil)
	user := func(id uint64) features.Principal {
		return features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: 1}
	}
	if d := Check(ctx, user(2), "toy.write", "tenant:1"); d.Allowed || d.Held == "" {
		t.Errorf("held: %+v", d)
	}
	for who, d := range map[string]Decision{"reading": Check(ctx, user(2), "toy.read", "tenant:1"), "another": Check(ctx, user(3), "toy.write", "tenant:1"), "the tenant": Check(ctx, features.ServicePrincipal(1), "toy.write", "tenant:1")} {
		if !d.Allowed {
			t.Errorf("%s is held: %+v", who, d)
		}
	}
	if HeldFor(ctx, user(2), "toys") == "" || HeldFor(ctx, user(3), "toys") != "" || HeldWhy(1, "toys") != "" {
		t.Error("HeldFor does not tell them apart")
	}
	if HeldFor(ctx, features.AgentPrincipal(1, 77, 2), "toys") == "" || HeldFor(ctx, features.AgentPrincipal(1, 77, 3), "toys") != "" {
		t.Error("an agent is not held as whoever it works for")
	}
}
