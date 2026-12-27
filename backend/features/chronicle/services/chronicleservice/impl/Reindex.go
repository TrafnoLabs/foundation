package impl

import (
	"net/http"
	"slices"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
)

// Reindex brings the entries table up to date, synchronously: the named
// entries, or every entry whose text the table does not hold embedded,
// removing rows whose entry is gone or no longer active. A service
// principal reindexes every tenant, and then drops what other embedding
// models made (forge 099-073); a user only their own entries.
func (s *service) Reindex(args chronicleservice.ReindexArgs) chronicleservice.ReindexResponse {
	if failed := check(args.ServiceArgs, "chronicle.write", 0); failed != nil {
		return chronicleservice.ReindexResponse{Common: *failed}
	}
	resp := chronicleservice.ReindexResponse{Common: features.OK()}
	if s.store == nil {
		return resp
	}
	fail := func(err error) chronicleservice.ReindexResponse {
		return chronicleservice.ReindexResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	q := s.db.WithContext(args.Context())
	if args.Principal.Kind != features.PrincipalService {
		q = chronicle.Owned(q, args.Principal)
	}
	if args.Scope != "" {
		// A project closed to AI or opened again (forge 81c-1)
		if !slices.Contains(chronicle.WritableProjects(args.Context(), args.Principal), args.Scope) {
			return chronicleservice.ReindexResponse{Common: *args.Fail(http.StatusForbidden, log.Code("project_read_only").New("you may not change this project"))}
		}
		q = s.db.WithContext(args.Context()).Where("tenant_id = ? AND scope = ?", args.Principal.TenantID, args.Scope)
	}
	if len(args.EntryIDs) > 0 {
		q = q.Where("id IN ?", args.EntryIDs)
	}
	var entries []chronicle.Entry
	if err := q.Find(&entries).Error; err != nil {
		return fail(err)
	}

	byID := make(map[uint64]chronicle.Entry, len(entries))
	for _, e := range entries {
		byID[e.ID] = e
	}
	var stale []uint64
	all := args.Principal.Kind == features.PrincipalService
	settle := func() error { return nil }
	if len(args.EntryIDs) > 0 {
		for _, e := range entries {
			stale = append(stale, e.ID)
		}
	} else {
		// Settled at the end only if this is still the model in use
		if d := s.describe(args.ServiceArgs); all && d.Model != "" {
			settle = func() error {
				if store, ok := s.store.(chronicle.Settler); ok {
					return store.Settle(args.Context(), d.Model, d.Dimensions)
				}
				return nil
			}
		}
		stored, err := s.store.Hashes(args.Context())
		if err != nil {
			return fail(err)
		}
		// An entry embedded by another model is stale too (forge 64f-3)
		model := s.embedModel(args.ServiceArgs)
		closed, unknown := map[string]bool{}, map[string]bool{} // by tenant and project, asked once each
		for _, e := range entries {
			if e.Status != chronicle.StatusActive {
				continue
			}
			key := strconv.FormatUint(e.TenantID, 10) + "/" + e.Scope
			if _, asked := closed[key]; !asked {
				c, err := chronicle.Closed(args.Context(), e.TenantID, e.Scope)
				if unknown[key] = err != nil; err != nil {
					log.With("scope", e.Scope).Warn(args.Context(), "cannot tell whether a project is closed to AI, so its entries are left as they are: %v", err)
				}
				closed[key] = c
			}
			if unknown[key] {
				continue
			}
			if (args.Force && all) || stored[e.ID] != indexedAs(e, model, closed[key]) {
				stale = append(stale, e.ID)
			}
		}
		// Only a service principal sees every row, so only it removes the
		// rows of deleted entries
		if all {
			for id := range stored {
				if _, ok := byID[id]; !ok {
					if err := s.store.Delete(args.Context(), id); err != nil {
						return fail(err)
					}
				}
			}
		}
		// The table no longer holds what IndexedHash says, so it is reset
		if len(stale) > 0 {
			if err := s.db.WithContext(args.Context()).Model(&chronicle.Entry{}).Where("id IN ?", stale).UpdateColumn("indexed_hash", "").Error; err != nil {
				return fail(err)
			}
		}
	}
	whole := true
	for _, id := range stale {
		call := args.ServiceArgs
		if call.Principal.Kind == features.PrincipalService {
			// Usage is attributed to the entry's owner
			e := byID[id]
			call.Principal = features.Principal{Kind: features.PrincipalUser, UserID: e.OwnerID, TenantID: e.TenantID}
		}
		wrote, missed, err := s.indexNow(call, id)
		if err != nil {
			return fail(err)
		}
		if wrote {
			resp.Indexed++
		}
		switch {
		case missed == nil || missed.ErrorCode == "model_not_allowed":
		case missed.ErrorCode == "provider_not_configured":
			whole = false // a key set later reindexes
		default:
			whole, resp.Problem = false, missed.Message
		}
	}
	if whole {
		if err := settle(); err != nil {
			return fail(err)
		}
	}
	return resp
}
