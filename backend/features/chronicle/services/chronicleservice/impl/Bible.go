package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/db"
	"gorm.io/gorm"
)

// Bible returns a project's entries, links and types: to its readers what
// is accepted, to its writers what waits for a yes too.
func (s *service) Bible(args chronicleservice.BibleArgs) chronicleservice.BibleResponse {
	if failed := check(args.ServiceArgs, "chronicle.read", 0); failed != nil {
		return chronicleservice.BibleResponse{Common: *failed}
	}
	fail := func(err error) chronicleservice.BibleResponse {
		return chronicleservice.BibleResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	write, ok := chronicle.Projects(args.Context(), args.Principal)[args.Scope]
	if args.Principal.Kind == features.PrincipalService && chronicle.IsProject(args.Scope) {
		ok = true // the server's own work, such as finding who is in a scene
	}
	if !ok {
		return chronicleservice.BibleResponse{Common: *args.Fail(http.StatusNotFound, log.Code("project_not_found").Errorf("there is no project %q", args.Scope))}
	}
	resp := chronicleservice.BibleResponse{Common: features.OK(), Write: write}
	in := func() *gorm.DB {
		return s.db.WithContext(args.Context()).Scopes(db.InTenant(args.Principal.TenantID)).Where("scope = ?", args.Scope)
	}
	entries := in()
	if !write {
		entries = entries.Where("status = ?", chronicle.StatusActive)
	}
	if err := entries.Order("type, title, id").Find(&resp.Entries).Error; err != nil {
		return fail(err)
	}
	if err := in().Order("id").Find(&resp.Links).Error; err != nil {
		return fail(err)
	}
	types, err := chronicle.TypesIn(s.db.WithContext(args.Context()), args.Principal.TenantID, []string{args.Scope})
	if err != nil {
		return fail(err)
	}
	for _, t := range types {
		if t.Scope == args.Scope {
			resp.Types = append(resp.Types, t)
		}
	}
	return resp
}
