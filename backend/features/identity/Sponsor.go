package identity

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// Sponsored personal tenants (forge 79b-2, MultiTenant.md › Built in forge
// 79b-2): whoever a business pays a seat for may have a personal tenant of
// their own at no cost. The right is worked out whenever it is asked for and
// kept nowhere, and nothing that a business reads asks for it.

// Sponsored tells whether the user may have a personal tenant because of
// where they work: a business pays for their seat, or a Super Administrator
// said that a tenant's members have what a paid seat has (Tenant.Sponsors).
// A free trial, a guest, a helper and a personal tenant sponsor nobody.
func Sponsored(tx *gorm.DB, user uint64) (bool, error) {
	if user == 0 {
		return false, nil
	}
	fresh := tx.Session(&gorm.Session{NewDB: true})
	var tenants []Tenant
	if err := fresh.Joins("JOIN memberships ON memberships.tenant_id = tenants.id").
		Where("memberships.user_id = ? AND memberships.kind = ? AND tenants.kind <> ?", user, KindMember, TenantPersonal).
		Order("tenants.sponsors DESC, tenants.id").Find(&tenants).Error; err != nil {
		return false, err
	}
	for _, t := range tenants {
		if t.Sponsors {
			return true, nil
		}
		if paid, err := HasPaidSeat(fresh, t.ID, user); err != nil || paid {
			return paid, err
		}
	}
	return false, nil
}

// PersonalCovered tells whether the tenant is a personal one and what the
// Personal plan holds is paid for in it: somebody in it is sponsored.
func PersonalCovered(tx *gorm.DB, tenant uint64) (bool, error) {
	fresh := tx.Session(&gorm.Session{NewDB: true})
	var n int64
	if err := fresh.Model(&Tenant{}).Where("id = ? AND kind = ?", tenant, TenantPersonal).Count(&n).Error; err != nil || n == 0 {
		return false, err
	}
	people, err := members(fresh, tenant)
	if err != nil {
		return false, err
	}
	for _, u := range people {
		if ok, err := Sponsored(fresh, u); err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// OfferPersonal tells whether to tell the user, who has no personal tenant,
// that they may have one: once, until they make it or say not now.
func OfferPersonal(ctx context.Context, tx *gorm.DB, u User) (bool, error) {
	if u.PersonalOfferedAt != nil || !PersonalOn(ctx) {
		return false, nil
	}
	if own, err := PersonalTenant(tx, u.ID); err != nil || own.ID != 0 {
		return false, err
	}
	return Sponsored(tx, u.ID)
}

// AnsweredPersonal notes that the user was told and answered.
func AnsweredPersonal(tx *gorm.DB, user uint64) error {
	return tx.Session(&gorm.Session{NewDB: true}).Model(&User{}).Where("id = ? AND personal_offered_at IS NULL", user).Update("personal_offered_at", time.Now().UTC()).Error
}
