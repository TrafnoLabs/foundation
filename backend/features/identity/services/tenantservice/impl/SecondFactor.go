package impl

import (
	"net/http"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
)

// widening are whom a tenant may ask, each more than the one before.
var widening = []string{identity.AsksNobody, identity.AsksAdministrators, identity.AsksMembers}

// SecondFactor reads whom the tenant asks for two-factor sign-in, and sets it
// when For is given. Asking more people starts the notice again, and those
// without a second step are told.
func (s *service) SecondFactor(args tenantservice.SecondFactorArgs) tenantservice.SecondFactorResponse {
	fail := func(f *features.ServiceResponse) tenantservice.SecondFactorResponse {
		return tenantservice.SecondFactorResponse{Common: *f}
	}
	broke := func(err error) tenantservice.SecondFactorResponse {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	if f := check(args.ServiceArgs, "tenant.update", args.TenantID); f != nil {
		return fail(f)
	}
	t, f := s.find(args.ServiceArgs, args.TenantID)
	if f != nil {
		return fail(f)
	}
	ctx := args.Context()
	there := args.Principal
	there.TenantID = t.ID
	owner := authz.IsOwner(ctx, there)

	tell := false
	if args.For != nil && *args.For != t.SecondFactor {
		if !owner {
			return fail(args.Fail(authz.Status, log.Code("not_owner").Public("Only the tenant's Owner decides who needs two-factor sign-in").New("someone else than the Owner asks for a second step")))
		}
		if !slices.Contains(widening, *args.For) {
			return fail(invalid(args.ServiceArgs, errAsks))
		}
		if *args.For != identity.AsksNobody {
			has, err := identity.HasSecondStep(s.db.WithContext(ctx), []uint64{args.Principal.UserID})
			if err != nil {
				return broke(err)
			}
			if !has[args.Principal.UserID] {
				return fail(args.Fail(authz.Status, log.Code(identity.NeedsSecondStep).Public("Set up two-factor sign-in for yourself first, in Account › Security").New("an Owner without a second step asks others for one")))
			}
		}
		set := map[string]any{"second_factor": *args.For}
		if slices.Index(widening, *args.For) > slices.Index(widening, t.SecondFactor) {
			now := time.Now().UTC()
			set["second_factor_since"], t.SecondFactorSince = now, &now
			tell = true
		}
		// Two Owners at once: the later one is refused rather than mixed in
		r := s.db.WithContext(ctx).Model(&identity.Tenant{}).Where("id = ? AND second_factor = ?", t.ID, t.SecondFactor).Updates(set)
		if r.Error != nil {
			return broke(r.Error)
		}
		if r.RowsAffected != 1 {
			return fail(args.Fail(http.StatusConflict, log.Code("tenant_changed").Public("Somebody else changed this just now. Look again").New("the tenant changed meanwhile")))
		}
		t.SecondFactor = *args.For
		log.With("tenantId", t.ID, "for", t.SecondFactor).Info(ctx, "whom the tenant asks for a second step changed")
	}

	out := tenantservice.SecondFactorResponse{Common: features.OK(), For: t.SecondFactor, Owner: owner}
	if t.SecondFactor != identity.AsksNobody {
		from := t.AsksFrom()
		out.From = &from
	}
	if !owner {
		return out
	}
	without, err := s.without(args.ServiceArgs, t.ID)
	if err != nil {
		return broke(err)
	}
	for _, u := range without {
		out.Without = append(out.Without, u.ID)
		if tell && t.Asks(ctx, u.ID) {
			factors.Keeper{DB: s.db}.ToldTenantAsks(ctx, u, t)
		}
	}
	return out
}

// without are the accounts that sign in to the tenant and have no second
// step.
func (s *service) without(args features.ServiceArgs, tenant uint64) (out []identity.User, err error) {
	tx := func() *gorm.DB { return s.db.WithContext(args.Context()) }
	var users []identity.User
	if err := tx().Joins("JOIN memberships ON memberships.user_id = users.id").
		Where("memberships.tenant_id = ? AND memberships.kind <> ? AND users.disabled = ?", tenant, identity.KindGuest, false).Order("users.username").Find(&users).Error; err != nil {
		return nil, err
	}
	ids := make([]uint64, len(users))
	for i, u := range users {
		ids[i] = u.ID
	}
	has, err := identity.HasSecondStep(tx(), ids)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		if !has[u.ID] {
			out = append(out, u)
		}
	}
	return out, nil
}
