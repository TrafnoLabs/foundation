package impl

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"gorm.io/gorm"
)

type service struct {
	db       *gorm.DB
	store    chronicle.Store
	embedder embedservice.Service
	userName func(user uint64) string
	changes  *chronicle.Changes

	indexMu  sync.Mutex     // one entry is indexed at a time, so the latest text wins
	indexing sync.WaitGroup // indexing in the background, for tests
}

var log = logging.In("chronicle")

const (
	maxTitle   = 200
	maxShort   = 2 << 10
	maxSummary = 32 << 10
	maxContext = 256 << 10
)

// resource is the authz path of an entry; id 0 is the principal's entries
// as a whole.
func resource(p features.Principal, id uint64) string {
	if id == 0 {
		return authz.Tenant(p) + "/" + authz.Resource("user", p.UserID) + "/chronicles"
	}
	return authz.Tenant(p) + "/" + authz.Resource("chronicle", id)
}

// check runs authz.Check for action on the entry.
func check(args features.ServiceArgs, action string, id uint64) *features.ServiceResponse {
	res := resource(args.Principal, id)
	if err := authz.Check(args.Context(), args.Principal, action, res).Err(action, res); err != nil {
		return args.Fail(authz.Status, err)
	}
	return nil
}

// owned is the principal's own rows of a chronicle table.
func (s *service) owned(args features.ServiceArgs) *gorm.DB {
	return chronicle.Owned(s.db.WithContext(args.Context()), args.Principal)
}

// editable is the rows of the entries or links table the principal may
// change: their own memory and their projects' (forge 81b-1).
func (s *service) editable(args features.ServiceArgs) *gorm.DB {
	return chronicle.Editable(s.db.WithContext(args.Context()), args.Principal, chronicle.WritableProjects(args.Context(), args.Principal))
}

// links is the links the principal sees.
func (s *service) links(args features.ServiceArgs) *gorm.DB {
	return chronicle.LinksOf(s.db.WithContext(args.Context()), args.Principal, chronicle.ReadableProjects(args.Context(), args.Principal))
}

// changed tells those who have the bibles of scopes, or with "" their own
// Chronicles, open that an entry, or with 0 a type, changed.
func (s *service) changed(tenant, entry uint64, scopes ...string) {
	seen := map[string]bool{}
	for _, scope := range scopes {
		if (scope == "" || chronicle.IsProject(scope)) && !seen[scope] {
			seen[scope] = true
			s.changes.Publish(chronicle.Changed{TenantID: tenant, Scope: scope, EntryID: entry})
		}
	}
}

// find loads an entry the principal may change; any other is not found.
func (s *service) find(args features.ServiceArgs, id uint64) (chronicle.Entry, *features.ServiceResponse) {
	var e chronicle.Entry
	err := s.editable(args).First(&e, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return e, args.Fail(http.StatusNotFound, log.Code("entry_not_found").With("entryId", id).New("there is no such entry"))
	}
	if err != nil {
		return e, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	return e, nil
}

// refresh writes the facts of the entries named and of those whose facts
// name them again (forge 35f-6), then indexes every one that changed and
// the entries named.
func (s *service) refresh(args features.ServiceArgs, ids ...uint64) {
	gdb := s.db.WithContext(args.Context())
	reindex := map[uint64]bool{}
	for _, id := range ids {
		reindex[id] = true
		var e chronicle.Entry
		if err := gdb.Limit(1).Find(&e, id).Error; err != nil || e.ID == 0 {
			continue
		}
		if _, err := chronicle.RefreshFacts(gdb, &e); err != nil {
			log.With("entryId", id).Error(args.Context(), err, "cannot write the facts of entry %d", id)
		}
		referrers, err := chronicle.Referrers(gdb, e)
		if err != nil {
			log.With("entryId", id).Error(args.Context(), err, "cannot find the entries naming entry %d", id)
		}
		for i := range referrers {
			if changed, err := chronicle.RefreshFacts(gdb, &referrers[i]); err == nil && changed {
				reindex[referrers[i].ID] = true
			}
		}
	}
	for id := range reindex {
		s.index(args, id)
	}
}

// findVisible loads an entry the principal may read: theirs, their
// projects' or one shared with them; one not accepted yet only to those who
// may change it.
func (s *service) findVisible(args features.ServiceArgs, id uint64) (chronicle.Entry, *features.ServiceResponse) {
	var e chronicle.Entry
	err := chronicle.VisibleTo(s.db.WithContext(args.Context()), args.Principal, chronicle.ReadableProjects(args.Context(), args.Principal)).First(&e, id).Error
	if err == nil && e.Status != chronicle.StatusActive && !s.mayChange(args, e) {
		err = gorm.ErrRecordNotFound
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return e, args.Fail(http.StatusNotFound, log.Code("entry_not_found").With("entryId", id).New("there is no such entry"))
	}
	if err != nil {
		return e, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	return e, nil
}

// mayChange tells whether the principal may change e: their own memory's,
// or an entry of a project they write.
func (s *service) mayChange(args features.ServiceArgs, e chronicle.Entry) bool {
	if e.TenantID != args.Principal.TenantID {
		return false
	}
	if e.Scope != "" {
		return slices.Contains(chronicle.WritableProjects(args.Context(), args.Principal), e.Scope)
	}
	return e.OwnerID == args.Principal.UserID
}

// apply validates in and copies it onto e, whose ID is 0 for a new entry.
func (s *service) apply(args features.ServiceArgs, in chronicleservice.EntryInput, e *chronicle.Entry) *features.ServiceResponse {
	bad := func(code, format string, a ...any) *features.ServiceResponse {
		return args.Fail(http.StatusBadRequest, log.Code(code).Errorf(format, a...))
	}
	scope := strings.TrimSpace(in.Scope)
	if scope != "" && (scope == chronicle.ScopeTenant || !chronicle.ValidScope(scope)) {
		return bad("invalid_scope", "%q is not a project scope (project:<page>)", scope)
	}
	if scope != "" && scope != e.Scope && !slices.Contains(chronicle.WritableProjects(args.Context(), args.Principal), scope) {
		return args.Fail(http.StatusNotFound, log.Code("project_not_found").Errorf("there is no project %q", scope))
	}
	t, ok, err := chronicle.TypeFor(s.db.WithContext(args.Context()), args.Principal.TenantID, in.Type, scope)
	if err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if !ok {
		return bad("unknown_type", "there is no entry type %q", in.Type)
	}
	title := strings.TrimSpace(in.Title)
	switch {
	case title == "":
		return bad("empty_title", "the entry needs a title")
	case utf8.RuneCountInString(title) > maxTitle:
		return bad("title_too_long", "the title is longer than %d characters", maxTitle)
	case len(in.ShortSummary) > maxShort:
		return bad("summary_too_long", "the short summary is longer than %d KB", maxShort>>10)
	case len(in.FullSummary) > maxSummary:
		return bad("summary_too_long", "the full summary is longer than %d KB", maxSummary>>10)
	case len(in.FullContext) > maxContext:
		return bad("context_too_long", "the full context is longer than %d KB", maxContext>>10)
	}

	fields := in.Fields
	if len(fields) == 0 || string(fields) == "null" {
		fields = json.RawMessage(`{}`)
	}
	var value map[string]any
	if err := json.Unmarshal(fields, &value); err != nil {
		return bad("invalid_fields", "the fields are not a JSON object")
	}
	if t.Custom {
		var raw map[string]json.RawMessage
		_ = json.Unmarshal(fields, &raw)
		checked, err := chronicle.CheckFields(t, raw)
		if err != nil {
			return bad("invalid_fields", "%v", err)
		}
		fields, _ = json.Marshal(checked)
	} else if schema, err := config.ParseSchema(t.Fields); err == nil {
		// Fields of another type, kept from before a type change, are dropped
		for k := range value {
			if _, ok := schema.Properties[k]; !ok {
				delete(value, k)
			}
		}
		if errs := schema.Validate(value); len(errs) > 0 {
			return bad("invalid_fields", "%s: %s", errs[0].Path, errs[0].Message)
		}
		fields, _ = json.Marshal(value)
	}

	if in.ParentID != 0 {
		if in.ParentID == e.ID {
			return bad("invalid_parent", "an entry cannot be its own parent")
		}
		var entries []chronicle.Entry
		if err := s.editable(args).Where("COALESCE(scope, '') = ?", scope).Select("id", "parent_id", "type").Find(&entries).Error; err != nil {
			return args.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
		byID := make(map[uint64]chronicle.Entry, len(entries))
		for _, x := range entries {
			byID[x.ID] = x
		}
		parent, ok := byID[in.ParentID]
		if !ok {
			return bad("invalid_parent", "there is no such parent entry")
		}
		if len(t.ParentTypes) > 0 && !slices.Contains(t.ParentTypes, parent.Type) {
			return bad("invalid_parent", "a %s goes under a %s, not a %s", t.Title, strings.Join(t.ParentTypes, " or "), parent.Type)
		}
		for _, ancestor := range chronicle.WithAncestors([]uint64{in.ParentID}, byID) {
			if e.ID != 0 && ancestor == e.ID {
				return bad("invalid_parent", "an entry cannot be moved under its own child")
			}
		}
	}

	e.Type, e.Title, e.ParentID, e.Fields, e.Scope = t.ID, title, in.ParentID, string(fields), scope
	e.ShortSummary, e.FullSummary, e.FullContext = strings.TrimSpace(in.ShortSummary), strings.TrimSpace(in.FullSummary), in.FullContext
	return nil
}
