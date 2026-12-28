package authz

import (
	"context"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
)

// Forge 099-094: a guest of a tenant is an outsider there; a guest of the
// global tenant only when a member of no tenant.
func TestIsOutsider(t *testing.T) {
	const member, nobody = uint64(7), uint64(9)
	SetMembersAnywhere(func(_ context.Context, user uint64) bool { return user == member })
	t.Cleanup(func() { SetMembersAnywhere(nil) })
	for _, c := range []struct {
		user, tenant uint64
		guest, want  bool
	}{
		{member, features.GlobalTenantID, true, false},
		{nobody, features.GlobalTenantID, true, true},
		{member, features.GlobalTenantID, false, false},
		{member, features.LocalTenantID, true, true}, // a guest of one tenant, a member of another
		{member, features.LocalTenantID, false, false},
	} {
		p := features.Principal{Kind: features.PrincipalUser, UserID: c.user, TenantID: c.tenant, Guest: c.guest}
		if got := IsOutsider(p); got != c.want {
			t.Errorf("user %d in tenant %d, guest %v: outsider %v", c.user, c.tenant, c.guest, got)
		}
	}
}
