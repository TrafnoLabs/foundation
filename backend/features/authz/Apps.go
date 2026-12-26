package authz

import (
	"slices"
	"strings"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Apps tells whether an application is installed in a tenant. It is asked
// at every check of a type that belongs to one (ResourceType.App), so it
// answers from memory.
type Apps func(tenant uint64, app string) bool

var appsOf atomic.Pointer[Apps]

// SetApps sets where installs are looked up (the application catalog's
// wiring); nil, as in a server or a test without a catalog, holds no type
// back.
func SetApps(a Apps) {
	if a == nil {
		appsOf.Store(nil)
		return
	}
	appsOf.Store(&a)
}

// HasApp tells whether what belongs to app is there in tenant: its
// resource types' actions and its tools. What belongs to none always is.
func HasApp(tenant uint64, app string) bool {
	a := appsOf.Load()
	return app == "" || a == nil || (*a)(tenant, app)
}

// AppOf is the app a permission's resource type belongs to, or "".
func AppOf(reg *extensions.Registry, permission string) string {
	typ, _, _ := actionOf(reg, permission)
	return typ.App
}

// AppsChanged is called when an app was installed in or taken out of a
// tenant: those whose access is watched are told if that changed it.
func AppsChanged() {
	if pol := installed.Load(); pol != nil {
		pol.mu.Lock()
		defer pol.mu.Unlock()
		pol.compareSoon()
	}
}

// missingTypes are the resource types whose app the tenant does not have.
func (pol *Policy) missingTypes(tenant uint64) []string {
	var out []string
	for _, t := range ResourceTypes.All(pol.registry) {
		if !HasApp(tenant, t.App) {
			out = append(out, t.ID)
		}
	}
	return out
}

// without is perms with none of the types'.
func without(perms, types []string) []string {
	if len(types) == 0 {
		return perms
	}
	return slices.DeleteFunc(slices.Clone(perms), func(perm string) bool {
		if _, plain, ok := ScopedPermission(perm); ok {
			perm = plain
		}
		typ, _, _ := strings.Cut(perm, ".")
		return slices.Contains(types, typ)
	})
}
