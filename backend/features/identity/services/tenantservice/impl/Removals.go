package impl

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
)

// everybodys tells whether the caller sees every deleted tenant.
func everybodys(args features.ServiceArgs) bool {
	return authz.Check(args.Context(), args.Principal, "tenant.purge", "app").Allowed
}

// theirs tells whether the caller deleted the tenant or owned it.
func theirs(args features.ServiceArgs, r identity.Removal) bool {
	if args.Principal.Kind != features.PrincipalUser || args.Principal.UserID == 0 {
		return false
	}
	if r.AskedBy == args.Principal.UserID {
		return true
	}
	snap, ok := r.ReadSnapshot()
	return ok && slices.Contains(snap.Owners(), args.Principal.UserID)
}

// Removals lists the deleted tenants, the last one first.
func (s *service) Removals(args tenantservice.RemovalsArgs) tenantservice.RemovalsResponse {
	if f := check(args.ServiceArgs, "account.switchTenant", 0); f != nil { // any signed-in person: those are theirs
		return tenantservice.RemovalsResponse{Common: *f}
	}
	all := everybodys(args.ServiceArgs)
	var rows []identity.Removal
	q := s.db.WithContext(args.Context()).Where("kind = ? AND state <> ?", identity.RemovalTenant, identity.RemovalUndone)
	if err := q.Order("asked_at DESC, id DESC").Find(&rows).Error; err != nil {
		return tenantservice.RemovalsResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	out := tenantservice.RemovalsResponse{Common: features.OK(), All: all, Removals: []tenantservice.Removal{}}
	for _, r := range rows {
		mine := theirs(args.ServiceArgs, r)
		if !all && (!mine || r.State == identity.RemovalDone) {
			continue
		}
		snap, ok := r.ReadSnapshot()
		shown := tenantservice.Removal{Removal: r, People: -1, CanRestore: ok && r.State == identity.RemovalClosed}
		if ok {
			shown.People = len(snap.Members)
		}
		shown.Snapshot = ""
		out.Removals = append(out.Removals, shown)
	}
	return out
}

// removal is the deleted tenant the caller may decide about.
func (s *service) removal(args features.ServiceArgs, tenant uint64) (identity.Removal, *features.ServiceResponse) {
	var r identity.Removal
	err := s.db.WithContext(args.Context()).Where("kind = ? AND subject = ?", identity.RemovalTenant, tenant).First(&r).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return r, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if err != nil || r.State == identity.RemovalUndone || (!everybodys(args) && !theirs(args, r)) {
		return r, args.Fail(http.StatusNotFound, log.Code("removal_not_found").Public("There is no such deleted tenant").New("no such deleted tenant"))
	}
	if r.State != identity.RemovalClosed {
		return r, args.Fail(http.StatusConflict, log.Code("removal_begun").Public("Its data is being removed, or has been. It cannot be brought back.").New("the tenant's data is being removed"))
	}
	return r, nil
}

// Restore puts a deleted tenant back.
func (s *service) Restore(args tenantservice.RestoreArgs) tenantservice.RestoreResponse {
	r, f := s.removal(args.ServiceArgs, args.TenantID)
	if f != nil {
		return tenantservice.RestoreResponse{Common: *f}
	}
	snap, ok := r.ReadSnapshot()
	if !ok {
		return tenantservice.RestoreResponse{Common: *args.Fail(http.StatusConflict,
			log.Code("removal_no_way_back").Public("This tenant was deleted before deleted ones could be brought back").New("the deleted tenant has no snapshot"))}
	}
	now := time.Now().UTC()
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		// Only while it is closed: removing may begin at this moment
		res := tx.Model(&identity.Removal{}).Where("id = ? AND state = ?", r.ID, identity.RemovalClosed).
			Updates(map[string]any{"state": identity.RemovalUndone, "state_at": now, "undone_at": now, "snapshot": "", "name": "", "quiet": false, "error": ""})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errBegun
		}
		return snap.PutBack(tx)
	})
	if errors.Is(err, errBegun) {
		_, f := s.removal(args.ServiceArgs, args.TenantID)
		if f == nil {
			f = args.Fail(http.StatusConflict, log.Code("removal_begun").New("the tenant changed meanwhile"))
		}
		return tenantservice.RestoreResponse{Common: *f}
	}
	if err != nil {
		return tenantservice.RestoreResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	s.changed(args.Context())
	log.With("tenantId", args.TenantID).Info(args.Context(), "deleted tenant brought back")
	return tenantservice.RestoreResponse{Common: features.OK(), Tenant: snap.Tenant}
}

var errBegun = errors.New("removing began")

// RemoveNow lets removing begin at the next look (removal.Remover).
func (s *service) RemoveNow(args tenantservice.RemoveNowArgs) tenantservice.RemoveNowResponse {
	r, f := s.removal(args.ServiceArgs, args.TenantID)
	if f != nil {
		return tenantservice.RemoveNowResponse{Common: *f}
	}
	ok, err := (identity.Sessions{DB: s.db}).Confirmed(args.Context(), args.Session, args.Principal.UserID)
	if err != nil {
		return tenantservice.RemoveNowResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	if !ok {
		return tenantservice.RemoveNowResponse{Common: *args.Fail(http.StatusForbidden,
			log.Code("confirm_needed").Public("Confirm that it is you first, with your password").New("removing a tenant's data, not confirmed"))}
	}
	res := s.db.WithContext(args.Context()).Model(&identity.Removal{}).Where("id = ? AND state = ?", r.ID, identity.RemovalClosed).Update("ordered_by", args.Principal.UserID)
	if res.Error != nil {
		return tenantservice.RemoveNowResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(res.Error))}
	}
	log.With("tenantId", args.TenantID).Info(args.Context(), "a deleted tenant's data is to be removed now")
	return tenantservice.RemoveNowResponse{Common: features.OK()}
}
