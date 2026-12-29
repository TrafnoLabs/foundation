package impl

import (
	"net/http"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

var log = logging.In("authz")

type service struct {
	pol    *authz.Policy
	member func(tenant, user uint64) (bool, error)
}

// check runs authz.Check for action on resource.
func check(args features.ServiceArgs, action, resource string) *features.ServiceResponse {
	if err := authz.Check(args.Context(), args.Principal, action, resource).Err(action, resource); err != nil {
		return args.Fail(authz.Status, err)
	}
	return nil
}

// inTenant tells whether resource is the application or within the
// principal's tenant: the only places a principal administers from.
func inTenant(p features.Principal, resource string) bool {
	t := authz.TenantOf(resource)
	return t == 0 && authz.Normalize(resource) == authz.OnApp || t == p.TenantID
}

// reaches tells whether p administers resource from where they are: their
// own tenant's, or the global tenant itself for a Super Administrator
// (forge 77b-3), since that tenant has no members to do it from inside.
func (s *service) reaches(p features.Principal, resource string) bool {
	if inTenant(p, resource) {
		return true
	}
	if authz.Normalize(resource) != authz.Resource("tenant", features.GlobalTenantID) || p.Kind != features.PrincipalUser {
		return false
	}
	ids, err := s.pol.SuperAdmins(nil)
	return err == nil && slices.Contains(ids, p.UserID)
}

// outside is the 404 of a resource in another tenant, which names nothing.
func outside(args features.ServiceArgs, resource string) *features.ServiceResponse {
	return args.Fail(http.StatusNotFound, log.Code("resource_not_found").With("resource", resource).New("the resource is not in your tenant"))
}

func internal(args features.ServiceArgs, err error) *features.ServiceResponse {
	if code, text, ok := authz.Refused(err); ok { // a personal side's (forge 79a-1)
		return args.Fail(http.StatusConflict, log.Code(code).Public(text).Wrap(err))
	}
	return args.Fail(http.StatusInternalServerError, log.Wrap(err))
}
