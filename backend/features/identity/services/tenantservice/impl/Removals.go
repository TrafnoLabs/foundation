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

// theirs tells whether the caller owned the tenant or deleted it; a
// personal one is its person's alone.
func theirs(args features.ServiceArgs, r identity.Removal, snap identity.Snapshot) bool {
	me := args.Principal.UserID
	if args.Principal.Kind != features.PrincipalUser || me == 0 {
		return false
	}
	return (r.AskedBy == me && !snap.Tenant.Personal()) || slices.Contains(snap.Owners(), me)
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
		snap, ok := r.ReadSnapshot()
		mine := theirs(args.ServiceArgs, r, snap)
		if !all && (!mine || r.State == identity.RemovalDone) {
			continue
		}
		personal := snap.Tenant.Personal()
		shown := tenantservice.Removal{Removal: r, People: -1, Own: mine, Personal: personal}
		shown.CanRestore = ok && r.State == identity.RemovalClosed && (mine || !personal)
		shown.CanRemove = r.State == identity.RemovalClosed && mayRemove(r, personal, mine)
		if ok {
			shown.People = len(snap.Members)
		}
		if personal && !mine { // that it waits is all whoever runs the server needs to know
			shown.Name, shown.People, shown.AskedBy = "", -1, 0
		}
		shown.Snapshot = ""
		out.Removals = append(out.Removals, shown)
	}
	return out
}

// mayRemove tells whether whoever sees the closed tenant may have its data
// removed now: somebody's personal one only they, until its time is over.
func mayRemove(r identity.Removal, personal, mine bool) bool {
	return mine || !personal || !time.Now().Before(r.RemoveAt)
}

// removal is the deleted tenant the caller may decide about.
func (s *service) removal(args features.ServiceArgs, tenant uint64) (identity.Removal, identity.Snapshot, *features.ServiceResponse) {
	var r identity.Removal
	var snap identity.Snapshot
	err := s.db.WithContext(args.Context()).Where("kind = ? AND subject = ?", identity.RemovalTenant, tenant).First(&r).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return r, snap, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	snap, _ = r.ReadSnapshot()
	if err != nil || r.State == identity.RemovalUndone || (!everybodys(args) && !theirs(args, r, snap)) {
		return r, snap, args.Fail(http.StatusNotFound, log.Code("removal_not_found").Public("There is no such deleted tenant").New("no such deleted tenant"))
	}
	if r.State != identity.RemovalClosed {
		return r, snap, args.Fail(http.StatusConflict, log.Code("removal_begun").Public("Its data is being removed, or has been. It cannot be brought back.").New("the tenant's data is being removed"))
	}
	return r, snap, nil
}

// Restore puts a deleted tenant back.
func (s *service) Restore(args tenantservice.RestoreArgs) tenantservice.RestoreResponse {
	r, snap, f := s.removal(args.ServiceArgs, args.TenantID)
	if f != nil {
		return tenantservice.RestoreResponse{Common: *f}
	}
	if snap.Tenant.Personal() && !theirs(args.ServiceArgs, r, snap) {
		return tenantservice.RestoreResponse{Common: *args.Fail(http.StatusForbidden,
			log.Code("personal_tenant").Public("This was somebody's personal tenant. Only they can bring it back.").New("a personal tenant is its person's to bring back"))}
	}
	if snap.Tenant.ID == 0 {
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
		if snap.Tenant.Personal() {
			if err := hasOne(tx, snap.Tenant.PersonalOf, snap.Tenant.ID); err != nil {
				return err
			}
		}
		if err := snap.PutBack(tx); err != nil {
			return err
		}
		return identity.RemoveAgain(tx, snap, now)
	})
	if errors.Is(err, errBegun) {
		_, _, f := s.removal(args.ServiceArgs, args.TenantID)
		if f == nil {
			f = args.Fail(http.StatusConflict, log.Code("removal_begun").New("the tenant changed meanwhile"))
		}
		return tenantservice.RestoreResponse{Common: *f}
	}
	if err != nil {
		return tenantservice.RestoreResponse{Common: *identity.FailPersonal(args.ServiceArgs, err)}
	}
	s.changed(args.Context())
	log.With("tenantId", args.TenantID).Info(args.Context(), "deleted tenant brought back")
	return tenantservice.RestoreResponse{Common: features.OK(), Tenant: snap.Tenant}
}

var errBegun = errors.New("removing began")

// RemoveNow lets removing begin at the next look (removal.Remover).
func (s *service) RemoveNow(args tenantservice.RemoveNowArgs) tenantservice.RemoveNowResponse {
	r, snap, f := s.removal(args.ServiceArgs, args.TenantID)
	if f != nil {
		return tenantservice.RemoveNowResponse{Common: *f}
	}
	if personal := snap.Tenant.Personal(); !mayRemove(r, personal, theirs(args.ServiceArgs, r, snap)) {
		return tenantservice.RemoveNowResponse{Common: *args.Fail(http.StatusForbidden,
			log.Code("personal_tenant").Public("This was somebody's personal tenant. It is kept until its time is over, in case they want it back.").New("a personal tenant is its person's to remove before its time"))}
	}
	// Those who were in a personal one have their time to fetch what they
	// made (forge 79a-4)
	if until, err := identity.PartingUntil(s.db.WithContext(args.Context()), args.TenantID, time.Now().UTC()); err != nil {
		return tenantservice.RemoveNowResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	} else if !until.IsZero() {
		return tenantservice.RemoveNowResponse{Common: *args.Fail(http.StatusConflict,
			log.Code("parting").Public("Those who were in it can fetch what they made until "+until.Format("2 January 2006")+". It can be removed after that.").New("somebody's copy is still to be fetched"))}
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
