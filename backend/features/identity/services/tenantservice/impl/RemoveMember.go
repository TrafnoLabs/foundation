package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
)

// RemoveMember takes a user out of a tenant and ends their sessions there.
// Their access token keeps working until it expires, at most
// identity.AccessLifetime.
func (s *service) RemoveMember(args tenantservice.RemoveMemberArgs) tenantservice.RemoveMemberResponse {
	if f := check(args.ServiceArgs, "tenant.removeMember", args.TenantID); f != nil {
		return tenantservice.RemoveMemberResponse{Common: *f}
	}
	if own, err := identity.PersonalTenant(s.db.WithContext(args.Context()), args.UserID); err != nil {
		return tenantservice.RemoveMemberResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	} else if own.ID != 0 && own.ID == args.TenantID {
		return tenantservice.RemoveMemberResponse{Common: *identity.FailPersonal(args.ServiceArgs,
			identity.Refuse("personal_owner", "This is their personal tenant: they hand it over or close it themselves"))}
	}
	t, f := s.find(args.ServiceArgs, args.TenantID)
	if f != nil {
		return tenantservice.RemoveMemberResponse{Common: *f}
	}
	held, err := partingGrants(t, args.UserID)
	if err != nil {
		return tenantservice.RemoveMemberResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	err = s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		if err := s.part(tx, t, args.UserID, held); err != nil {
			return err
		}
		return leave(args.ServiceArgs, tx, args.TenantID, args.UserID)
	})
	identity.Changed()
	if err != nil {
		return tenantservice.RemoveMemberResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	if t.Personal() {
		s.private().TellRemoved(args.Context(), args.TenantID, args.UserID)
	}
	return tenantservice.RemoveMemberResponse{Common: features.OK()}
}
