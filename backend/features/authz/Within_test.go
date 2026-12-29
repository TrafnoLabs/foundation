package authz

import (
	"context"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
)

// A principal held to its tenant (forge 77g-2) keeps what it was granted
// there and loses the rest, and so does the work it starts.
func TestWithinTenant(t *testing.T) {
	ctx := context.Background()
	pol := testPolicy(t)
	Install(pol)
	t.Cleanup(func() { Install(nil) })
	for _, g := range []GrantArgs{
		{UserID: 1, RoleID: RoleSuperAdmin, Resource: "app"}, {UserID: 1, RoleID: RoleEditor, Resource: "tenant:1"}, {UserID: 1, RoleID: RoleOwner, Resource: "tenant:2"},
		{UserID: 2, RoleID: RoleOwner, Resource: "tenant:1"},
	} {
		if _, err := pol.Grant(ctx, nil, g); err != nil {
			t.Fatal(err)
		}
	}
	user := func(id, tenant uint64, within bool) features.Principal {
		return features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: tenant, WithinTenant: within}
	}
	for _, c := range []struct {
		p                features.Principal
		action, resource string
		allowed          bool
	}{
		{user(1, 1, false), "grant.write", "app", true},
		{user(1, 1, false), "grant.write", "tenant:1", true},
		{user(1, 1, true), "grant.write", "app", false},
		{user(1, 1, true), "grant.write", "tenant:1", false}, // an Editor there
		{user(1, 1, true), "volume.write", "tenant:1/volume:4", true},
		{user(1, 1, true), "volume.write", "tenant:2/volume:4", false},
		{user(1, 2, true), "grant.write", "tenant:2", true}, // its Owner
		{user(2, 1, true), "grant.write", "tenant:1", true},
		{user(1, 1, true).Ref().In(1), "grant.write", "tenant:1", false}, // a job it starts
	} {
		if d := Check(ctx, c.p, c.action, c.resource); d.Allowed != c.allowed {
			t.Errorf("%+v %s on %s: %v (%s)", c.p, c.action, c.resource, d.Allowed, d.Reason)
		}
	}
	if !IsOwner(ctx, user(1, 1, false)) || IsOwner(ctx, user(1, 1, true)) || !IsOwner(ctx, user(1, 2, true)) || !IsOwner(ctx, user(2, 1, true)) {
		t.Error("who is an Owner")
	}
	eff, err := pol.EffectiveFor(user(1, 1, true))
	if err != nil || len(eff.Grants) != 1 || eff.Grants[0].Role.ID != RoleEditor {
		t.Errorf("what it holds: %+v, %v", eff.Grants, err)
	}
}
