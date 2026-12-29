package impl

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/db"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// keptID is the id of the entry kept of key: made from it, so that two
// processes that write it at once write one entry.
func keptID(tenant uint64, scope, key string) uint64 {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s", tenant, scope, key)))
	return binary.BigEndian.Uint64(sum[:8]) >> 1 // what a database's integer holds
}

// keptByApp refuses a change by hand to an entry an app keeps itself (forge
// 394g-1).
func keptByApp(args features.ServiceArgs, types ...string) *features.ServiceResponse {
	for _, t := range types {
		if chronicle.Kept(t) {
			return args.Fail(http.StatusConflict, log.Code("entry_kept").New("Story Desk writes this entry from the map itself: change the map, and the entry follows"))
		}
	}
	return nil
}

// Keep writes or deletes the entry an app keeps of something of its own,
// and does nothing when it is as it should be.
func (s *service) Keep(args chronicleservice.KeepArgs) chronicleservice.EntryResponse {
	fail := func(status uint16, err error) chronicleservice.EntryResponse {
		return chronicleservice.EntryResponse{Common: *args.Fail(status, err)}
	}
	if failed := check(args.ServiceArgs, "chronicle.write", 0); failed != nil {
		return chronicleservice.EntryResponse{Common: *failed}
	}
	switch {
	case args.Principal.Kind != features.PrincipalService:
		return fail(authz.Status, log.Code("service_only").New("only the app whose entries they are keeps them"))
	case !chronicle.IsProject(args.Scope):
		return fail(http.StatusBadRequest, log.Code("invalid_scope").Errorf("%q is not a project scope (project:<page>)", args.Scope))
	case args.Key == "":
		return fail(http.StatusBadRequest, log.Code("invalid_key").New("the entry needs a key"))
	}
	id := keptID(args.Principal.TenantID, args.Scope, args.Key)
	if args.ParentKey != "" {
		args.ParentID = keptID(args.Principal.TenantID, args.Scope, args.ParentKey)
	}
	gdb := s.db.WithContext(args.Context())
	var before chronicle.Entry
	err := gdb.Scopes(db.InTenant(args.Principal.TenantID)).First(&before, id).Error
	had := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if args.Gone {
		if !had {
			return chronicleservice.EntryResponse{Common: features.OK()}
		}
		if resp := s.remove(args.ServiceArgs, before); resp.Common.Code >= 300 {
			return chronicleservice.EntryResponse{Common: resp.Common}
		}
		return chronicleservice.EntryResponse{Common: features.OK(), Entry: before}
	}
	if !chronicle.Kept(args.Type) {
		return fail(http.StatusBadRequest, log.Code("unknown_type").Errorf("no app keeps entries of the type %q", args.Type))
	}
	// The type comes with the first of its entries, and stays as the
	// project has made it
	typ := chronicle.WorldMap
	typ.Scope = args.Scope
	if problems := chronicle.CheckType(&typ); len(problems) > 0 {
		return fail(http.StatusInternalServerError, errors.New(problems[0].Message))
	}
	if _, err := saveType(gdb, args.Principal, typ, "", true); err != nil {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(args.Fields, &raw)
	checked, err := chronicle.CheckFields(typ, raw)
	if err != nil {
		return fail(http.StatusBadRequest, log.Code("invalid_fields").Wrap(err))
	}
	fields, _ := json.Marshal(checked)
	entry := before
	entry.ID, entry.Tenanted, entry.Status, entry.Scope = id, db.TenantOf(args.Principal), chronicle.StatusActive, args.Scope
	entry.Type, entry.Title, entry.ShortSummary, entry.FullSummary = args.Type, cut(args.Title, maxTitle), cut(args.ShortSummary, maxShort), cut(args.FullSummary, maxSummary)
	entry.Fields, entry.ParentID = string(fields), args.ParentID
	if had && entry == before {
		return chronicleservice.EntryResponse{Common: features.OK(), Entry: before}
	}
	if err := gdb.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns(
		[]string{"type", "title", "short_summary", "full_summary", "fields", "parent_id", "status", "updated_at"})}).Create(&entry).Error; err != nil {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	_, _ = chronicle.RefreshFacts(gdb, &entry)
	s.refresh(args.ServiceArgs, entry.ID)
	s.changed(entry.TenantID, entry.ID, entry.Scope)
	return chronicleservice.EntryResponse{Common: features.OK(), Entry: entry}
}

// cut is no more than most bytes of a text, at a rune's edge.
func cut(text string, most int) string {
	if len(text) <= most {
		return text
	}
	for most > 0 && text[most]&0xC0 == 0x80 {
		most--
	}
	return text[:most]
}
