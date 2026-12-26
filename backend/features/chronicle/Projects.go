package chronicle

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features"
)

// ProjectGrant is a project a principal may read the entries of, and with
// Write change them.
type ProjectGrant struct {
	Scope string // "project:<page>"
	Write bool
}

// ProjectAccess gives the projects whose entries a principal may read or
// change (forge 35f-6, 81b-1): Docs' writing projects (docs.Projects),
// whose page's readers share its story bible and whose writers keep it.
// A project's entries belong to the project, whoever made them: without
// access to it, not even their maker sees them.
type ProjectAccess func(ctx context.Context, p features.Principal) []ProjectGrant

var projectAccess atomic.Pointer[ProjectAccess]

// SetProjectAccess sets who reads and writes projects' entries; with nil
// nobody does.
func SetProjectAccess(fn ProjectAccess) {
	if fn == nil {
		projectAccess.Store(nil)
		return
	}
	projectAccess.Store(&fn)
}

// Projects are the project scopes p may read, true for those p may change.
// Only people of the tenant read projects: an agent, an app and a guest
// get none.
func Projects(ctx context.Context, p features.Principal) map[string]bool {
	fn := projectAccess.Load()
	if fn == nil || p.Kind != features.PrincipalUser || p.Guest {
		return nil
	}
	out := map[string]bool{}
	for _, g := range (*fn)(ctx, p) {
		if IsProject(g.Scope) {
			out[g.Scope] = out[g.Scope] || g.Write
		}
	}
	return out
}

// ReadableProjects are the project scopes p may read the entries of.
func ReadableProjects(ctx context.Context, p features.Principal) []string {
	return scopes(Projects(ctx, p), false)
}

// WritableProjects are the project scopes p may change the entries of.
func WritableProjects(ctx context.Context, p features.Principal) []string {
	return scopes(Projects(ctx, p), true)
}

func scopes(projects map[string]bool, write bool) []string {
	var out []string
	for s, w := range projects {
		if w || !write {
			out = append(out, s)
		}
	}
	return out
}

// IsProject tells whether scope is a project's.
func IsProject(scope string) bool {
	return strings.HasPrefix(scope, ScopeProject) && ValidScope(scope)
}
