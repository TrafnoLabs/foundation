package data

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// EraseDeleted removes for good the deleted records of an entity type
// (forge 83b-1): their events leave the tenant's stream, so nothing of what
// they held can be read or brought back. Only an installed app may, for a
// type of its own, and only one whose records no follower of its own keeps
// elsewhere: not one kept in a table, nor one with searchable fields. It
// may run again. It gives how many were erased.
func EraseDeleted(args features.ServiceArgs, deps Deps, entity string) (int, error) {
	e, problems := Entity(args, deps.Projections, entity)
	if problems != nil {
		return 0, log.Code("entity_not_found").Errorf("%s", problems[0].Message)
	}
	if args.Principal.Kind != features.PrincipalApp || e.Owner != "app:"+args.Principal.App {
		return 0, log.Code("not_the_app").With("status", http.StatusForbidden).Errorf("only the app that defines %s erases its records", entity)
	}
	if e.SQL() || searchable(e) {
		return 0, log.Code("erase_unsupported").Errorf("the records of %s are kept in a table or a search index too, and cannot be erased", entity)
	}
	return deps.Projections.EraseDeleted(args.Context(), args.Principal.TenantID, Projector, entity, EventDeleted)
}

func searchable(e records.EntityType) bool {
	for _, f := range e.Fields {
		if f.Searchable {
			return true
		}
	}
	return false
}
