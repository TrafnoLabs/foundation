package authz

import (
	"context"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
)

// What somebody held when they left lets them read, in that work alone.
func TestKept(t *testing.T) {
	pol := testPolicy(t)
	Install(pol)
	t.Cleanup(func() { Install(nil) })
	p := features.Principal{Kind: features.PrincipalUser, UserID: 3, TenantID: 1}
	ctx := WithKept(context.Background(), Kept{User: 3, Tenant: 1, Grants: []RoleGrant{{UserID: 3, RoleID: RoleOwner, Resource: "tenant:1"}}})
	if !Check(ctx, p, "volume.read", "tenant:1/volume:7").Allowed {
		t.Error("they cannot read what they could")
	}
	if Check(ctx, p, "volume.write", "tenant:1/volume:7").Allowed || Check(ctx, p, "grant.write", "tenant:1").Allowed {
		t.Error("they still change things")
	}
	if len(TenantRoles(ctx, p)) != 1 || len(TenantRoles(context.Background(), p)) != 0 {
		t.Error("a rule that names their role does not hold, or holds elsewhere")
	}
	if Check(context.Background(), p, "volume.read", "tenant:1/volume:7").Allowed {
		t.Error("they read without it")
	}
	for _, q := range []features.Principal{{Kind: features.PrincipalUser, UserID: 4, TenantID: 1}, {Kind: features.PrincipalUser, UserID: 3, TenantID: 2}, {Kind: features.PrincipalAgent, UserID: 3, AgentID: 3, TenantID: 1}} {
		if Check(ctx, q, "volume.read", "tenant:1/volume:7").Allowed {
			t.Errorf("%+v reads by it", q)
		}
	}
}
