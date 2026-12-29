package impl

import (
	"context"
	"net/http"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
)

// Delete closes a tenant (forge 88k-10): its row, memberships, grants and
// sessions go into an identity.Removal, from which Restore puts them back,
// and every process stops what runs in it (features/tenancy). Its data is
// removed later (features/identity/removal).
func (s *service) Delete(args tenantservice.DeleteArgs) tenantservice.DeleteResponse {
	fail := func(f *features.ServiceResponse) tenantservice.DeleteResponse {
		return tenantservice.DeleteResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "tenant.delete", args.TenantID); f != nil {
		return fail(f)
	}
	switch args.TenantID {
	case features.LocalTenantID:
		return fail(args.Fail(http.StatusConflict, log.Code("default_tenant").Public("The default tenant cannot be deleted").New("the default tenant cannot be deleted")))
	case features.RootTenantID:
		return fail(args.Fail(http.StatusConflict, log.Code("root_tenant").Public("The root tenant cannot be deleted").New("the root tenant cannot be deleted")))
	case features.GlobalTenantID:
		return fail(args.Fail(http.StatusConflict, log.Code("global_tenant").Public("The global tenant cannot be deleted").New("the global tenant cannot be deleted")))
	}
	t, f := s.find(args.ServiceArgs, args.TenantID)
	if f != nil {
		return fail(f)
	}
	if f := s.stillPaid(args.ServiceArgs, t.ID); f != nil {
		return fail(f)
	}
	var parted []uint64
	if args.Unpaid && t.Personal() && args.Principal.Kind == features.PrincipalService {
		var err error
		if parted, err = s.partAll(args.Context(), t); err != nil {
			return fail(identity.FailPersonal(args.ServiceArgs, err))
		}
	} else if t.Personal() {
		if err := s.alone(s.db.WithContext(args.Context()), t); err != nil {
			return fail(identity.FailPersonal(args.ServiceArgs, err))
		}
	}
	now := time.Now().UTC()
	removeAt := now.Add(identity.KeepDeleted)
	if !args.RemoveAt.IsZero() && args.Principal.Kind == features.PrincipalService {
		removeAt = args.RemoveAt.UTC()
	}
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		return identity.CloseTenant(args.Context(), tx, t, identity.Removal{AskedBy: args.Principal.UserID, AskedAt: now, StateAt: now, RemoveAt: removeAt})
	})
	if err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	s.changed(args.Context())
	if args.Unpaid {
		s.private().TellClosed(args.Context(), t, parted)
	}
	log.With("tenantId", t.ID).Info(args.Context(), "tenant deleted; its data is kept until %s", removeAt.Format(time.DateOnly))
	return tenantservice.DeleteResponse{Common: features.OK()}
}

// changed tells this process at once what the others hear within seconds.
func (s *service) changed(ctx context.Context) {
	if err := identity.HearRemovals(ctx, s.db); err != nil {
		log.Warn(ctx, "the deleted tenants cannot be read now: %v", err)
	}
	identity.Changed()
}

// stillPaid refuses the tenant that sells the deployment's applications,
// and one whose subscription would be charged again: canceling is a thing of
// its own, made where it says what it does.
func (s *service) stillPaid(args features.ServiceArgs, tenant uint64) *features.ServiceResponse {
	sells, paid, err := catalog.Unsettled(s.db.WithContext(args.Context()), tenant)
	switch {
	case err != nil:
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	case sells:
		return args.Fail(http.StatusConflict, log.Code("tenant_sells").Public("This tenant sells the deployment's applications. Choose another that sells them first, in Administration › Applications.").New("a tenant that sells cannot be deleted"))
	case paid:
		return args.Fail(http.StatusConflict, log.Code("tenant_paid").Public("This tenant has a subscription that will be charged again. Cancel it first, then delete the tenant.").New("a tenant with a subscription that renews cannot be deleted"))
	}
	return nil
}
