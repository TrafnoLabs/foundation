package identity

import (
	"context"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"gorm.io/gorm"
)

// A tenant that asks its people for two-factor sign-in (forge 88l-6), set by
// its Owner. After the notice, nobody it asks enters it without; their other
// tenants are not held back. Guests, who sign in elsewhere, are never asked.

// Whom a tenant asks.
const (
	AsksNobody         = ""
	AsksAdministrators = "administrators" // those who may change the tenant
	AsksMembers        = "members"        // everybody who signs in to it
)

// NoticeDays is how long somebody is told before signing in asks.
func NoticeDays() int {
	if r := secretRule.Load(); r != nil {
		return r.NoticeDays
	}
	return 14
}

// Asks tells whether the tenant asks user, whether or not they have a second
// step. Call it outside a transaction: it reads the grants.
func (t Tenant) Asks(ctx context.Context, user uint64) bool {
	switch t.SecondFactor {
	case AsksMembers:
		return true
	case AsksAdministrators:
		p := features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: t.ID}
		return authz.Check(ctx, p, "tenant.update", authz.Resource("tenant", t.ID)).Allowed
	}
	return false
}

// AsksFrom is when the tenant's notice runs out.
func (t Tenant) AsksFrom() time.Time {
	if t.SecondFactorSince == nil {
		return time.Time{}
	}
	return t.SecondFactorSince.AddDate(0, 0, NoticeDays())
}

// MustFor tells whether user may not enter tenant until they set up a second
// step.
func (s Sessions) MustFor(ctx context.Context, tenant, user uint64) (bool, error) {
	tx := s.DB.WithContext(ctx)
	var t Tenant
	if err := tx.Where("id = ?", tenant).Limit(1).Find(&t).Error; err != nil {
		return false, err
	}
	if t.SecondFactor == AsksNobody || s.now().Before(t.AsksFrom()) {
		return false, nil
	}
	if methods, err := MethodsOf(tx, user); err != nil || len(methods) > 0 {
		return false, err
	}
	return t.Asks(ctx, user), nil
}

// HasSecondStep are those of users who have a method in use.
func HasSecondStep(tx *gorm.DB, users []uint64) (map[uint64]bool, error) {
	var ids []uint64
	err := tx.Model(&Factor{}).Where("user_id IN ? AND confirmed_at IS NOT NULL", users).Distinct().Pluck("user_id", &ids).Error
	out := make(map[uint64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}
