package authz

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
)

// Held is one grant of a principal, with its role's permissions.
type Held struct {
	Grant       RoleGrant
	Role        Role
	Permissions []string // "*" expanded to every declared permission
	// Record is set on a grant on one record that reaches the checked
	// resource through row rules (forge 07j), RecordEntity its type.
	Record       string `json:"-"`
	RecordEntity string `json:"-"`
}

// Effective is what a principal may do, for the browser to hide or disable
// what it may not (useCan): their grants with their roles' permissions,
// the self actions and the user-owned types. The server check stays
// authoritative.
type Effective struct {
	All         bool // a service principal, which may do anything
	Grants      []Held
	Self        []string          // permissions every signed-in user has
	OwnedTypes  []string          // resource types the principal owns under "user:<id>"
	Fences      map[string]string // resource type → the kind of segment it is fenced by (ResourceType.Fence)
	Permissions []string          // every declared permission, for expanding "*"
	Closed      []string          // the paths a grant on "app" does not reach, for who has one (forge 79a-2)
}

// EffectiveFor is p's effective permissions.
func (pol *Policy) EffectiveFor(p features.Principal) (Effective, error) {
	var e Effective
	for _, t := range ResourceTypes.All(pol.registry) {
		if t.Owned {
			e.OwnedTypes = append(e.OwnedTypes, t.ID)
		}
		if t.Fence != "" {
			if e.Fences == nil {
				e.Fences = map[string]string{}
			}
			e.Fences[t.ID] = t.Fence
		}
		for _, a := range t.Actions {
			perm := Permission(t.ID, a.Name)
			e.Permissions = append(e.Permissions, perm)
			if a.Class == ClassSelf {
				e.Self = append(e.Self, perm)
			}
		}
	}
	switch p.Kind {
	case features.PrincipalService:
		e.All = true
		return e, nil
	case features.PrincipalAnonymous:
		return Effective{}, nil
	}
	missing := pol.missingTypes(p.TenantID)
	e.Permissions, e.Self = without(e.Permissions, missing), without(e.Self, missing)
	lacking := pol.lacking(p)
	e.Permissions, e.Self = lessSeats(e.Permissions, lacking), lessSeats(e.Self, lacking)
	roles, err := pol.Roles()
	if err != nil {
		return e, err
	}
	grants, err := pol.grantsFor(p, roles)
	if err != nil {
		return e, err
	}
	if e.Closed, err = pol.closedTo(context.Background(), grants); err != nil {
		return e, err
	}
	for _, g := range grants {
		role, ok := roles[g.RoleID]
		if !ok {
			continue
		}
		perms := lessSeats(without(role.Permissions, missing), lacking)
		if role.Holds("*") {
			perms = e.Permissions
		}
		e.Grants = append(e.Grants, Held{Grant: g, Role: role, Permissions: perms})
	}
	e.Grants = append(e.Grants, pol.freed(p, lacking, e.Grants)...)
	return e, nil
}

// MayGrant decides whether p may grant role on resource: p needs
// grant.write there and must hold every permission of the role there, so
// no one gives away more than they have.
func (pol *Policy) MayGrant(ctx context.Context, p features.Principal, role Role, resource string) Decision {
	// An app grants its own roles on its own resources (forge 07o: Mail
	// keeps an account's members' grants in step with its members), as
	// its blueprints decide after a command its roles allowed
	if p.Kind == features.PrincipalApp {
		path := Split(resource)
		if p.App != "" && role.App == p.App && role.TenantID == p.TenantID && len(path) >= 2 &&
			path[0] == Resource("tenant", p.TenantID) && path[1] == "app:"+p.App {
			return Decision{Allowed: true, Reason: "an app grants its own roles on its own records"}
		}
		return Decision{Reason: "an app grants only its own roles, on its own records"}
	}
	if role.SuperOnly {
		// forge 68e-1: only a Super Administrator gives it, never a holder
		if ids, err := pol.SuperAdmins(nil); err != nil || p.Kind != features.PrincipalUser || !slices.Contains(ids, p.UserID) {
			return Decision{Reason: role.Name + " is granted only by a Super Administrator"}
		}
	}
	if d := pol.Explain(ctx, p, "grant.write", resource); !d.Allowed {
		return d
	}
	return pol.holdsAll(ctx, p, role, resource)
}

// MayGrantAgent decides whether p may grant (or revoke) role on resource
// for agent (forge 099-022): a person passes an app role they hold
// themselves on to an agent they made (its record's _createdBy) without
// grant.write, as an app grants its own roles, so a Marketer's published
// workflow runs with the publisher's own roles and no more. Anything else
// is MayGrant.
func (pol *Policy) MayGrantAgent(ctx context.Context, p features.Principal, role Role, resource string, agent uint64) Decision {
	d := pol.MayGrant(ctx, p, role, resource)
	if d.Allowed || agent == 0 || p.Kind != features.PrincipalUser || role.App == "" || role.SuperOnly ||
		role.TenantID != p.TenantID || TenantOf(resource) != p.TenantID {
		return d
	}
	a, found, err := FindAgent(ctx, p.TenantID, agent)
	if err != nil || !found || a.CreatedBy != p.UserID {
		return d
	}
	if own := pol.holdsAll(ctx, p, role, resource); !own.Allowed {
		return own
	}
	return Decision{Allowed: true, Reason: "you pass a role you hold on to an agent you made"}
}

// holdsAll decides whether p holds every permission of role on resource.
func (pol *Policy) holdsAll(ctx context.Context, p features.Principal, role Role, resource string) Decision {
	perms := role.Permissions
	if role.Holds("*") {
		perms = nil
		for _, t := range ResourceTypes.All(pol.registry) {
			for _, a := range t.Actions {
				perms = append(perms, Permission(t.ID, a.Name))
			}
		}
	}
	for _, perm := range perms {
		on := resource
		// An app role's permission is held on its scope in the tenant
		if scope, plain, ok := ScopedPermission(perm); ok {
			if path := Split(resource); len(path) > 0 {
				on = path[0] + "/" + strings.Join(scope, "/")
			}
			perm = plain
		}
		typ, act, ok := actionOf(pol.registry, perm)
		if !ok || act.Class == ClassSelf {
			continue
		}
		// A type pinned to one tenant (the root tenant's infrastructure) is
		// held nowhere else, so the role gives nothing of it here; without
		// this nobody could grant Editor or Owner in any other tenant
		if t := TenantOf(resource); typ.Tenant != 0 && t != 0 && t != typ.Tenant {
			continue
		}
		// What a person does in one resource (a Nexus space) no tenant role
		// takes by class, so whoever defines the tenant's roles may give it
		// without holding it (forge 68x-1); else nobody could
		if act.Named {
			if path := Split(resource); len(path) > 0 && pol.Explain(ctx, p, "role.write", path[0]).Allowed {
				continue
			}
		}
		// An app the tenant does not have stops nobody from granting a role
		// that has its permissions, nor lets them give what they lack
		if d := pol.decide(ctx, p, perm, on, false, true); !d.Allowed {
			return Decision{Reason: fmt.Sprintf("you do not hold %s on %s yourself", perm, resource)}
		}
	}
	return Decision{Allowed: true, Reason: "you hold every permission of the role"}
}
