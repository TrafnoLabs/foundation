package identity

import (
	"context"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"gorm.io/gorm"
)

// MemberByEmail is the enabled member (not a guest) of the tenant whose
// email is address, compared without case (forge 68c-1: an invite to a
// member adds them to the space at once).
func MemberByEmail(ctx context.Context, gdb *gorm.DB, tenant uint64, address string) (uint64, bool) {
	address = strings.ToLower(strings.TrimSpace(address))
	if gdb == nil || address == "" {
		return 0, false
	}
	var ids []uint64
	err := gdb.WithContext(ctx).Model(&User{}).
		Joins("JOIN memberships ON memberships.user_id = users.id").
		Where("memberships.tenant_id = ? AND memberships.kind = ? AND LOWER(users.email) = ? AND users.disabled = ?", tenant, KindMember, address, false).
		Limit(1).Pluck("users.id", &ids).Error
	if err != nil || len(ids) == 0 {
		return 0, false
	}
	return ids[0], true
}

// TenantName is the tenant's name; empty when there is none.
func TenantName(ctx context.Context, gdb *gorm.DB, tenant uint64) string {
	if gdb == nil {
		return ""
	}
	var t Tenant
	if err := gdb.WithContext(ctx).Where("id = ?", tenant).Limit(1).Find(&t).Error; err != nil {
		return ""
	}
	return t.Name
}

// UserName is how the user is named to others: their display name, else
// their username; empty when there is none.
func UserName(ctx context.Context, gdb *gorm.DB, user uint64) string {
	if gdb == nil {
		return ""
	}
	var u User
	if err := gdb.WithContext(ctx).Where("id = ?", user).Limit(1).Find(&u).Error; err != nil {
		return ""
	}
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Username
}

// DisplayName is the user's own display name, empty when they have none:
// unlike UserName it never falls back to the username, which is no name to
// call a person by (forge 15j).
func DisplayName(ctx context.Context, gdb *gorm.DB, user uint64) string {
	if gdb == nil {
		return ""
	}
	var u User
	if err := gdb.WithContext(ctx).Select("display_name").Where("id = ?", user).Limit(1).Find(&u).Error; err != nil {
		return ""
	}
	return u.DisplayName
}

// SpaceGuest reports whether the user is in the tenant only as a guest who
// joined a space (forge 68c-2: leaving their last space takes them out).
func SpaceGuest(ctx context.Context, gdb *gorm.DB, tenant, user uint64) bool {
	if gdb == nil {
		return false
	}
	var n int64
	err := gdb.WithContext(ctx).Model(&Membership{}).
		Where("tenant_id = ? AND user_id = ? AND kind = ? AND via = ?", tenant, user, KindGuest, ViaSpace).Count(&n).Error
	return err == nil && n > 0
}

// SharedGuest reports whether the user is in the tenant only because
// something was shared with them (forge 83d-1).
func SharedGuest(ctx context.Context, gdb *gorm.DB, tenant, user uint64) bool {
	if gdb == nil {
		return false
	}
	var n int64
	err := gdb.WithContext(ctx).Model(&Membership{}).
		Where("tenant_id = ? AND user_id = ? AND kind = ? AND via = ?", tenant, user, KindGuest, ViaShare).Count(&n).Error
	return err == nil && n > 0
}

// KeepShared makes a guest who left their last space one whom something is
// still shared with (forge 83d-1).
func KeepShared(ctx context.Context, gdb *gorm.DB, tenant, user uint64) error {
	return gdb.WithContext(ctx).Model(&Membership{}).
		Where("tenant_id = ? AND user_id = ? AND kind = ? AND via = ?", tenant, user, KindGuest, ViaSpace).UpdateColumn("via", ViaShare).Error
}

// IsGuest reports whether the enabled user is a guest of the tenant (forge
// 68d-1: a guest's live frame runs there only then).
func IsGuest(ctx context.Context, gdb *gorm.DB, tenant, user uint64) bool {
	if gdb == nil || tenant == 0 || user == 0 {
		return false
	}
	var n int64
	err := gdb.WithContext(ctx).Model(&Membership{}).
		Joins("JOIN users ON users.id = memberships.user_id").
		Where("memberships.tenant_id = ? AND memberships.user_id = ? AND memberships.kind = ? AND users.disabled = ?", tenant, user, KindGuest, false).
		Count(&n).Error
	return err == nil && n > 0
}

// AccessEnded is why a session of the user in the tenant is over though
// its access token still reads well (forge 77a-2): the account was switched
// off, or taken out of the tenant. It is "" when neither is so, when the
// account cannot be read, and in single-user mode, where there is none.
// Tenant 0 is a guest's session, which is in no tenant.
func AccessEnded(ctx context.Context, gdb *gorm.DB, p features.Principal) string {
	tenant, user := p.TenantID, p.UserID
	if gdb == nil {
		return ""
	}
	var u User
	if err := gdb.WithContext(ctx).Select("id", "disabled", "signed_out_before").Limit(1).Find(&u, user).Error; err != nil || u.ID == 0 {
		return ""
	}
	if u.Disabled {
		return "this account is switched off"
	}
	if EndedSince(u, p) {
		return "this session has ended"
	}
	var n int64
	err := gdb.WithContext(ctx).Model(&Membership{}).Where("tenant_id = ? AND user_id = ? AND kind <> ?", tenant, user, KindGuest).Count(&n).Error
	if tenant != 0 && err == nil && n == 0 {
		return "this account is no longer in this tenant"
	}
	if off, err := IsSuspended(gdb.WithContext(ctx), tenant); tenant != 0 && err == nil && off {
		return "this tenant is suspended"
	}
	return ""
}

// GuestTenant is a tenant a user is a guest of (forge 68d-2).
type GuestTenant struct {
	ID   uint64
	Name string
}

// GuestTenants lists the tenants user is a guest of, by name (forge 68d-2:
// guest.home) and that are not suspended, none once the user is disabled.
func GuestTenants(ctx context.Context, gdb *gorm.DB, user uint64) ([]GuestTenant, error) {
	var out []GuestTenant
	if gdb == nil || user == 0 {
		return out, nil
	}
	err := gdb.WithContext(ctx).Model(&Membership{}).
		Select("memberships.tenant_id AS id, COALESCE(tenants.name, '') AS name").
		Joins("JOIN users ON users.id = memberships.user_id").
		Joins("LEFT JOIN tenants ON tenants.id = memberships.tenant_id").
		Where("memberships.user_id = ? AND memberships.kind = ? AND users.disabled = ?", user, KindGuest, false).
		Where("memberships.tenant_id NOT IN (" + suspendedNow + ")").
		Order("tenants.name, memberships.tenant_id").
		Scan(&out).Error
	return out, err
}

// UserEmail is the user's email address and how they are named to others
// (forge 68e-1: a member joining a global space becomes its guest by it).
func UserEmail(ctx context.Context, gdb *gorm.DB, user uint64) (string, string) {
	if gdb == nil {
		return "", ""
	}
	var u User
	if err := gdb.WithContext(ctx).Where("id = ?", user).Limit(1).Find(&u).Error; err != nil || u.ID == 0 {
		return "", ""
	}
	name := u.DisplayName
	if name == "" {
		name = u.Username
	}
	return u.Email, name
}

// SpaceGuestCount is how many guests joined the tenant by a space and are
// still enabled (forge 68f-1: the Access tab's allowance line), as
// AddGuest counts them against the allowance.
func SpaceGuestCount(ctx context.Context, gdb *gorm.DB, tenant uint64) int {
	if gdb == nil {
		return 0
	}
	var n int64
	err := gdb.WithContext(ctx).Model(&Membership{}).
		Where("tenant_id = ? AND kind = ? AND via = ?", tenant, KindGuest, ViaSpace).Count(&n).Error
	if err != nil {
		return 0
	}
	return int(n)
}

// MemberCount is how many enabled members (not guests) the tenant has
// (forge 68f-1: how many people a members audience reaches).
func MemberCount(ctx context.Context, gdb *gorm.DB, tenant uint64) int {
	if gdb == nil {
		return 0
	}
	var n int64
	err := gdb.WithContext(ctx).Model(&Membership{}).
		Joins("JOIN users ON users.id = memberships.user_id").
		Where("memberships.tenant_id = ? AND memberships.kind = ? AND users.disabled = ?", tenant, KindMember, false).
		Count(&n).Error
	if err != nil {
		return 0
	}
	return int(n)
}

// GuestEmail is a guest's email address when the user is a guest of the
// tenant (forge 68f-1: Block on a space's People blocks the guest's
// address); empty for a member or a stranger.
func GuestEmail(ctx context.Context, gdb *gorm.DB, tenant, user uint64) string {
	if !IsGuest(ctx, gdb, tenant, user) {
		return ""
	}
	email, _ := UserEmail(ctx, gdb, user)
	return email
}

// IsMember reports whether the enabled user is a member (not a guest) of the
// tenant (forge 23k-3: whom a mailbox may be made for).
func IsMember(ctx context.Context, gdb *gorm.DB, tenant, user uint64) bool {
	if gdb == nil || tenant == 0 || user == 0 {
		return false
	}
	var n int64
	err := gdb.WithContext(ctx).Model(&Membership{}).
		Joins("JOIN users ON users.id = memberships.user_id").
		Where("memberships.tenant_id = ? AND memberships.user_id = ? AND memberships.kind = ? AND users.disabled = ?", tenant, user, KindMember, false).
		Count(&n).Error
	return err == nil && n > 0
}

// AllTenants lists every tenant by name but the global one (forge 23k-3: a
// super administrator choosing whose domain it is).
func AllTenants(ctx context.Context, gdb *gorm.DB) ([]Tenant, error) {
	var out []Tenant
	if gdb == nil {
		return out, nil
	}
	err := gdb.WithContext(ctx).Where("id <> ?", features.GlobalTenantID).Order("name, id").Find(&out).Error
	return out, err
}
