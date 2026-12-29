package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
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
		return identity.JoinTenant(args.Context(), tx, args.TenantID, args.UserID, args.Principal.UserID)
	})
	identity.Changed()
	if err != nil {
		return tenantservice.AddMemberResponse{Common: *identity.FailPersonal(args.ServiceArgs, err)}
	}
	return tenantservice.AddMemberResponse{Common: features.OK()}
}
