package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
)

// SwitchTenant ends the current session and starts one in another of the
// user's tenants.
func (s *service) SwitchTenant(args identityservice.SwitchTenantArgs) identityservice.SwitchTenantResponse {
	if f := check(args.ServiceArgs, "account.switchTenant"); f != nil {
		return identityservice.SwitchTenantResponse{Common: *f}
	}
	u, f := s.me(args.ServiceArgs)
	if f != nil {
		return identityservice.SwitchTenantResponse{Common: *f}
	}
	tx := s.db.WithContext(args.Context())
	tenant, ok, err := identity.TenantFor(tx, u, args.TenantID)
	if err != nil {
		return identityservice.SwitchTenantResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	if !ok || tenant != args.TenantID {
		if in, err := identity.InTenant(tx, args.TenantID, u.ID); err == nil && in {
			if off, err := identity.IsSuspended(tx, args.TenantID); err == nil && off {
				return identityservice.SwitchTenantResponse{Common: *tenantSuspended(args.ServiceArgs)}
			}
		}
		return identityservice.SwitchTenantResponse{Common: *args.Fail(http.StatusNotFound,
			log.Code("tenant_not_found").With("tenantId", args.TenantID).Public("You are not a member of that tenant").New("not a member of the tenant"))}
	}
	must, err := s.sessions.MustFor(args.Context(), tenant, u.ID)
	if err != nil {
		return identityservice.SwitchTenantResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	if must {
		return identityservice.SwitchTenantResponse{Common: *args.Fail(http.StatusForbidden,
			log.Code(identity.NeedsSecondStep).With("tenantId", tenant).Public("That tenant asks for two-factor sign-in. Set it up first, in Account › Security").New("a tenant that asks for a second step, entered without"))}
	}
	if args.Token != "" {
		if err := s.sessions.End(args.Context(), args.Token); err != nil {
			return identityservice.SwitchTenantResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
		}
	}
	session, err := s.sessions.Continue(args.Context(), u, tenant)
	if err != nil {
		return identityservice.SwitchTenantResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	resp := s.begun(args.ServiceArgs, u, tenant, session, args.Browser)
	return identityservice.SwitchTenantResponse{Common: resp.Common, Session: resp.Session, Account: resp.Account, Device: resp.Device}
}
