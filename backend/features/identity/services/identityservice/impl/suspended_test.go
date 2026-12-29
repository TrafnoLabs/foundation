package impl

import (
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
)

// Nobody signs in to a suspended tenant (forge 88k-5), nor goes on in it,
// and nothing about their account changes.
func TestSuspendedTenant(t *testing.T) {
	s := newServer(t)
	for _, row := range []any{&identity.Tenant{Model: db.Model{ID: 50}, Name: "Other"}, &identity.Membership{TenantID: 50, UserID: 11}} {
		if err := s.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	dana, lee := s.browser(), s.browser()
	dana.ok("login", login("dana", right), nil)
	lee.ok("login", login("lee", right), nil)
	if err := s.db.Create(&identity.Suspension{TenantID: 1, Why: "spam", At: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	dana.refused("refresh", m{}, 401, "session_ended")
	s.browser().refused("login", login("dana", right), 403, "tenant_suspended")
	s.browser().refused("login", login("dana", "wrong"), 401, "bad_credentials")

	// Who has another tenant signs in there, and is told why not here
	var in identitydto.SessionResponse
	other := s.browser()
	other.ok("login", login("lee", right), &in)
	if in.Account.TenantID != 50 {
		t.Fatalf("lee is in %d", in.Account.TenantID)
	}
	other.refused("switch-tenant", m{"tenantId": "1"}, 403, "tenant_suspended")

	if err := s.db.Model(&identity.Suspension{}).Where("tenant_id = 1").Update("lifted_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	dana.ok("login", login("dana", right), nil)
	other.ok("switch-tenant", m{"tenantId": "1"}, nil)
}
