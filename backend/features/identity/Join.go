package identity

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// JoinTenant puts the user in the tenant inside tx as a member with
// DefaultMemberRole; one who is there already is left as they are,
// and a guest becomes a member. A personal side refuses it unless they
// agreed (Admit, in the membership's own hook, which runs for a
// guest too).
func JoinTenant(ctx context.Context, tx *gorm.DB, tenant, user, by uint64) error {
	res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&Membership{TenantID: tenant, UserID: user})
	if res.Error != nil {
		return res.Error
	}
	promoted := tx.Model(&Membership{}).Where("tenant_id = ? AND user_id = ? AND kind = ?", tenant, user, KindGuest).Update("kind", KindMember)
	if promoted.Error != nil {
		return promoted.Error
	}
	if res.RowsAffected > 0 || promoted.RowsAffected > 0 {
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
