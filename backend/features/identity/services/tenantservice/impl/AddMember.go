package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AddMember puts a user in a tenant with identity.DefaultMemberRole; adding
// a member again does nothing, and adding a guest makes them a member,
// keeping their grants (forge 26j-4a).
func (s *service) AddMember(args tenantservice.AddMemberArgs) tenantservice.AddMemberResponse {
	if f := check(args.ServiceArgs, "tenant.addMember", args.TenantID); f != nil {
		return tenantservice.AddMemberResponse{Common: *f}
	}
	if args.TenantID == features.GlobalTenantID {
		// forge 68e-1: the global tenant has guests, never members
		return tenantservice.AddMemberResponse{Common: *args.Fail(http.StatusConflict,
			log.Code("global_tenant").Public("The global tenant has no members: invite people to its spaces").New("the global tenant has no members"))}
	}
	if _, f := s.find(args.ServiceArgs, args.TenantID); f != nil {
		return tenantservice.AddMemberResponse{Common: *f}
	}
	if _, f := s.findUser(args.ServiceArgs, args.UserID); f != nil {
		return tenantservice.AddMemberResponse{Common: *f}
	}
	if h, f := s.helping(args.ServiceArgs, args.TenantID, args.UserID); f != nil {
		return tenantservice.AddMemberResponse{Common: *f}
	} else if h {
		return tenantservice.AddMemberResponse{Common: *args.Fail(http.StatusConflict,
			log.Code("helping").Public("This account is helping here for a while. End that first to make it a member").New("the account is a helper"))}
	}
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		return join(args.ServiceArgs, tx, args.TenantID, args.UserID)
	})
	identity.Changed()
	if err != nil {
		return tenantservice.AddMemberResponse{Common: *identity.FailPersonal(args.ServiceArgs, err)}
	}
	return tenantservice.AddMemberResponse{Common: features.OK()}
}

// join puts the user in the tenant inside tx as a member with
// identity.DefaultMemberRole; one who is there already is left as they are,
// and a guest becomes a member. A personal side refuses it unless they
// agreed (identity.Admit, in the membership's own hook, which runs for a
// guest too).
func join(args features.ServiceArgs, tx *gorm.DB, tenant, user uint64) error {
	res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&identity.Membership{TenantID: tenant, UserID: user})
	if res.Error != nil {
		return res.Error
	}
	promoted := tx.Model(&identity.Membership{}).Where("tenant_id = ? AND user_id = ? AND kind = ?", tenant, user, identity.KindGuest).Update("kind", identity.KindMember)
	if promoted.Error != nil {
		return promoted.Error
	}
	if res.RowsAffected > 0 || promoted.RowsAffected > 0 {
		grant := authz.GrantArgs{UserID: user, RoleID: identity.DefaultMemberRole, Resource: authz.Resource("tenant", tenant), By: args.Principal.UserID}
		if err := identity.Grant(args.Context(), tx, grant); err != nil {
			return err
		}
		if err := identity.JoinGroups(args.Context(), tx, tenant, user, args.Principal.UserID); err != nil {
			return err
		}
	}
	return tx.Model(&identity.User{}).Where("id = ?", user).UpdateColumn("policy_version", gorm.Expr("policy_version + 1")).Error
}
