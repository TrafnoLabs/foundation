package identity

import (
	"context"
	"sync/atomic"

	"gorm.io/gorm"
)

// What an administrator changed of an account that may be in a personal side.
const (
	NewPassword  = "password"
	NewEmail     = "email"
	NoSecondStep = "secondStep"
)

var personalNews atomic.Pointer[func(ctx context.Context, user uint64, what string)]

// SetPersonalNews sets who tells the people of a personal side what an
// administrator changed of an account in it (wired by serve); nil forgets it.
func SetPersonalNews(f func(ctx context.Context, user uint64, what string)) {
	if f == nil {
		personalNews.Store(nil)
		return
	}
	personalNews.Store(&f)
}

// ByAdministrator says that an administrator changed how somebody else's
// account signs in. Whoever can sign in as a person reaches their personal
// side, so everybody in it is told (forge 79a-2).
func ByAdministrator(ctx context.Context, user uint64, what string) {
	if f := personalNews.Load(); f != nil {
		(*f)(ctx, user, what)
	}
}

// PersonalPeople is each personal side the user is in, with everybody in it.
func PersonalPeople(ctx context.Context, gdb *gorm.DB, user uint64) (map[uint64][]uint64, error) {
	var in []Membership
	err := gdb.WithContext(ctx).Where("kind = ? AND tenant_id IN (?)", KindMember,
		gdb.Table("memberships AS m").Select("m.tenant_id").Joins("JOIN tenants ON tenants.id = m.tenant_id").
			Where("m.user_id = ? AND m.kind = ? AND tenants.kind = ?", user, KindMember, TenantPersonal)).Order("tenant_id, user_id").Find(&in).Error
	out := map[uint64][]uint64{}
	for _, m := range in {
		out[m.TenantID] = append(out[m.TenantID], m.UserID)
	}
	return out, err
}
