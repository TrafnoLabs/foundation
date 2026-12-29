package impl

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/identity"
)

// Covers tells whether the user has what the Personal plan holds in the
// tenant. The free trial of a plan does not count: nobody has paid yet.
func (s *service) Covers(args appcatalogservice.CoversArgs) appcatalogservice.CoversResponse {
	if f := onlyServer(args.ServiceArgs); f != nil {
		return appcatalogservice.CoversResponse{Common: *f}
	}
	refuse := func(err error) appcatalogservice.CoversResponse {
		return appcatalogservice.CoversResponse{Common: *internal(args.ServiceArgs, err)}
	}
	out := appcatalogservice.CoversResponse{Common: features.OK()}
	gdb := s.db.WithContext(args.Context())
	var n int64
	// most tenants are none, so that is asked first
	if err := gdb.Model(&identity.Tenant{}).Where("id = ? AND kind = ?", args.TenantID, identity.TenantPersonal).Count(&n).Error; err != nil {
		return refuse(err)
	}
	if n == 0 {
		return out
	}
	p, err := readPlans(gdb, s.now())
	if err != nil {
		return refuse(err)
	}
	t, err := s.shared(gdb, p, args.TenantID)
	if err != nil {
		return refuse(err)
	}
	if !t.open || !t.member(args.UserID) {
		return out
	}
	switch by := t.paidBy(args.UserID); by {
	case "":
		b := t.bills[args.UserID]
		out.Covered = b.LapsedAt != nil && b.FreeUntil != nil && t.now.Before(*b.FreeUntil)
	default:
		out.Covered = by != paidTrial
	}
	return out
}
