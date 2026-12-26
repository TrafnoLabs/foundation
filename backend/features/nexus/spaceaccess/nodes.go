package spaceaccess

import (
	"context"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// The nodes' ids.
const (
	// PermissionsID is Space permissions.
	PermissionsID = "nexus.spacePermissions"
	// MayID is May in space.
	MayID = "nexus.maySpace"
	// WhoID is Who may in space.
	WhoID = "nexus.whoMay"
	// RolesID is Space roles.
	RolesID = "nexus.spaceRoles"
	// OwnersID is Space owners.
	OwnersID = "nexus.spaceOwners"
)

var kinds = []string{livenodes.KindCommand, livenodes.KindQuery, livenodes.KindAction, livenodes.KindTrigger, uinodes.KindHandler, cognition.KindFunction}

const permissionConfig = `{"type":"object","properties":{"permission":{"type":"string","title":"Permission","description":"A permission of the space type by name, e.g. invite"}},"required":["permission"]}`

// person is who a node asks about: the run's principal, or for the app's
// own graphs and the service another person of the tenant, whom a trigger
// acts for.
func person(x *cognition.Exec, in cognition.Values) features.Principal {
	p := x.Principal
	user, _ := cognition.Get[string](in, "user")
	if user = strings.TrimSpace(user); user == "" || p.Kind != features.PrincipalApp && p.Kind != features.PrincipalService {
		return p
	}
	id, err := strconv.ParseUint(user, 10, 64)
	if err != nil {
		return features.AnonymousPrincipal()
	}
	return authz.MarkGuest(x.Context(), features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: p.TenantID})
}

// mine is what p holds in a space as a graph reads it.
func mine(ctx context.Context, p features.Principal, space, member Record) any {
	id := text(space["_id"])
	if id == "" {
		return nil
	}
	h := Find(ctx, p, space, member)
	can := Can(ctx, p, id, h)
	held, some := map[string]any{}, false
	for name, ok := range can {
		held[name] = ok
		some = some || ok
	}
	if len(h.Roles) == 0 && !some {
		return nil
	}
	via := h.Via
	if via == "" && member != nil {
		via = text(member["via"])
	}
	may, managing := gives(p.TenantID, space, can)
	return map[string]any{
		"_id": member["_id"], "_seq": member["_seq"], "user": member["user"], "space": id,
		"role": h.Name, "roleName": Title(p.TenantID, h.Name), "via": via, "joined": member != nil,
		"can": held, "manages": Manages(can), "gives": may, "managing": managing,
	}
}

// gives tells, for each role that may be given in the space, the owner's
// too (forge 68x-3), whether who holds can may give it or take it away:
// they hold everything it does, and manageRoles when it manages the space;
// and which of the others manage it.
func gives(tenant uint64, space Record, can map[string]bool) (map[string]any, []any) {
	out, managing := map[string]any{}, []any{}
	owner, _ := Builtin(Owner)
	all := true
	for p := range Permissions(owner) {
		all = all && can[p]
	}
	out[Owner] = all
	for _, name := range Assignable(tenant) {
		r, ok := RoleIn(tenant, space, name)
		if !ok {
			continue
		}
		perms := Permissions(r)
		may := true
		if Manages(perms) {
			may = can["manageRoles"]
			managing = append(managing, name)
		}
		for p := range perms {
			may = may && can[p]
		}
		out[name] = may
	}
	return out, managing
}

// Contribute declares the space permissions and roles, answers who holds
// them from the records, and registers the nodes the Nexus app's graphs
// decide with. badges.Contribute calls it, so whatever runs the Nexus app
// has them.
func Contribute(reg *extensions.Registry, deps func() data.Deps) {
	ContributeAccess(reg)
	authz.DeriveRoles(Type, Derive(deps))
	contributeRoles(reg)
	contributeOwners(reg, deps)
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PermissionsID, Source: "nexus", Order: 994}, Title: "Space permissions", Category: "Access",
		Description: "What the run's principal may do in a Nexus space (forge 68x-1), from the space's record and their membership of it as the graph has read them: mine.can.<permission> for every permission of the space type (post, invite, removePosts, …), through their own role, the space's audiences and their grants. mine.gives.<role> tells which roles they may give or take away: ones whose every permission they hold, one that manages the space only with manageRoles, and owner only when they hold everything an owner does (forge 68x-3); commands that may not make an owner refuse it for themselves. A command decides by mine.can, never by the role's name. mine is empty for someone who holds nothing there.",
		Example:     "Space permissions of the space and the sender's membership, then refuse unless mine.can.invite",
		Tags:        []string{"rbac", "permission", "space", "nexus", "role"},
		Kinds:       kinds,
		Sample:      cognition.Values{"mine": map[string]any{"space": "general", "role": Writer, "via": "", "joined": true, "can": map[string]any{"post": true, "invite": false}, "manages": false, "gives": map[string]any{Writer: false}}, "all": map[string]any{}},
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "space", Name: "Space", Type: "json", Optional: true, Description: "The space's record (nexusSpace); nothing is held when empty"},
			{ID: "member", Name: "Member", Type: "json", Optional: true, Description: "The principal's membership of it (nexusSpaceMember), when they have one"},
			{ID: "spaces", Name: "Spaces", Type: "json", Optional: true, Description: "Several spaces' records, for All"},
			{ID: "members", Name: "Members", Type: "json", Optional: true, Description: "The principal's memberships of any of them"},
			{ID: "user", Name: "User", Type: "string", Optional: true, Description: "Another person's user id, for the app's own triggers and jobs; the run's principal when empty"},
		}, Out: []cognition.Pin{
			cognition.DataPin("mine", "Mine", "json", "{space, user, role, via, joined, roleName, can: {<permission>: bool}, manages, managing: [<role>], gives: {<role>: bool}}, or empty; manages tells whether they manage the space or its people in any way, and managing lists the roles that do"),
			cognition.DataPin("all", "All", "json", "The same for each of Spaces, by its id; one they hold nothing in is left out"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			p := person(x, in)
			all, mem := map[string]any{}, map[string]Record{}
			for _, v := range list(in["members"]) {
				m := record(v)
				if text(m["user"]) == strconv.FormatUint(p.UserID, 10) {
					mem[text(m["space"])] = m
				}
			}
			for _, v := range list(in["spaces"]) {
				sp := record(v)
				if held := mine(x.Context(), p, sp, mem[text(sp["_id"])]); held != nil {
					all[text(sp["_id"])] = held
				}
			}
			return cognition.Values{"mine": mine(x.Context(), p, record(in["space"]), record(in["member"])), "all": all}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: MayID, Source: "nexus", Order: 995}, Title: "May in space", Category: "Access",
		Description: "Whether the run's principal holds one permission in a Nexus space named by its id (forge 68x-1), or in which of several, as the access check on the space decides it now: for a graph that has not read the membership itself, such as one about a lesson or a badge.",
		Example:     "May in space manageLessons of the channel's space, else refuse",
		Examples:    cognition.ConfigExample(MayID, `{"permission":"manageLessons"}`),
		Tags:        []string{"rbac", "permission", "space", "nexus"},
		Kinds:       kinds,
		Config:      []byte(permissionConfig),
		Sample:      cognition.Values{"may": true, "spaces": []any{"general"}},
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "space", Name: "Space", Type: "string", Optional: true, Description: "The space's id"},
			{ID: "spaces", Name: "Spaces", Type: "json", Optional: true, Description: "Several spaces: their ids, or objects with a space"},
		}, Out: []cognition.Pin{
			cognition.DataPin("may", "May", "bool", "Whether they hold it in Space"),
			cognition.DataPin("spaces", "Spaces", "json", "The ids among Spaces where they hold it"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			perm, err := configured(x)
			if err != nil {
				return nil, "", err
			}
			space, _ := cognition.Get[string](in, "space")
			held := []any{}
			for _, v := range list(in["spaces"]) {
				id := text(v)
				if m, ok := v.(map[string]any); ok {
					id = text(m["space"])
				}
				if id != "" && authz.May(x.Context(), x.Principal, perm, id) {
					held = append(held, id)
				}
			}
			return cognition.Values{"may": authz.May(x.Context(), x.Principal, perm, strings.TrimSpace(space)), "spaces": held}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: WhoID, Source: "nexus", Order: 996}, Title: "Who may in space", Category: "Access",
		Description: "Who among a Nexus space's own members holds one permission there (forge 68x-1), its owner included, to tell them of something they may act on, such as a report. People there only through an audience are not named.",
		Example:     "Who may in space resolveReports, then Notify them",
		Examples:    cognition.ConfigExample(WhoID, `{"permission":"resolveReports"}`),
		Tags:        []string{"rbac", "permission", "space", "nexus", "notify"},
		Kinds:       kinds,
		Config:      []byte(permissionConfig),
		Sample:      cognition.Values{"users": []any{"7"}},
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "space", Name: "Space", Type: "json", Optional: true, Description: "The space's record"},
			{ID: "members", Name: "Members", Type: "json", Optional: true, Description: "The space's memberships (nexusSpaceMember records)"},
		}, Out: []cognition.Pin{
			cognition.DataPin("users", "Users", "json", "Their user ids, each once"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			perm, err := configured(x)
			if err != nil {
				return nil, "", err
			}
			space := record(in["space"])
			users, seen := []any{}, map[string]bool{}
			add := func(user string) {
				if user != "" && !seen[user] {
					seen[user] = true
					users = append(users, user)
				}
			}
			if space != nil {
				add(text(space["owner"]))
			}
			for _, v := range list(in["members"]) {
				m := record(v)
				if text(m["via"]) == "audience" {
					continue
				}
				if r, ok := RoleIn(x.Principal.TenantID, space, MemberRole(m)); ok && r.Holds(perm) {
					add(text(m["user"]))
				}
			}
			return cognition.Values{"users": users}, "", nil
		},
	})
}

func contributeRoles(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: RolesID, Source: "nexus", Order: 997}, Title: "Space roles", Category: "Access",
		Description: "The roles that may be given in a Nexus space (forge 68x-2), the built-in ones and the tenant's custom roles that hold space permissions, each with what it may do there after the space's own changes, and every space permission with its title: what the Access tab's table shows, and what space.setPermissions decides against.",
		Example:     "Space roles of the space, then a table with a column for each role",
		Tags:        []string{"rbac", "permission", "role", "space", "nexus"},
		Kinds:       kinds,
		Sample:      cognition.Values{"roles": []any{map[string]any{"id": Writer, "name": "Writer", "custom": false, "can": map[string]any{"post": true}, "base": map[string]any{"post": true}}}, "permissions": []any{map[string]any{"id": "post", "title": "Post messages, posts and topics", "manages": false}}},
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "space", Name: "Space", Type: "json", Optional: true, Description: "The space's record; the roles as the tenant has them when empty"},
		}, Out: []cognition.Pin{
			cognition.DataPin("roles", "Roles", "json", "[{id, name, custom, can: {<permission>: bool} here, base: {<permission>: bool} before the space's changes}], the owner's left out since it never changes"),
			cognition.DataPin("permissions", "Permissions", "json", "[{id, title, manages}], every permission in order"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			space, tenant := record(in["space"]), x.Principal.TenantID
			roles, perms := []any{}, []any{}
			full := func(r authz.Role) map[string]any {
				held, out := Permissions(r), map[string]any{}
				for _, p := range permissions {
					out[p.name] = held[p.name]
				}
				return out
			}
			for _, name := range Assignable(tenant) {
				here, ok := RoleIn(tenant, space, name)
				base, ok2 := RoleIn(tenant, nil, name)
				if ok && ok2 {
					roles = append(roles, map[string]any{"id": name, "name": Title(tenant, name), "custom": strings.HasPrefix(name, custom), "can": full(here), "base": full(base)})
				}
			}
			for _, p := range permissions {
				perms = append(perms, map[string]any{"id": p.name, "title": p.title, "manages": p.manages})
			}
			return cognition.Values{"roles": roles, "permissions": perms}, "", nil
		},
	})
}

// configured is the node's permission, <type>.<name>.
func configured(x *cognition.Exec) (string, error) {
	var c struct{ Permission string }
	if err := x.Config(&c); err != nil {
		return "", err
	}
	return authz.Permission(Type, strings.TrimSpace(c.Permission)), nil
}

func record(v any) Record {
	m, _ := v.(map[string]any)
	return m
}

func list(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	}
	return nil
}
