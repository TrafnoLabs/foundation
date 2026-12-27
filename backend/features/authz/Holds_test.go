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
