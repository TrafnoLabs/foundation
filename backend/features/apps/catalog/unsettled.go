package catalog

import "gorm.io/gorm"

// Unsettled tells what must be settled before a tenant goes (forge 88k-9,
// 88k-10): it sells the deployment's applications, or it has a subscription
// that would be charged again. What each person of a personal tenant pays for
// themselves there stops nothing: it is set to end once they or the tenant
// are gone (forge 79b-3).
func Unsettled(tx *gorm.DB, tenant uint64) (sells, paid bool, err error) {
	if !tx.Migrator().HasTable(&Entitlement{}) {
		return false, false, nil
	}
	var n int64
	if err := tx.Model(&Seller{}).Where("tenant_id = ?", tenant).Count(&n).Error; err != nil {
		return false, false, err
	}
	var subs []Entitlement
	if err := tx.Where("tenant_id = ? AND (user_id = 0 OR tenant_id NOT IN (?))", tenant,
		tx.Session(&gorm.Session{NewDB: true}).Table("tenants").Select("id").Where("kind = ?", "personal")).Find(&subs).Error; err != nil {
		return false, false, err
	}
	for _, e := range subs {
		paid = paid || Paying(e.Status) && !e.Ends
	}
	return n > 0, paid, nil
}
