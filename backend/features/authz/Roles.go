package authz

import (
	"context"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Built-in roles have reserved IDs, far below any TSID, so grants can name
// them like custom roles.
const (
	RoleSuperAdmin  uint64 = 1
	RoleTenantAdmin uint64 = 2
	RoleAppAdmin    uint64 = 3
	RoleGlobalMod   uint64 = 4
	RoleOwner       uint64 = 5
	RoleAdmin       uint64 = 6
	RoleModerator   uint64 = 7
	RoleEditor      uint64 = 8
	RoleViewer      uint64 = 9
)

// Role is a named set of permissions, granted at a scope: OnApp roles are
// granted on the application, OnTenant roles on a tenant or below.
type Role struct {
	ID          uint64
	Name        string
	Description string
	Scope       string // OnApp or OnTenant
	TenantID    uint64 // a custom role's tenant
	BuiltIn     bool
	Permissions []string // "*" is every permission
	Revision    int
	// App is the app whose role this is (forge 05c), empty for every other;
	// AppRole is its id in the app's manifest.
	App     string
	AppRole string
	// Rules are an app role's row rules by key (an entity type's id),
	// expressions the owning feature runs (records); see RowRules.
	Rules map[string]string
	// AgentWarning is shown when the role is granted to an agent (an app
	// role's, from its manifest; forge 7p-4).
	AgentWarning string
	// Guests tells whether a guest may hold an app role (forge 26j-4a);
	// built-in and custom roles decide by GuestMay.
	Guests bool
	// Members tells that every member of the role's tenant holds an app
	// role without a grant (forge 26l-2a; guests only with Guests).
	Members bool
	// Apps tells that every app installed in the role's tenant holds an app
	// role without a grant (forge 26l-5).
	Apps bool
	// AppRuns tells that the app's own principal may run an agent holding
	// this app role (forge 49e-3, MayUseAgent).
	AppRuns bool
	// ByApp tells that the app grants or holds the role itself, so it is
	// not offered for a group (forge 88c).
	ByApp bool
	// Pinned is the one tenant a contributed role is granted and held in
	// (forge 68e-1: the Global spaces administrator, on the global
	// tenant); a grant of it anywhere else is refused and holds nothing.
	Pinned uint64
	// Fences tells that a contributed role reaches past every fence, as the
	// tenant's Owner does (forge 68e-1).
	Fences bool
	// SuperOnly tells that only a Super Administrator grants the role, and
	// that a guest never holds it (forge 68e-1).
	SuperOnly bool
}

// Holds tells whether the role contains permission.
func (r Role) Holds(permission string) bool {
	return slices.Contains(r.Permissions, "*") || slices.Contains(r.Permissions, permission)
}

// HoldsOn tells whether the role holds action on the resource at path: a
// plain permission anywhere it is granted, and a scoped one
// ("app:tasks/entity:task/record.read", an app's role) only on its scope,
// a path below the tenant, and under it.
func (r Role) HoldsOn(action string, path []string) bool {
	if r.Holds(action) {
		return true
	}
	if len(path) > 0 && strings.HasPrefix(path[0], "tenant:") {
		path = path[1:]
	}
	for _, p := range r.Permissions {
		scope, perm, ok := ScopedPermission(p)
		if ok && perm == action && Covers(scope, path) {
			return true
		}
	}
	return false
}

// NamesOn tells whether the role holds action on the resource at path
// through a scoped permission whose scope names seg ("app:mail"), so a
// fence at seg does not stop it (forge 40f).
func (r Role) NamesOn(action string, path []string, seg string) bool {
	if len(path) > 0 && strings.HasPrefix(path[0], "tenant:") {
		path = path[1:]
	}
	for _, p := range r.Permissions {
		scope, perm, ok := ScopedPermission(p)
		if ok && perm == action && slices.Contains(scope, seg) && Covers(scope, path) {
			return true
		}
	}
	return false
}

// ScopedPermission splits an app role's permission into its scope below
// the tenant and the permission: "app:tasks/entity:task/record.read" is
// [app:tasks entity:task] and record.read.
func ScopedPermission(p string) (scope []string, permission string, ok bool) {
	i := strings.LastIndex(p, "/")
	if i <= 0 {
		return nil, p, false
	}
	return strings.Split(p[:i], "/"), p[i+1:], true
}

// builtin describes a built-in role by the actions it takes.
type builtin struct {
	Role
	takes func(t ResourceType, a Action) bool
}

func classIn(classes ...Class) func(ResourceType, Action) bool {
	return func(_ ResourceType, a Action) bool {
		return a.On == OnTenant && slices.Contains(classes, a.Class)
	}
}

var builtins = []builtin{
	{Role{ID: RoleSuperAdmin, Name: "Super Administrator", Scope: OnApp, Description: "Everything, everywhere"},
		nil},
	{Role{ID: RoleTenantAdmin, Name: "Tenant Administrator", Scope: OnApp, Description: "Create, delete and administer any tenant and its members; no access to tenant content unless also granted"},
		func(t ResourceType, _ Action) bool { return t.ID == "tenant" || t.ID == "user" }},
	{Role{ID: RoleAppAdmin, Name: "Application Administrator", Scope: OnApp, Description: "Maintain the server's secrets, write-only"},
		func(t ResourceType, _ Action) bool { return t.ID == "secret" }},
	{Role{ID: RoleGlobalMod, Name: "Global Moderator", Scope: OnApp, Description: "Moderate content shared to the global tenant"},
		func(_ ResourceType, a Action) bool { return a.On == OnApp && a.Class == ClassModerate }},
	{Role{ID: RoleOwner, Name: "Owner", Scope: OnTenant, Description: "Everything in the tenant, including deleting it"},
		func(_ ResourceType, a Action) bool { return a.On == OnTenant }},
	{Role{ID: RoleAdmin, Name: "Administrator", Scope: OnTenant, Description: "Everything in the tenant but deleting: its settings, members, roles and sharing, and its content"},
		classIn(ClassRead, ClassWrite, ClassCreate, ClassExecute, ClassShare, ClassModerate, ClassAdmin)},
	{Role{ID: RoleModerator, Name: "Moderator", Scope: OnTenant, Description: "Moderate shares out of the tenant and flagged content"},
		classIn(ClassRead, ClassModerate)},
	{Role{ID: RoleEditor, Name: "Editor", Scope: OnTenant, Description: "Read, write, create and run"},
		classIn(ClassRead, ClassWrite, ClassCreate, ClassExecute)},
	{Role{ID: RoleViewer, Name: "Viewer", Scope: OnTenant, Description: "Read"},
		classIn(ClassRead)},
}

// ContributedRole is a built-in tenant role a feature contributes, such as
// Forge's Mail administrator (forge 07f): fixed permissions, usually
// scoped ("config:mail/config.write", "connectors:mail/connection.manage"),
// granted on a tenant like any role, neither edited nor deleted. Its ID is
// reserved, from FirstContributedRole to LastContributedRole.
type ContributedRole struct {
	extensions.Descriptor
	Role Role
}

// The contributed roles' reserved IDs.
const (
	FirstContributedRole uint64 = 100
	LastContributedRole  uint64 = 999
)

// RoleGlobalSpacesAdmin is the contributed role that runs the global
// tenant's spaces (forge 68e-1), pinned to the global tenant, granted only
// by a Super Administrator; its holders act in the global tenant as its
// Owner would, without being its members.
const RoleGlobalSpacesAdmin uint64 = 120

// GlobalSpacesAdmin is that role, which the server contributes.
func GlobalSpacesAdmin() Role {
	return Role{ID: RoleGlobalSpacesAdmin, Name: "Global spaces administrator",
		Description: "Runs the deployment's global spaces in the global tenant: makes them, sets who moderates and reads them, and invites people from every tenant",
		Permissions: []string{"*"}, Pinned: features.GlobalTenantID, Fences: true, SuperOnly: true}
}

// ContributedRoles is the point contributed built-in roles are registered on.
var ContributedRoles = extensions.NewPoint[ContributedRole]("authz.role", "Built-in tenant roles contributed by features, with fixed permissions")

// Builtins are the built-in roles, their permissions taken from the
// registry's resource types, then the contributed ones.
func Builtins(reg *extensions.Registry) []Role {
	out := make([]Role, 0, len(builtins))
	for _, b := range builtins {
		r := b.Role
		r.BuiltIn = true
		if b.takes == nil {
			r.Permissions = []string{"*"}
		} else {
			r.Permissions = []string{}
			for _, t := range ResourceTypes.All(reg) {
				for _, a := range t.Actions {
					if a.On == "" {
						a.On = OnTenant
					}
					if a.Class != ClassSelf && !a.Named && b.takes(t, a) {
						r.Permissions = append(r.Permissions, Permission(t.ID, a.Name))
					}
				}
			}
		}
		out = append(out, r)
	}
	for _, c := range ContributedRoles.All(reg) {
		r := c.Role
		if r.ID < FirstContributedRole || r.ID > LastContributedRole {
			log.Warn(context.Background(), "authz: contributed role %q has id %d, outside %d-%d, and is left out", r.Name, r.ID, FirstContributedRole, LastContributedRole)
			continue
		}
		r.BuiltIn, r.Scope, r.TenantID, r.App = true, OnTenant, 0, ""
		if r.Permissions == nil {
			r.Permissions = []string{}
		}
		out = append(out, r)
	}
	return out
}

// IsBuiltin tells whether id is a built-in role's, contributed ones included.
func IsBuiltin(id uint64) bool {
	return id >= RoleSuperAdmin && id <= RoleViewer || id >= FirstContributedRole && id <= LastContributedRole
}
