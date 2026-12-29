package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
)

// List lists every tenant by name, with its member count. Without
// tenant.list it lists the principal's tenants whose members they manage
// (tenant.addMember: an Owner or Administrator), and fails when there are
// none.
func (s *service) List(args tenantservice.ListArgs) tenantservice.ListResponse {
	denied := check(args.ServiceArgs, "tenant.list", 0)
	var out []tenantservice.Summary
	err := s.db.WithContext(args.Context()).Model(&identity.Tenant{}).
		Select("tenants.*, (SELECT COUNT(*) FROM memberships WHERE memberships.tenant_id = tenants.id AND memberships.kind <> ?) AS members", identity.KindHelper).
		Where("tenants.id <> ?", features.GlobalTenantID). // forge 68e-1: never offered
		Order("tenants.name").Scan(&out).Error
	if err != nil {
		return tenantservice.ListResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	if denied != nil {
		managed := out[:0]
		for _, t := range out {
			if t.ID == args.Principal.TenantID && authz.Check(args.Context(), args.Principal, "tenant.addMember", authz.Resource("tenant", t.ID)).Allowed {
				managed = append(managed, t)
			}
		}
		if len(managed) == 0 {
			return tenantservice.ListResponse{Common: *denied}
		}
		out = managed
	}
	tenants := make([]identity.Tenant, len(out))
	for i, t := range out {
		tenants[i] = t.Tenant
	}
	if err := identity.HidePersonal(args.Context(), s.db, tenants, args.Principal.UserID); err != nil {
		return tenantservice.ListResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	for i, t := range tenants {
		out[i].Tenant = t
	}
	if check(args.ServiceArgs, "tenant.suspend", 0) == nil {
		all, err := s.suspensions(args.Context())
		if err != nil {
			return tenantservice.ListResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
		}
		for i, t := range out {
			out[i].Suspensions = all[t.ID]
		}
	}
	if check(args.ServiceArgs, "tenant.sponsor", 0) != nil {
		for i := range out {
			out[i].Sponsors = false
		}
	}
	return tenantservice.ListResponse{Common: features.OK(), Tenants: out}
}
