package identity

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"gorm.io/gorm"
)

// DayTenant is a tenant whose day a person sees beside their others' (forge
// 79c-1).
type DayTenant struct {
	Tenant
	// Asks tells that the tenant would not let them in now: it asks for
	// two-factor sign-in, which they have not set up.
	Asks bool
}

// DayTenants are the tenants a person belongs to, by name: not one they were
// let into to help, whose days are its people's, nor one that was deleted.
// While there are no accounts at all it is the one tenant there is (099-120).
func DayTenants(ctx context.Context, gdb *gorm.DB, user uint64) ([]DayTenant, error) {
	var tenants []Tenant
	err := gdb.WithContext(ctx).Joins("JOIN memberships ON memberships.tenant_id = tenants.id").
		Where("memberships.user_id = ? AND memberships.kind = ?", user, KindMember).Order("tenants.name, tenants.id").Find(&tenants).Error
	if err != nil {
		return nil, err
	}
	if len(tenants) == 0 {
		var users int64
		if err := gdb.WithContext(ctx).Model(&User{}).Count(&users).Error; err != nil {
			return nil, err
		}
		if users == 0 {
			return []DayTenant{{Tenant: Tenant{Model: db.Model{ID: features.LocalTenantID}, Name: "Default"}}}, nil
		}
	}
	out := make([]DayTenant, 0, len(tenants))
	for _, t := range tenants {
		if tenancy.Closed(t.ID) {
			continue
		}
		asks, err := Sessions{DB: gdb}.MustFor(ctx, t.ID, user)
		if err != nil {
			return nil, err
		}
		out = append(out, DayTenant{Tenant: t, Asks: asks})
	}
	return out, nil
}
