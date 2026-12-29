package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/db"
)

// Create adds an active entry for the principal and indexes it in the
// background, or a proposed one (args.Proposed), which is not indexed
// until it is accepted.
func (s *service) Create(args chronicleservice.CreateArgs) chronicleservice.EntryResponse {
	if failed := check(args.ServiceArgs, "chronicle.write", 0); failed != nil {
		return chronicleservice.EntryResponse{Common: *failed}
	}
	if failed := keptByApp(args.ServiceArgs, args.Type); failed != nil {
		return chronicleservice.EntryResponse{Common: *failed}
	}
	entry := chronicle.Entry{Tenanted: db.TenantOf(args.Principal), Owned: db.OwnedBy(args.Principal), Status: chronicle.StatusActive}
	if args.Proposed {
		entry.Status = chronicle.StatusProposed
	}
	if failed := s.apply(args.ServiceArgs, args.EntryInput, &entry); failed != nil {
		return chronicleservice.EntryResponse{Common: *failed}
	}
	entry.ID = args.ID
	if args.DryRun {
		return chronicleservice.EntryResponse{Common: features.OK(), Entry: entry}
	}
	if err := s.db.WithContext(args.Context()).Create(&entry).Error; err != nil {
		return chronicleservice.EntryResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	_, _ = chronicle.RefreshFacts(s.db.WithContext(args.Context()), &entry)
	if !args.Proposed {
		s.refresh(args.ServiceArgs, entry.ID)
	}
	s.changed(entry.TenantID, entry.ID, entry.Scope)
	return chronicleservice.EntryResponse{Common: features.OK(), Entry: entry}
}
