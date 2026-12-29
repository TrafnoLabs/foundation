package identity

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// JoinTenant puts the user in the tenant inside tx as a member with
// DefaultMemberRole; one who is there already is left as they are,
// and a guest becomes a member, from now on and not since they were a guest,
// so that nobody is put behind them for a seat. A personal side refuses it
// unless they agreed, and a tenant whose seats are taken refuses it too
// (Admit, in the membership's own hook).
func JoinTenant(ctx context.Context, tx *gorm.DB, tenant, user, by uint64) error {
	if err := tx.Where("tenant_id = ? AND user_id = ? AND kind = ?", tenant, user, KindGuest).Delete(&Membership{}).Error; err != nil {
		return err
	}
	res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&Membership{TenantID: tenant, UserID: user})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		grant := authz.GrantArgs{UserID: user, RoleID: DefaultMemberRole, Resource: authz.Resource("tenant", tenant), By: by}
		if err := Grant(ctx, tx, grant); err != nil {
			return err
		}
		if err := JoinGroups(ctx, tx, tenant, user, by); err != nil {
			return err
		}
	}
	return tx.Model(&User{}).Where("id = ?", user).UpdateColumn("policy_version", gorm.Expr("policy_version + 1")).Error
}
