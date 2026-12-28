package authz

import (
	"strings"

	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Class is what kind of thing an action does. Built-in roles are defined by
// classes, so a new feature's actions join them with no role changes.
type Class string

const (
	ClassRead     Class = "read"     // see and open it
	ClassWrite    Class = "write"    // change its content
	ClassCreate   Class = "create"   // create children under it
	ClassDelete   Class = "delete"   // delete it
	ClassShare    Class = "share"    // grant others access to it
	ClassModerate Class = "moderate" // approve or reject shares and flagged content
	ClassExecute  Class = "execute"  // run it
	ClassAdmin    Class = "admin"    // change its settings and the grants on it
	// ClassSelf is what every signed-in user may do with no grant: their own
	// account, reading settings, forwarding their browser's logs.
	ClassSelf Class = "self"
)

// Where a permission is held: on the application, or on a tenant (and
// everything under it).
const (
	OnApp    = "app"
	OnTenant = "tenant"
)

// Action is one action of a resource type.
type Action struct {
	Name  string // "write"; the permission is "<type>.<name>"
	Title string
	Class Class
	// On is where a grant must be held for the action to apply: OnApp for
	// tenant.create, OnTenant (the default) for content.
	On string
	// Apps is held by every app principal in its own tenant with no grant
	// (forge 7m: job.create, so an app's triggers enqueue jobs that run as
	// the app, as its roles allow).
	Apps bool
	// Agents is held by every agent principal in its own tenant with no
	// grant (forge 15a: retrieval.read, so an agent can search at all;
	// what it finds stays held to its other checks).
	Agents bool
	// AsMaker is decided for an agent principal by the grants of the
	// person its run acts for (Principal.OnBehalfOf), not its own (forge
	// 15a: volume.read, so an agent never reads a Volume its maker could
	// not; a run's own Volume list narrows it further).
	AsMaker bool
	// Named is held only through a role that names it (forge 68x-1: what a
	// person does in a Nexus space), never by a built-in tenant role taking
	// its class: a tenant's Editor does not post in every space.
	Named bool
	// Seat is the application whose named users alone hold the action,
	// beside the grant it needs (forge 88j-5: making and changing
	// applications to the App Builder's). Background work and applications
	// need none, and a deployment without that application holds nothing
	// back (SetSeats).
	Seat string
}

// ResourceType is a kind of resource and its actions, contributed by the
// feature that owns it to the authz.resourceType point (RBAC.md ›
// Resources). The Role Editor builds its permission matrix from these.
type ResourceType struct {
	extensions.Descriptor // ID is the type, e.g. "volume"
	Title                 string
	Parent                string // the type it lives under: "app" or "tenant"
	// Owned types are user-owned: an action on a resource whose path names
	// the principal (".../user:<id>/...") is allowed, the implied Owner.
	Owned bool
	// Fence is a kind of path segment ("app") that grants above it reach
	// only through the roles that may cross it (forge 05c question 5): the
	// Super Administrator, the tenant's Owner and Administrator, and the
	// roles of the app the segment names. An Editor of the tenant does not
	// reach an installed app's records.
	Fence string
	// Tenant pins the type to one tenant (forge 20b-1: infrastructure to
	// the root tenant): its actions hold only on resources in that tenant,
	// and only through grants made in it, so neither a role granted in
	// another tenant nor the Super Administrator's grant on app reaches.
	Tenant uint64
	// App is the application the type belongs to (forge 394a: games to the
	// Game Builder), when it is not one of the app's own entity types: its
	// actions hold in a tenant only while the app is installed there, for
	// everyone but background work. A deployment without that application
	// holds nothing back (SetApps).
	App string
	// SeatFree begins the last segment of the paths where the type's
	// actions need no seat (Action.Seat).
	SeatFree string
	// Under is the path between the tenant and the type's resources, when
	// they live in an app ("app:nexus"); see ResourceOf.
	Under   string
	Actions []Action
}

// ResourceTypes is the authz.resourceType point.
var ResourceTypes = extensions.NewPoint[ResourceType]("authz.resourceType", "Resource types and their actions, for access control and the Role Editor")

// Permission is "<type>.<action>".
func Permission(resourceType, action string) string {
	return resourceType + "." + action
}

// actionOf finds the declared action of a permission.
func actionOf(reg *extensions.Registry, permission string) (ResourceType, Action, bool) {
	typ, name, ok := strings.Cut(permission, ".")
	if !ok {
		return ResourceType{}, Action{}, false
	}
	for _, t := range ResourceTypes.All(reg) {
		if t.ID != typ {
			continue
		}
		for _, a := range t.Actions {
			if a.Name == name {
				if a.On == "" {
					a.On = OnTenant
				}
				return t, a, true
			}
		}
	}
	return ResourceType{}, Action{}, false
}

// Contribute registers authz's own resource types: roles and grants.
func Contribute(reg *extensions.Registry) {
	ContributedRoles.Register(reg, ContributedRole{Descriptor: extensions.Descriptor{ID: "authz.support", Source: "authz", Order: int(RoleSupport)}, Role: Support()})
	ResourceTypes.Register(reg, ResourceType{
		Descriptor: extensions.Descriptor{ID: "role", Source: "authz"}, Title: "Roles", Parent: "tenant",
		Actions: []Action{
			{Name: "read", Title: "See roles", Class: ClassAdmin},
			{Name: "write", Title: "Define custom roles", Class: ClassAdmin},
		},
	})
	ResourceTypes.Register(reg, ResourceType{
		Descriptor: extensions.Descriptor{ID: "grant", Source: "authz"}, Title: "Grants", Parent: "tenant",
		Actions: []Action{
			{Name: "read", Title: "See who has access", Class: ClassAdmin},
			{Name: "write", Title: "Grant and revoke access", Class: ClassAdmin},
		},
	})
	ResourceTypes.Register(reg, ResourceType{
		Descriptor: extensions.Descriptor{ID: "secret", Source: "authz"}, Title: "Server secrets", Parent: "app",
		Actions: []Action{
			{Name: "list", Title: "List secrets (never their values)", Class: ClassAdmin, On: OnApp},
			{Name: "write", Title: "Write secrets", Class: ClassAdmin, On: OnApp},
		},
	})
	ResourceTypes.Register(reg, ResourceType{
		Descriptor: extensions.Descriptor{ID: "extensions", Source: "authz"}, Title: "Extensions", Parent: "app",
		Actions: []Action{{Name: "read", Title: "List extension points", Class: ClassSelf, On: OnApp}},
	})
	ResourceTypes.Register(reg, ResourceType{
		Descriptor: extensions.Descriptor{ID: "services", Source: "authz"}, Title: "Services", Parent: "app",
		Actions: []Action{{Name: "read", Title: "See the processes and the services each runs", Class: ClassAdmin, On: OnApp}},
	})
}
