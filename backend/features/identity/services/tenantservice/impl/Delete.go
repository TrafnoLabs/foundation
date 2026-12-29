package impl

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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
	now := time.Now().UTC()
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		snap, err := identity.TakeSnapshot(tx, t)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(snap)
		if err != nil {
			return err
		}
		var members []uint64
		if err := tx.Model(&identity.Membership{}).Where("tenant_id = ?", t.ID).Pluck("user_id", &members).Error; err != nil {
			return err
		}
		for _, u := range members {
			if err := leave(args.ServiceArgs, tx, t.ID, u); err != nil {
				return err
			}
		}
		if err := identity.RevokeUnder(args.Context(), tx, 0, authz.Resource("tenant", t.ID), args.Principal.UserID); err != nil {
			return err
		}
		row := identity.Removal{Kind: identity.RemovalTenant, Subject: t.ID, Name: t.Name, Personal: t.Personal(), State: identity.RemovalClosed, Snapshot: string(raw),
			AskedBy: args.Principal.UserID, AskedAt: now, StateAt: now, RemoveAt: now.Add(identity.KeepDeleted)}
		// Deleted again after it was brought back: the row begins anew
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "kind"}, {Name: "subject"}}, UpdateAll: true}).Create(&row).Error; err != nil {
			return err
		}
		if err := tx.Where("tenant_id = ?", t.ID).Delete(&identity.PersonalAsk{}).Error; err != nil {
			return err
		}
		return tx.Delete(&identity.Tenant{}, t.ID).Error
	})
	if err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	s.changed(args.Context())
	log.With("tenantId", t.ID).Info(args.Context(), "tenant deleted; its data is kept until %s", now.Add(identity.KeepDeleted).Format(time.DateOnly))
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
	tx := s.db.WithContext(args.Context())
	if !tx.Migrator().HasTable(&catalog.Entitlement{}) {
		return nil
	}
	var sells int64
	if err := tx.Model(&catalog.Seller{}).Where("tenant_id = ?", tenant).Count(&sells).Error; err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if sells > 0 {
		return args.Fail(http.StatusConflict, log.Code("tenant_sells").Public("This tenant sells the deployment's applications. Choose another that sells them first, in Administration › Applications.").New("a tenant that sells cannot be deleted"))
	}
	var subs []catalog.Entitlement
	if err := tx.Where("tenant_id = ?", tenant).Find(&subs).Error; err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	for _, e := range subs {
		if catalog.Paying(e.Status) && !e.Ends {
			return args.Fail(http.StatusConflict, log.Code("tenant_paid").Public("This tenant has a subscription that will be charged again. Cancel it first, then delete the tenant.").New("a tenant with a subscription that renews cannot be deleted"))
		}
	}
	return nil
}
