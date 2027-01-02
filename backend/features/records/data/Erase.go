package data

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// EraseDeleted removes for good the deleted records of an entity type
// (forge 83b-1): their events leave the tenant's stream, so nothing of what
// they held can be read or brought back. Only an installed app may, for a
// type of its own, and only one whose records no follower of its own keeps
// elsewhere: not one kept in a table, nor one with searchable fields. It
// may run again. It gives how many were erased.
func EraseDeleted(args features.ServiceArgs, deps Deps, entity string) (int, error) {
	if _, err := erasable(args, deps, entity); err != nil {
		return 0, err
	}
	return deps.Projections.EraseDeleted(args.Context(), args.Principal.TenantID, Projector, entity, EventDeleted)
}

// EraseWithFiles is EraseDeleted that deletes for good, before a record's
// events go, every file the record ever held (forge 65d-1), whoever
// uploaded it: its events are what says which, so nothing else has to keep
// a list. A file another record took from the same upload goes too.
func EraseWithFiles(args features.ServiceArgs, deps Deps, entity string) (int, error) {
	e, err := erasable(args, deps, entity)
	if err != nil {
		return 0, err
	}
	files, ok := deps.Files.(interface {
		Delete(ctx context.Context, tenant uint64, id string) error
	})
	if !ok {
		return 0, log.Code("files_unavailable").Errorf("files are not kept here")
	}
	ctx, tenant := args.Context(), args.Principal.TenantID
	return deps.Projections.EraseDeletedIf(ctx, tenant, Projector, entity, EventDeleted, func(last live.Event) (bool, error) {
		if v, there, err := deps.Projections.Get(ctx, tenant, Projector, last.Target.Key()); err != nil {
			return false, err
		} else if there && v.Value != nil {
			return false, nil // made again, and may hold them
		}
		held := map[string]bool{}
		if err := deps.Projections.History(ctx, tenant, last.Target, func(ev live.Event) bool {
			var c Change
			if json.Unmarshal(ev.Data, &c) != nil {
				return true
			}
			for _, f := range e.Fields {
				for _, in := range []map[string]json.RawMessage{c.Values, c.Old} {
					for _, r := range records.FilesOf(f, in[f.ID]) {
						held[r.ID] = true
					}
				}
			}
			return true
		}); err != nil {
			return false, err
		}
		for id := range held {
			// Gone already when this runs again
			if _, there, err := deps.Files.Uploader(ctx, tenant, id); err != nil {
				return false, err
			} else if !there {
				continue
			}
			if err := files.Delete(ctx, tenant, id); err != nil {
				return false, err
			}
		}
		return true, nil
	})
}

// erasable is the entity type when the principal may erase its records.
func erasable(args features.ServiceArgs, deps Deps, entity string) (records.EntityType, error) {
	e, problems := Entity(args, deps.Projections, entity)
	if problems != nil {
		return e, log.Code("entity_not_found").Errorf("%s", problems[0].Message)
	}
	if args.Principal.Kind != features.PrincipalApp || e.Owner != "app:"+args.Principal.App {
		return e, log.Code("not_the_app").With("status", http.StatusForbidden).Errorf("only the app that defines %s erases its records", entity)
	}
	if e.SQL() || searchable(e) {
		return e, log.Code("erase_unsupported").Errorf("the records of %s are kept in a table or a search index too, and cannot be erased", entity)
	}
	return e, nil
}

func searchable(e records.EntityType) bool {
	for _, f := range e.Fields {
		if f.Searchable {
			return true
		}
	}
	return false
}
