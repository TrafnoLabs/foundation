package impl

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
)

// Closing a personal side, and what goes with whoever leaves one (forge
// 79a-4, identity/Parting.go).

var errCloses = identity.Refuse("closes", "It is being closed. Keep it first, then ask people in")

// partingGrants is what the user holds in t, read before the transaction
// that ends it; nothing for a tenant that is no personal one.
func partingGrants(t identity.Tenant, user uint64) ([]authz.RoleGrant, error) {
	if !t.Personal() {
		return nil, nil
	}
	return authz.GrantsIn(user, t.ID)
}

// part has what the user made in t put together for them, when it is a
// personal one and they are a member of it.
func (s *service) part(tx *gorm.DB, t identity.Tenant, user uint64, held []authz.RoleGrant) error {
	if !t.Personal() {
		return nil
	}
	in, err := identity.InTenant(tx, t.ID, user)
	if err != nil || !in {
		return err
	}
	return identity.Part(tx, t, user, held, time.Now().UTC())
}

// others are those in t whose side it is not.
func others(tx *gorm.DB, t identity.Tenant) (out []uint64, err error) {
	people, err := members(tx, t.ID)
	for _, u := range people {
		if u.ID != t.PersonalOf && !u.Disabled {
			out = append(out, u.ID)
		}
	}
	return out, err
}

// alone refuses to close a personal side at once while somebody else is in
// it, or what somebody made there is still put together for them.
func (s *service) alone(tx *gorm.DB, t identity.Tenant) error {
	left, err := others(tx, t)
	if err != nil {
		return err
	}
	if len(left) > 0 {
		return identity.Refuse("personal_people", "Others are in this personal tenant. Close it in Account › Tenants, which tells them first, or hand it over there")
	}
	waits, err := identity.PartingWaits(tx, t.ID)
	if err != nil {
		return err
	}
	if waits {
		return identity.Refuse("parting", "What somebody made there is being put together for them. Try again in a few minutes")
	}
	return nil
}

// closePersonal does it, inside tx.
func closePersonal(ctx context.Context, tx *gorm.DB, t identity.Tenant, now time.Time) error {
	t.ClosesAt = nil // brought back, it stays
	return identity.CloseTenant(ctx, tx, t, identity.Removal{AskedBy: t.PersonalOf, AskedAt: now, StateAt: now, RemoveAt: now.Add(identity.KeepDeleted)})
}

// onlyOne refuses to close the last tenant its person is in: nobody could
// sign in to bring it back.
func onlyOne(tx *gorm.DB, user uint64) error {
	in, err := identity.TenantsOf(tx, user)
	if err == nil && len(in) <= 1 {
		err = identity.Refuse("only_tenant", "It is the only tenant your account is in. To end everything, delete your account in Account › Profile")
	}
	return err
}

// ClosePersonal closes the caller's own, or says when it will be.
func (s *service) ClosePersonal(args tenantservice.ClosePersonalArgs) tenantservice.ClosePersonalResponse {
	fail := func(f *features.ServiceResponse) tenantservice.ClosePersonalResponse {
		return tenantservice.ClosePersonalResponse{Common: *f}
	}
	if f := s.person(args.ServiceArgs); f != nil {
		return fail(f)
	}
	ctx, me, now := args.Context(), args.Principal.UserID, time.Now().UTC()
	own, err := identity.PersonalTenant(s.db.WithContext(ctx), me)
	if err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	if own.ID == 0 || own.ID != args.TenantID {
		return fail(notYours(args.ServiceArgs))
	}
	if f := s.stillPaid(args.ServiceArgs, own.ID); f != nil {
		return fail(f)
	}
	out := tenantservice.ClosePersonalResponse{}
	var told []uint64
	out.Common = s.transact(args.ServiceArgs, func(tx *gorm.DB) error {
		t, err := identity.LockTenant(tx, own.ID)
		if err != nil {
			return err
		}
		if t.PersonalOf != me {
			return errNotYours
		}
		if err := onlyOne(tx, me); err != nil {
			return err
		}
		left, err := others(tx, t)
		if err != nil {
			return err
		}
		if len(left) == 0 {
			if err := s.with(tx).alone(tx, t); err != nil {
				return err
			}
			return closePersonal(ctx, tx, t, now)
		}
		if t.ClosesAt != nil {
			out.Closes = t.ClosesAt
			return nil
		}
		at := now.Add(identity.CloseNotice).Truncate(time.Second)
		out.Closes, told = &at, left
		// Nobody comes in any more, but it may still be handed to somebody
		if err := tx.Where("tenant_id = ? AND kind = ?", t.ID, identity.AskJoin).Delete(&identity.PersonalAsk{}).Error; err != nil {
			return err
		}
		return tx.Model(&identity.Tenant{}).Where("id = ?", t.ID).Update("closes_at", at).Error
	})
	if out.Common.Code >= 300 {
		return fail(&out.Common)
	}
	if out.Closes == nil {
		s.changed(ctx)
		log.Tenant(strconv.FormatUint(own.ID, 10)).With("tenantId", own.ID).Info(ctx, "a personal tenant is closed; its data is kept until %s", now.Add(identity.KeepDeleted).Format(time.DateOnly))
		return out
	}
	if len(told) > 0 {
		log.Tenant(strconv.FormatUint(own.ID, 10)).With("tenantId", own.ID).Info(ctx, "a personal tenant closes on %s", out.Closes.Format(time.DateOnly))
		s.private().TellCloses(ctx, own, told, *out.Closes)
	}
	return out
}

var errNotYours = identity.Refuse("not_yours", "Only the person whose personal tenant it is can close it")

func notYours(args features.ServiceArgs) *features.ServiceResponse {
	return identity.FailPersonal(args, errNotYours)
}

// KeepPersonal takes a closing back.
func (s *service) KeepPersonal(args tenantservice.KeepPersonalArgs) tenantservice.KeepPersonalResponse {
	if f := s.person(args.ServiceArgs); f != nil {
		return tenantservice.KeepPersonalResponse{Common: *f}
	}
	ctx := args.Context()
	kept := s.db.WithContext(ctx).Model(&identity.Tenant{}).Where("id = ? AND personal_of = ? AND personal_of <> 0 AND closes_at IS NOT NULL", args.TenantID, args.Principal.UserID).Update("closes_at", nil)
	if kept.Error != nil {
		return tenantservice.KeepPersonalResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(kept.Error))}
	}
	if kept.RowsAffected == 0 {
		return tenantservice.KeepPersonalResponse{Common: *args.Fail(http.StatusConflict, log.Code("not_closing").Public("It is not being closed").New("no closing to take back"))}
	}
	s.private().TellKept(ctx, args.TenantID, args.Principal.UserID)
	return tenantservice.KeepPersonalResponse{Common: features.OK()}
}

// SweepPersonal closes those whose day has come.
func (s *service) SweepPersonal(args tenantservice.SweepPersonalArgs) tenantservice.SweepPersonalResponse {
	if args.Principal.Kind != features.PrincipalService {
		return tenantservice.SweepPersonalResponse{Common: *args.Fail(authz.Status, log.Code("access_denied").New("only the server sweeps"))}
	}
	ctx, now := args.Context(), time.Now().UTC()
	out := tenantservice.SweepPersonalResponse{Common: features.OK()}
	var due []identity.Tenant
	if err := s.db.WithContext(ctx).Where("kind = ? AND closes_at IS NOT NULL AND closes_at <= ?", identity.TenantPersonal, now).Find(&due).Error; err != nil {
		return tenantservice.SweepPersonalResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	var errs []error
	for _, t := range due {
		closed, err := s.closeDue(ctx, t, now)
		errs = append(errs, err)
		if closed {
			out.Closed++
		}
	}
	if out.Closed > 0 {
		s.changed(ctx)
	}
	if err := errors.Join(errs...); err != nil {
		out.Common = *args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	return out
}

// partAll has what each of the others in t made put together for them, once,
// and refuses while that goes on.
func (s *service) partAll(ctx context.Context, t identity.Tenant) ([]uint64, error) {
	people, err := others(s.db.WithContext(ctx), t)
	if err != nil {
		return nil, err
	}
	held := map[uint64][]authz.RoleGrant{}
	for _, u := range people {
		if held[u], err = authz.GrantsIn(u, t.ID); err != nil {
			return nil, err
		}
	}
	now := time.Now().UTC()
	waits := false
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := identity.LockTenant(tx, t.ID); err != nil {
			return err
		}
		for _, u := range people {
			var n int64 // what was made for them days ago is theirs still
			if err := tx.Model(&identity.Export{}).Where("tenant_id = ? AND user_id = ? AND parting = ? AND asked_at >= ?", t.ID, u, true, now.Add(-identity.KeepParting/2)).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				if err := identity.Part(tx, t, u, held[u], now); err != nil {
					return err
				}
			}
		}
		var err error
		waits, err = identity.PartingWaits(tx, t.ID)
		return err
	})
	if err == nil && waits {
		err = identity.Refuse("parting", "What somebody made there is being put together for them. Try again in a few minutes")
	}
	return people, err
}

// closeDue closes one, once what each of the others made in it is there for
// them. Its closing is off, and its person told, when it may not close.
func (s *service) closeDue(ctx context.Context, was identity.Tenant, now time.Time) (closed bool, err error) {
	held := map[uint64][]authz.RoleGrant{}
	people, err := others(s.db.WithContext(ctx), was)
	if err != nil {
		return false, err
	}
	for _, u := range people {
		if held[u], err = authz.GrantsIn(u, was.ID); err != nil {
			return false, err
		}
	}
	var off string
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		t, err := identity.LockTenant(tx, was.ID)
		if err != nil || t.ID == 0 || t.ClosesAt == nil || t.ClosesAt.After(now) {
			return err // another process, or its person, was first
		}
		if waits, err := identity.IsSuspended(tx, t.ID); err != nil || waits {
			return err // it closes once it is lifted (forge 88k-5)
		}
		var refused *identity.PersonalRefusal
		if err := onlyOne(tx, t.PersonalOf); errors.As(err, &refused) {
			off = "it is the only tenant your account is in now"
		} else if err != nil {
			return err
		}
		if sells, paid, err := catalog.Unsettled(tx, t.ID); err != nil {
			return err
		} else if sells || paid {
			off = "it has a subscription that will be charged again. Cancel that first"
		}
		if off != "" {
			return tx.Model(&identity.Tenant{}).Where("id = ?", t.ID).Update("closes_at", nil).Error
		}
		people, err := others(tx, t)
		if err != nil {
			return err
		}
		for _, u := range people {
			var n int64
			if err := tx.Model(&identity.Export{}).Where("tenant_id = ? AND user_id = ? AND parting = ? AND asked_at >= ?", t.ID, u, true, *t.ClosesAt).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				if err := identity.Part(tx, t, u, held[u], now); err != nil {
					return err
				}
			}
		}
		waits, err := identity.PartingWaits(tx, t.ID)
		if err != nil || waits {
			return err
		}
		closed = true
		return closePersonal(ctx, tx, t, now)
	})
	if err != nil {
		return false, err
	}
	switch {
	case off != "":
		s.private().TellPrivately(ctx, []uint64{was.PersonalOf}, "Your personal tenant was not closed", "Your personal tenant "+was.Name+" was to close today, but "+off+". It stays as it is.")
	case closed:
		s.private().TellClosed(ctx, was, people)
	}
	return closed, nil
}
