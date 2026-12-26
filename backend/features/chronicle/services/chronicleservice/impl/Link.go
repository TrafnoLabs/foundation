package impl

import (
	"net/http"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/live"
	"gorm.io/gorm"
)

const maxLinkNote = 1000

// Link relates two entries the principal may change, or unlinks them. A
// related link has no direction, so linking B to A when A is linked to B
// changes nothing; a typed link (forge 35f-6, "sister of") reads from
// FromID to ToID and is kept once per kind and the scene it begins at. Both
// entries' facts are written again.
func (s *service) Link(args chronicleservice.LinkArgs) chronicleservice.LinkResponse {
	if failed := check(args.ServiceArgs, "chronicle.write", args.FromID); failed != nil {
		return chronicleservice.LinkResponse{Common: *failed}
	}
	bad := func(msg string) chronicleservice.LinkResponse {
		return chronicleservice.LinkResponse{Common: *args.Fail(http.StatusBadRequest, log.Code("invalid_link").New(msg))}
	}
	fail := func(err error) chronicleservice.LinkResponse {
		return chronicleservice.LinkResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	links := func() *gorm.DB { return s.editable(args.ServiceArgs) }
	var one chronicle.EntryLink
	if args.ID != 0 {
		if err := links().Limit(1).Find(&one, args.ID).Error; err != nil {
			return fail(err)
		}
		if one.ID == 0 {
			return chronicleservice.LinkResponse{Common: *args.Fail(http.StatusNotFound, log.Code("link_not_found").New("there is no such link"))}
		}
		args.FromID, args.ToID = one.FromID, one.ToID
		if args.Kind == "" {
			args.Kind = one.Kind
		}
	}
	if args.FromID == args.ToID {
		return bad("an entry cannot be linked to itself")
	}
	var ends [2]chronicle.Entry
	for i, id := range []uint64{args.FromID, args.ToID} {
		e, failed := s.find(args.ServiceArgs, id)
		if failed != nil {
			return chronicleservice.LinkResponse{Common: *failed}
		}
		ends[i] = e
	}
	if ends[0].Scope != ends[1].Scope && !args.Remove {
		return bad("the two entries are not in the same project, so they cannot be linked")
	}
	kind := strings.TrimSpace(args.Kind)
	if kind == "" {
		kind = chronicle.LinkRelated
	}
	if len(kind) > 60 || strings.ContainsAny(kind, "\n\r") {
		return bad("a link's kind is one short line")
	}
	var details chronicleservice.LinkDetails
	if args.Details != nil {
		details = *args.Details
		details.Note = strings.TrimSpace(details.Note)
		for _, scene := range []string{details.Begins, details.Ends, details.Revealed} {
			if scene != "" && !live.ValidToken(scene) {
				return bad("a link begins, ends and is revealed at a scene, named by its page's id")
			}
		}
		if len(details.Note) > maxLinkNote {
			return bad("the note is too long")
		}
	}

	between := links().Where("((from_id = ? AND to_id = ?) OR (from_id = ? AND to_id = ?)) AND (kind = ? OR kind = '')", args.FromID, args.ToID, args.ToID, args.FromID, kind)
	switch {
	case one.ID != 0:
		between = links().Where("id = ?", one.ID)
	case args.Remove && args.Kind == "":
		between = links().Where("(from_id = ? AND to_id = ?) OR (from_id = ? AND to_id = ?)", args.FromID, args.ToID, args.ToID, args.FromID)
	case kind != chronicle.LinkRelated:
		between = links().Where("from_id = ? AND to_id = ? AND kind = ?", args.FromID, args.ToID, kind)
		if args.Details != nil {
			between = between.Where("COALESCE(begins, '') = ?", details.Begins)
		}
	}
	if args.Remove {
		if err := between.Delete(&chronicle.EntryLink{}).Error; err != nil {
			return fail(err)
		}
	} else {
		var link chronicle.EntryLink
		if err := between.Order("id").Limit(1).Find(&link).Error; err != nil {
			return fail(err)
		}
		if link.ID == 0 {
			link = chronicle.EntryLink{Tenanted: db.TenantOf(args.Principal), Owned: db.OwnedBy(args.Principal), FromID: args.FromID, ToID: args.ToID, Scope: ends[0].Scope}
		}
		if link.ID == 0 || args.Details != nil || one.ID != 0 {
			link.Kind = kind
			if args.Details != nil {
				link.Begins, link.Ends, link.Secret, link.Revealed, link.Note = details.Begins, details.Ends, details.Secret, details.Revealed, details.Note
			}
			if err := s.db.WithContext(args.Context()).Save(&link).Error; err != nil {
				return fail(err)
			}
		}
	}
	s.refresh(args.ServiceArgs, args.FromID, args.ToID)
	s.changed(args.Principal.TenantID, args.FromID, ends[0].Scope, ends[1].Scope)
	resp := chronicleservice.LinkResponse{Common: features.OK()}
	if err := links().Where("from_id = ? OR to_id = ?", args.FromID, args.FromID).Order("id").Find(&resp.Links).Error; err != nil {
		return fail(err)
	}
	return resp
}
