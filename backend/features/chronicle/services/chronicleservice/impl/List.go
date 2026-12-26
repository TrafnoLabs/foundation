package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
)

// List returns every entry the principal may change, proposed ones
// included, the links they see, then the active entries shared with them.
func (s *service) List(args chronicleservice.ListArgs) chronicleservice.ListResponse {
	if failed := check(args.ServiceArgs, "chronicle.read", 0); failed != nil {
		return chronicleservice.ListResponse{Common: *failed}
	}
	resp := chronicleservice.ListResponse{Common: features.OK()}
	if err := s.editable(args.ServiceArgs).Order("type, title, id").Find(&resp.Entries).Error; err != nil {
		return chronicleservice.ListResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	var shared []chronicle.Entry
	seen := make([]uint64, 0, len(resp.Entries)+1)
	for _, e := range append(resp.Entries, chronicle.Entry{}) {
		seen = append(seen, e.ID)
	}
	err := chronicle.VisibleTo(s.db.WithContext(args.Context()), args.Principal, chronicle.ReadableProjects(args.Context(), args.Principal)).
		Where("id NOT IN ? AND status = ?", seen, chronicle.StatusActive).
		Order("type, title, id").Find(&shared).Error
	if err != nil {
		return chronicleservice.ListResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	resp.Entries = append(resp.Entries, shared...)
	if err := s.links(args.ServiceArgs).Order("id").Find(&resp.Links).Error; err != nil {
		return chronicleservice.ListResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	return resp
}
