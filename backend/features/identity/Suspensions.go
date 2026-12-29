package identity

import (
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"gorm.io/gorm"
)

// Suspension closes a tenant until somebody lifts it (forge 88k-5,
// MultiTenant.md › Suspending a tenant): nobody signs in to it and nothing in
// it runs, and all of it stays as it is, its people too. Each is kept, with
// who suspended and lifted it and why.
type Suspension struct {
	db.Model
	// TenantID has one open Suspension at most.
	TenantID uint64 `gorm:"not null;index;uniqueIndex:suspended,where:lifted_at IS NULL"`
	Why      string `gorm:"not null;default:''"`
	By       uint64 `gorm:"not null;default:0"`
	At       time.Time
	// LiftedWhy may be empty.
	LiftedWhy string `gorm:"not null;default:''"`
	LiftedBy  uint64 `gorm:"not null;default:0"`
	LiftedAt  *time.Time
	// Quiet says that what ran for it outside was stopped (removal.Part).
	Quiet bool `gorm:"not null;default:false"`
}

// TableName names the table after what it holds.
func (Suspension) TableName() string { return "suspensions" }

// suspendedNow are the tenants that are suspended, for an IN of a query.
const suspendedNow = "SELECT tenant_id FROM suspensions WHERE lifted_at IS NULL"

// IsSuspended reads whether the tenant is suspended now. What need not be
// exact to the second asks tenancy.Suspended instead.
func IsSuspended(tx *gorm.DB, tenant uint64) (bool, error) {
	var n int64
	err := tx.Model(&Suspension{}).Where("tenant_id = ? AND lifted_at IS NULL", tenant).Count(&n).Error
	return n > 0, err
}

// OnlySuspended tells whether the user is a member of tenants, and every one
// of them is suspended.
func OnlySuspended(tx *gorm.DB, user uint64) (bool, error) {
	var all, off int64
	q := func() *gorm.DB { return tx.Model(&Membership{}).Where("user_id = ? AND kind <> ?", user, KindGuest) }
	if err := q().Count(&all).Error; err != nil {
		return false, err
	}
	err := q().Where("tenant_id IN (" + suspendedNow + ")").Count(&off).Error
	return all > 0 && all == off, err
}

// addSuspensions puts what is suspended, or was, beside what was deleted,
// which wins while both are so.
func addSuspensions(tx *gorm.DB, all []tenancy.State) ([]tenancy.State, error) {
	var rows []Suspension
	if err := tx.Select("tenant_id", "lifted_at").Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		i := slices.IndexFunc(all, func(s tenancy.State) bool { return s.Tenant == r.TenantID })
		if i < 0 {
			i, all = len(all), append(all, tenancy.State{Tenant: r.TenantID})
		}
		switch s := &all[i]; {
		case s.Gone || s.Closed && !s.Suspended: // it was deleted
		case r.LiftedAt == nil:
			s.Closed, s.Suspended, s.OpenSince = true, true, time.Time{}
		case !s.Closed && r.LiftedAt.After(s.OpenSince):
			s.OpenSince = *r.LiftedAt
		}
	}
	return all, nil
}
