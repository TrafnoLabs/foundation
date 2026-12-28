package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/db"
	"gorm.io/gorm"
)

// ForgetProject deletes all a project has: its entries with their links,
// round records and global copies, and its types. Run again it finds
// nothing.
func (s *service) ForgetProject(args chronicleservice.ForgetProjectArgs) chronicleservice.ForgetProjectResponse {
	fail := func(status uint16, err error) chronicleservice.ForgetProjectResponse {
		return chronicleservice.ForgetProjectResponse{Common: *args.Fail(status, err)}
	}
	if failed := check(args.ServiceArgs, "chronicle.write", 0); failed != nil {
		return chronicleservice.ForgetProjectResponse{Common: *failed}
	}
	if args.Principal.Kind != features.PrincipalService {
		return fail(authz.Status, log.Code("service_only").New("a story bible goes only with its page"))
	}
	if !chronicle.IsProject(args.Scope) {
		return fail(http.StatusBadRequest, log.Code("invalid_scope").Errorf("%q is not a project scope (project:<page>)", args.Scope))
	}
	tenant := args.Principal.TenantID
	var ids, copies []uint64
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&chronicle.Entry{}).Scopes(db.InTenant(tenant)).Where("scope = ?", args.Scope).Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if err := tx.Where("tenant_id = ? AND (from_id = ? OR to_id = ?)", tenant, id, id).Delete(&chronicle.EntryLink{}).Error; err != nil {
				return err
			}
			if err := tx.Where("tenant_id = ? AND entry_id = ?", tenant, id).Delete(&chronicle.EntryRound{}).Error; err != nil {
				return err
			}
			gone, err := s.unshareGlobal(args.ServiceArgs, tx, id)
			if err != nil {
				return err
			}
			copies = append(copies, gone...)
		}
		if err := tx.Where("tenant_id = ? AND scope = ?", tenant, args.Scope).Delete(&chronicle.Entry{}).Error; err != nil {
			return err
		}
		return tx.Where("tenant_id = ? AND scope = ?", tenant, args.Scope).Delete(&chronicle.TypeDef{}).Error
	})
	if err != nil {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	for _, id := range append(ids, copies...) {
		s.index(args.ServiceArgs, id) // takes it out of the search table
	}
	if len(ids) > 0 {
		s.changed(tenant, 0, args.Scope)
	}
	return chronicleservice.ForgetProjectResponse{Common: features.OK(), Entries: len(ids)}
}
