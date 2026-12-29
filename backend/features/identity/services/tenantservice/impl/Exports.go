package impl

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"gorm.io/gorm"
)

// Export writes down that a copy is wanted (forge 88k-11); features/takeout
// makes it.
func (s *service) Export(args tenantservice.ExportArgs) tenantservice.ExportResponse {
	fail := func(status uint16, err error) tenantservice.ExportResponse {
		return tenantservice.ExportResponse{Common: *args.Fail(status, err)}
	}
	user := args.Principal.UserID
	in, err := identity.InTenant(s.db.WithContext(args.Context()), args.TenantID, user)
	if err != nil {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if args.Principal.Kind != features.PrincipalUser || !in || tenancy.Closed(args.TenantID) {
		return fail(http.StatusNotFound, log.Code("tenant_not_found").With("tenantId", args.TenantID).New("you are in no such tenant"))
	}
	if !args.Mine && !authz.IsOwner(args.Context(), features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: args.TenantID}) {
		return fail(http.StatusForbidden, log.Code("not_owner").Public("Only the tenant's Owner takes everything. You can take what you made.").New("a copy of everything, not by the Owner"))
	}
	ok, err := (identity.Sessions{DB: s.db}).Confirmed(args.Context(), args.Session, user)
	if err != nil {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if !ok {
		return fail(http.StatusForbidden, log.Code("confirm_needed").Public("Confirm that it is you first, with your password").New("a copy of a tenant's data, not confirmed"))
	}
	now := time.Now().UTC()
	e := identity.Export{TenantID: args.TenantID, UserID: user, Mine: args.Mine, State: identity.ExportWaiting, AskedAt: now}
	var refused error
	err = s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		var earlier []identity.Export
		if err := tx.Where("user_id = ? AND asked_at > ?", user, now.Add(-identity.KeepExport)).Find(&earlier).Error; err != nil {
			return err
		}
		today, everything := 0, false
		for _, x := range earlier {
			if x.TenantID == args.TenantID && (x.State == identity.ExportWaiting || x.State == identity.ExportRunning) {
				refused = log.Code("export_running").Public("A copy is being made already").New("a copy is being made already")
				return nil
			}
			if !x.Parting && x.State != identity.ExportFailed && x.AskedAt.After(now.Add(-24*time.Hour)) {
				today++
				everything = everything || !x.Mine && x.TenantID == args.TenantID
			}
		}
		switch {
		case !args.Mine && everything:
			refused = log.Code("export_too_soon").Public("A copy of everything is made once a day. The last one is still there to download.").New("a second copy of everything within a day")
		case today >= identity.MaxExports:
			refused = log.Code("export_too_soon").Public(fmt.Sprintf("At most %d copies are made for you within a day", identity.MaxExports)).New("too many copies within a day")
		default:
			return tx.Create(&e).Error
		}
		return nil
	})
	if err != nil {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if refused != nil {
		return fail(http.StatusConflict, refused)
	}
	log.With("tenantId", args.TenantID, "mine", args.Mine).Info(args.Context(), "a copy of a tenant's data is asked for")
	return tenantservice.ExportResponse{Common: features.OK(), Export: e}
}

func (s *service) Exports(args tenantservice.ExportsArgs) tenantservice.ExportsResponse {
	resp := tenantservice.ExportsResponse{Common: features.OK()}
	if args.Principal.Kind != features.PrincipalUser {
		return resp
	}
	var rows []identity.Export
	if err := s.db.WithContext(args.Context()).Where("user_id = ? AND asked_at > ?", args.Principal.UserID, time.Now().UTC().Add(-2*identity.KeepParting)).
		Order("asked_at DESC, id DESC").Find(&rows).Error; err != nil {
		return tenantservice.ExportsResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	var ids []uint64
	for _, e := range rows {
		ids = append(ids, e.TenantID)
	}
	var tenants []identity.Tenant
	if len(ids) > 0 {
		if err := s.db.WithContext(args.Context()).Where("id IN ?", ids).Find(&tenants).Error; err != nil {
			return tenantservice.ExportsResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
		}
	}
	names := map[uint64]string{}
	for _, t := range tenants {
		names[t.ID] = t.Name
	}
	now := time.Now()
	for _, e := range rows {
		if tenancy.Closed(e.TenantID) && (!e.Parting || tenancy.Suspended(e.TenantID)) || tenancy.Gone(e.TenantID) || e.ReadyAt != nil && now.After(e.Until()) {
			continue
		}
		resp.Exports = append(resp.Exports, tenantservice.Export{Export: e, Tenant: cmp.Or(names[e.TenantID], e.Title)})
	}
	return resp
}

func (s *service) OpenExport(args tenantservice.OpenExportArgs) tenantservice.OpenExportResponse {
	fail := func(status uint16, err error) tenantservice.OpenExportResponse {
		return tenantservice.OpenExportResponse{Common: *args.Fail(status, err)}
	}
	gone := log.Code("export_not_found").Public("There is no such file, or its days are over").New("no such copy")
	var e identity.Export
	err := s.db.WithContext(args.Context()).Where("id = ? AND user_id = ? AND state = ?", args.ID, args.Principal.UserID, identity.ExportReady).First(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fail(http.StatusNotFound, gone)
	}
	if err != nil {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if args.Principal.Kind != features.PrincipalUser || tenancy.Closed(e.TenantID) && (!e.Parting || tenancy.Suspended(e.TenantID)) || tenancy.Gone(e.TenantID) || time.Now().After(e.Until()) {
		return fail(http.StatusNotFound, gone)
	}
	// Everything stays the Owner's alone; what somebody made themselves is
	// theirs also once they left
	if !e.Mine && !authz.IsOwner(args.Context(), features.Principal{Kind: features.PrincipalUser, UserID: e.UserID, TenantID: e.TenantID}) {
		return fail(http.StatusForbidden, log.Code("not_owner").Public("Only the tenant's Owner takes everything").New("a copy of everything, no longer the Owner's"))
	}
	r, ok, err := identity.OpenExport(args.Context(), e)
	if err != nil {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if !ok {
		return fail(http.StatusNotFound, gone)
	}
	log.With("tenantId", e.TenantID, "mine", e.Mine).Info(args.Context(), "a copy of a tenant's data is downloaded")
	return tenantservice.OpenExportResponse{Common: features.OK(), Name: "Axiom " + e.AskedAt.Format(time.DateOnly) + ".zip", Size: e.Size, Content: r}
}
