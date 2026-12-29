package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"gorm.io/gorm"
)

// Delete removes an entry the principal may change: its children move up to
// its parent, but its look goes with it (forge 394f-1), as do its links,
// round records and global shares.
func (s *service) Delete(args chronicleservice.DeleteArgs) chronicleservice.DeleteResponse {
	if failed := check(args.ServiceArgs, "chronicle.write", args.ID); failed != nil {
		return chronicleservice.DeleteResponse{Common: *failed}
	}
	entry, failed := s.find(args.ServiceArgs, args.ID)
	if failed != nil {
		return chronicleservice.DeleteResponse{Common: *failed}
	}
	if failed := keptByApp(args.ServiceArgs, entry.Type); failed != nil {
		return chronicleservice.DeleteResponse{Common: *failed}
	}
	return s.remove(args.ServiceArgs, entry)
}

// remove deletes an entry that was read, with what goes with it.
func (s *service) remove(args features.ServiceArgs, entry chronicle.Entry) chronicleservice.DeleteResponse {
	var looks []chronicle.Entry
	if err := s.db.WithContext(args.Context()).Where("tenant_id = ? AND parent_id = ? AND type = ?", entry.TenantID, entry.ID, chronicle.TypeLook).Find(&looks).Error; err != nil {
		return chronicleservice.DeleteResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	for _, l := range looks {
		if resp := s.remove(args, l); resp.Common.Code >= 300 {
			return resp
		}
	}
	referrers, _ := chronicle.Referrers(s.db.WithContext(args.Context()), entry)
	var copies []uint64
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		tenant := func() *gorm.DB { return tx.Where("tenant_id = ?", entry.TenantID) }
		if err := tenant().Model(&chronicle.Entry{}).Where("parent_id = ?", entry.ID).Update("parent_id", entry.ParentID).Error; err != nil {
			return err
		}
		if err := tenant().Where("from_id = ? OR to_id = ?", entry.ID, entry.ID).Delete(&chronicle.EntryLink{}).Error; err != nil {
			return err
		}
		if err := tx.Where("tenant_id = ? AND entry_id = ?", entry.TenantID, entry.ID).Delete(&chronicle.EntryRound{}).Error; err != nil {
			return err
		}
		var err error
		if copies, err = s.unshareGlobal(args, tx, entry.ID); err != nil {
			return err
		}
		return tx.Delete(&entry).Error
	})
	if err != nil {
		return chronicleservice.DeleteResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	s.index(args, entry.ID) // removes it from the entries table
	for _, id := range copies {
		s.index(args, id)
	}
	for _, r := range referrers {
		s.refresh(args, r.ID) // their facts no longer name it
	}
	s.changed(entry.TenantID, entry.ID, entry.Scope)
	return chronicleservice.DeleteResponse{Common: features.OK()}
}
