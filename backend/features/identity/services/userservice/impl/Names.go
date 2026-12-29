package impl

import (
	"maps"
	"net/http"
	"slices"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/userservice"
)

// Names gives the names of the tenant's members among IDs, and in the
// global tenant, which has none but guests, also of those who hold a role
// there: a Global spaces administrator works there without joining (forge
// 099-064).
func (s *service) Names(args userservice.NamesArgs) userservice.NamesResponse {
	p := args.Principal
	res := authz.Tenant(p)
	if err := authz.Check(args.Context(), p, "tenant.read", res).Err("tenant.read", res); err != nil {
		return userservice.NamesResponse{Common: *args.Fail(authz.Status, err)}
	}
	out := map[string]userservice.Name{}
	if len(args.IDs) == 0 {
		return userservice.NamesResponse{Common: features.OK(), Users: out}
	}
	var users []identity.User
	err := s.db.WithContext(args.Context()).Select("users.id", "users.username", "users.display_name").
		Joins("JOIN memberships ON memberships.user_id = users.id AND memberships.tenant_id = ?", p.TenantID).
		Where("users.id IN ?", args.IDs).Find(&users).Error
	if err != nil {
		return userservice.NamesResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	for _, u := range users {
		out[strconv.FormatUint(u.ID, 10)] = userservice.Name{Username: u.Username, DisplayName: u.DisplayName}
	}
	if len(out) < len(args.IDs) { // whoever wrote here and deleted their account since
		gone, err := identity.Removed(s.db.WithContext(args.Context()), args.IDs)
		if err != nil {
			return userservice.NamesResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
		}
		for _, id := range gone {
			out[strconv.FormatUint(id, 10)] = userservice.Name{DisplayName: identity.DeletedName}
		}
	}
	if p.TenantID == features.GlobalTenantID && len(out) < len(args.IDs) {
		roles, err := identity.RolesOn(res, args.IDs)
		if err != nil {
			return userservice.NamesResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
		}
		var holders []identity.User
		if len(roles) > 0 {
			err = s.db.WithContext(args.Context()).Select("id", "username", "display_name").
				Where("id IN ?", slices.Collect(maps.Keys(roles))).Find(&holders).Error
		}
		if err != nil {
			return userservice.NamesResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
		}
		for _, u := range holders {
			out[strconv.FormatUint(u.ID, 10)] = userservice.Name{Username: u.Username, DisplayName: u.DisplayName}
		}
	}
	return userservice.NamesResponse{Common: features.OK(), Users: out}
}
