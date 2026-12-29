// Package spaceaccess is who may do what in a Nexus space (forge 68x-1,
// documentation/Nexus.md › Changed in forge 68x-1). Each thing a person
// does in a space is an action of the resource type space, checked at
// tenant:<t>/app:nexus/space:<id>; viewer, writer, moderator and owner are
// built-in roles holding them, and a tenant's custom roles may hold them
// too. What a person holds follows from their membership and the space's
// audiences at each request; nothing is copied into grants.
package spaceaccess

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Type is the resource type's id, and Under where spaces live in a tenant.
const (
	Type  = "space"
	Under = "app:nexus"
)

// The built-in space roles' reserved ids.
const (
	RoleViewer    uint64 = 130
	RoleWriter    uint64 = 131
	RoleModerator uint64 = 132
	RoleOwner     uint64 = 133
)

// The names a membership, an invite or an audience gives a role by. A
// tenant's custom role is role:<id>.
const (
	Viewer    = "viewer"
	Writer    = "writer"
	Moderator = "moderator"
	Owner     = "owner"
	custom    = "role:"
)

// permission is one thing a person does in a space.
type permission struct {
	name, title string
	class       authz.Class
	from        string // the least built-in role that holds it
	manages     bool   // it manages the space or its people
	members     bool   // never a guest's, whatever their role (authz.IsOutsider)
}

var permissions = []permission{
	{name: "react", title: "React and vote", class: authz.ClassWrite, from: Viewer},
	{name: "reply", title: "Reply in threads", class: authz.ClassWrite, from: Viewer},
	{name: "directMessage", title: "Start direct messages with others in the space, where the space allows them", class: authz.ClassWrite, from: Viewer},
	{name: "openFiles", title: "Open files attached to messages", class: authz.ClassRead, from: Viewer},
	{name: "post", title: "Post messages, posts and topics", class: authz.ClassWrite, from: Writer},
	{name: "attach", title: "Attach files", class: authz.ClassWrite, from: Writer},
	{name: "pin", title: "Pin messages", class: authz.ClassWrite, from: Moderator},
	{name: "announce", title: "Post in channels only moderators post in", class: authz.ClassWrite, from: Moderator, manages: true},
	{name: "moderatorChannels", title: "Be in the channels for moderators only", class: authz.ClassRead, from: Moderator, manages: true},
	{name: "invite", title: "Invite people", class: authz.ClassShare, from: Moderator, manages: true},
	{name: "approve", title: "Let in people waiting to join", class: authz.ClassShare, from: Moderator, manages: true},
	{name: "manageMembers", title: "Add and remove people and change their role", class: authz.ClassAdmin, from: Moderator, manages: true},
	{name: "block", title: "Block email addresses", class: authz.ClassModerate, from: Moderator, manages: true},
	{name: "makeChannels", title: "Make channels", class: authz.ClassCreate, from: Moderator, manages: true},
	{name: "editDocument", title: "Edit the space's and its channels' documents", class: authz.ClassWrite, from: Moderator, manages: true},
	{name: "manageBoards", title: "Make and change forum boards", class: authz.ClassModerate, from: Moderator, manages: true},
	{name: "manageTopics", title: "Pin, lock, move, merge and split forum topics", class: authz.ClassModerate, from: Moderator, manages: true},
	{name: "removePosts", title: "Remove others' posts", class: authz.ClassModerate, from: Moderator, manages: true},
	{name: "readDrafts", title: "Read others' draft posts", class: authz.ClassRead, from: Moderator, manages: true},
	{name: "resolveReports", title: "See and answer reports", class: authz.ClassModerate, from: Moderator, manages: true},
	{name: "manageFeedback", title: "Turn posts into tasks", class: authz.ClassModerate, from: Moderator, manages: true},
	{name: "manageLessons", title: "Write and publish lessons", class: authz.ClassWrite, from: Moderator, manages: true},
	{name: "manageChangelog", title: "Set a changelog and publish its drafts", class: authz.ClassWrite, from: Moderator, manages: true},
	{name: "manageBadges", title: "Make, give and take badges", class: authz.ClassModerate, from: Moderator, manages: true},
	{name: "manageDirectMessages", title: "Set who may start direct messages", class: authz.ClassAdmin, from: Moderator, manages: true},
	{name: "manageAuthors", title: "Set how authors share books in the space", class: authz.ClassAdmin, from: Moderator, manages: true},
	{name: "manageChannels", title: "Rename, order and archive channels and change their style", class: authz.ClassAdmin, from: Owner, manages: true, members: true},
	{name: "manageRoles", title: "Give roles that manage the space, and change what roles may do in it", class: authz.ClassAdmin, from: Owner, manages: true, members: true},
	{name: "manageAudiences", title: "Set which of the tenant's roles are in the space", class: authz.ClassAdmin, from: Owner, manages: true, members: true},
	{name: "manageLibrary", title: "Attach Libraries", class: authz.ClassAdmin, from: Owner, manages: true, members: true},
}

// ranks orders the built-in roles, each holding what those before it do.
var ranks = map[string]int{Viewer: 1, Writer: 2, "member": 2, Moderator: 3, Owner: 4}

var builtins = map[string]struct {
	id          uint64
	name, about string
}{
	Viewer:    {RoleViewer, "Space viewer", "Reads a space, reacts and replies in threads"},
	Writer:    {RoleWriter, "Space writer", "Also posts and attaches files"},
	Moderator: {RoleModerator, "Space moderator", "Also invites and manages people, makes channels and moderates"},
	Owner:     {RoleOwner, "Space owner", "Also makes owners, gives roles that manage the space, renames, orders and archives channels, sets its audiences and attaches Libraries"},
}

// ResourceType is the space resource type.
func ResourceType() authz.ResourceType {
	t := authz.ResourceType{Descriptor: extensions.Descriptor{ID: Type, Source: "nexus", Order: 96}, Title: "Nexus spaces", Parent: "tenant", Under: Under}
	for _, p := range permissions {
		t.Actions = append(t.Actions, authz.Action{Name: p.name, Title: p.title, Class: p.class, Named: true})
	}
	return t
}

// Builtin is one of the four built-in roles by its name; the owner's
// member from before forge 68a is a writer.
func Builtin(name string) (authz.Role, bool) {
	if name == "member" {
		name = Writer
	}
	b, ok := builtins[name]
	if !ok {
		return authz.Role{}, false
	}
	r := authz.Role{ID: b.id, Name: b.name, Description: b.about, Scope: authz.OnTenant, BuiltIn: true, Permissions: []string{}}
	for _, p := range permissions {
		if ranks[p.from] <= ranks[name] {
			r.Permissions = append(r.Permissions, authz.Permission(Type, p.name))
		}
	}
	return r, true
}

// ContributeAccess declares the resource type and the built-in roles.
func ContributeAccess(reg *extensions.Registry) {
	authz.ResourceTypes.Register(reg, ResourceType())
	for _, name := range []string{Viewer, Writer, Moderator, Owner} {
		r, _ := Builtin(name)
		authz.ContributedRoles.Register(reg, authz.ContributedRole{Descriptor: extensions.Descriptor{ID: "nexus.space." + name, Source: "nexus", Order: int(r.ID)}, Role: r})
	}
}

// Record is a space or a membership as a graph or the records hold it.
type Record = map[string]any

// Held is what one person holds in one space.
type Held struct {
	// Name is the highest built-in role held, or role:<id> when only a
	// custom one is; empty for none.
	Name string
	// Via is audience when an audience gives more than their own
	// membership does.
	Via   string
	Roles []authz.Role
}

// Find works out the roles p holds in a space, from the space's record and
// p's membership of it (nil for none): the first owner's, the membership's
// (several may be the owner's, forge 68x-3) unless
// it waits for approval, and every audience's that holds p. A role is given
// as it stands in this space, with what its owner turned on and off.
func Find(ctx context.Context, p features.Principal, space, member Record) Held {
	if p.Kind != features.PrincipalUser || (space == nil && member == nil) {
		return Held{}
	}
	var own, aud []string
	if id := text(space["owner"]); id != "" && id == strconv.FormatUint(p.UserID, 10) {
		own = append(own, Owner)
	}
	if role := MemberRole(member); role != "" && text(member["via"]) != "audience" {
		own = append(own, role)
	}
	if list, _ := space["audiences"].([]any); len(list) > 0 {
		for _, a := range list {
			m, _ := a.(map[string]any)
			who, role := text(m["who"]), text(m["role"])
			if role == Owner {
				role = Moderator // an audience never makes an owner
			}
			if who == "members" && authz.IsMember(p) || strings.HasPrefix(who, custom) && authz.HoldsRole(ctx, p, who) {
				aud = append(aud, role)
			}
		}
	}
	h := Held{Name: highest(append(slices.Clone(own), aud...))}
	if h.Name != "" && highest(own) != h.Name {
		h.Via = "audience"
	}
	seen := map[string]bool{}
	for _, name := range append(own, aud...) {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		if r, ok := RoleIn(p.TenantID, space, name); ok {
			h.Roles = append(h.Roles, r)
		}
	}
	if authz.IsOutsider(p) {
		for i := range h.Roles {
			h.Roles[i].Permissions = slices.DeleteFunc(slices.Clone(h.Roles[i].Permissions), membersOnly)
		}
	}
	return h
}

// MemberRole is the role a membership gives: a built-in's name, or
// role:<id>; empty for no membership and one waiting for approval.
func MemberRole(member Record) string {
	if member == nil || text(member["status"]) == "requested" {
		return ""
	}
	if id := text(member["customRole"]); id != "" {
		return custom + id
	}
	switch role := text(member["role"]); role {
	case "", "member":
		return Writer
	default:
		return role
	}
}

// Title is how a role is named to people: Moderator, or a custom role's
// name.
func Title(tenant uint64, name string) string {
	if name == "member" {
		name = Writer
	}
	if _, ok := builtins[name]; ok {
		return strings.ToUpper(name[:1]) + name[1:]
	}
	if r, ok := customRole(tenant, name); ok {
		return r.Name
	}
	return ""
}

// RoleIn is a role as it stands in a space: its permissions, with what the
// space's owner turned on or off for it there (nexusSpace.rolePermissions,
// {<role>: {<permission>: bool}}). The owner's own role is never changed.
// A custom role gives only space permissions here.
func RoleIn(tenant uint64, space Record, name string) (authz.Role, bool) {
	if name == "member" {
		name = Writer
	}
	r, ok := Builtin(name)
	if !ok {
		if r, ok = customRole(tenant, name); !ok {
			return authz.Role{}, false
		}
	}
	perms := slices.DeleteFunc(slices.Clone(r.Permissions), func(p string) bool { return !strings.HasPrefix(p, Type+".") })
	if name != Owner {
		all, _ := space["rolePermissions"].(map[string]any)
		changes, _ := all[name].(map[string]any)
		for _, p := range permissions {
			perm := authz.Permission(Type, p.name)
			switch on, set := changes[p.name].(bool); {
			case set && on && !slices.Contains(perms, perm):
				perms = append(perms, perm)
			case set && !on:
				perms = slices.DeleteFunc(perms, func(q string) bool { return q == perm })
			}
		}
	}
	r.Permissions = perms
	return r, true
}

// customRole is a tenant's custom role that holds a space permission.
func customRole(tenant uint64, name string) (authz.Role, bool) {
	id, err := strconv.ParseUint(strings.TrimPrefix(name, custom), 10, 64)
	pol := authz.Installed()
	if err != nil || !strings.HasPrefix(name, custom) || pol == nil {
		return authz.Role{}, false
	}
	roles, err := pol.Roles()
	if err != nil {
		return authz.Role{}, false
	}
	r, ok := roles[id]
	return r, ok && IsSpaceRole(r, tenant)
}

// IsSpaceRole tells whether a role is one of the tenant's custom roles
// that may be given in a space: it holds a space permission.
func IsSpaceRole(r authz.Role, tenant uint64) bool {
	return !r.BuiltIn && r.App == "" && r.TenantID == tenant && slices.ContainsFunc(r.Permissions, func(p string) bool { return strings.HasPrefix(p, Type+".") })
}

// Assignable are the roles that may be given to a person in a space: the
// built-in ones but the owner's, and the tenant's custom roles that hold a
// space permission.
func Assignable(tenant uint64) []string {
	out := []string{Viewer, Writer, Moderator}
	pol := authz.Installed()
	if pol == nil {
		return out
	}
	roles, err := pol.Roles()
	if err != nil {
		return out
	}
	var ids []uint64
	for id, r := range roles {
		if IsSpaceRole(r, tenant) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		out = append(out, custom+strconv.FormatUint(id, 10))
	}
	return out
}

// Can is what p may do in a space by name, through roles found there and
// p's grants (a Space moderator granted on the whole tenant).
func Can(ctx context.Context, p features.Principal, id string, h Held) map[string]bool {
	t := ResourceType()
	return authz.HeldWith(ctx, p, t, authz.ResourceOf(p, t, id), h.Roles)
}

// Manages tells whether a set of permissions manages the space or people
// in it: such a role is given only by who holds manageRoles.
func Manages(can map[string]bool) bool {
	return slices.ContainsFunc(permissions, func(p permission) bool { return p.manages && can[p.name] })
}

// Permissions are a role's space permissions by name.
func Permissions(r authz.Role) map[string]bool {
	out := map[string]bool{}
	for _, p := range permissions {
		if r.Holds(authz.Permission(Type, p.name)) {
			out[p.name] = true
		}
	}
	return out
}

// Derive answers which roles a person holds in a space, reading the space
// and their membership as the tenant's Nexus service (authz.DeriveRoles).
func Derive(deps func() data.Deps) authz.Deriver {
	return func(ctx context.Context, p features.Principal, resource []string) []authz.Role {
		if p.Kind != features.PrincipalUser || len(resource) != 2 || resource[0] != Under {
			return nil
		}
		return Read(ctx, deps(), p, strings.TrimPrefix(resource[1], Type+":")).Roles
	}
}

// Read is Find over the records as they are now; an archived space gives
// what it gave, since its commands refuse for themselves.
func Read(ctx context.Context, d data.Deps, p features.Principal, id string) Held {
	if d.Projections == nil || id == "" {
		return Held{}
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(p.TenantID, "nexus")}
	d = d.For(args)
	get := func(entity, id string) Record {
		r, _, err := data.Get(args, d, entity, id)
		if err != nil || r == nil {
			return nil
		}
		out := make(Record, len(r))
		for k, raw := range r {
			var v any
			if json.Unmarshal(raw, &v) == nil {
				out[k] = v
			}
		}
		return out
	}
	space := get("nexusSpace", id)
	if space == nil {
		return Held{}
	}
	return Find(ctx, p, space, get("nexusSpaceMember", id+"-"+strconv.FormatUint(p.UserID, 10)))
}

func highest(names []string) string {
	best := ""
	for _, n := range names {
		if n == "member" {
			n = Writer
		}
		if n != "" && (best == "" || ranks[n] > ranks[best]) {
			best = n
		}
	}
	return best
}

func membersOnly(perm string) bool {
	return slices.ContainsFunc(permissions, func(p permission) bool { return p.members && authz.Permission(Type, p.name) == perm })
}

// text reads an id or a word: a relation's value, a number or a string.
func text(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case uint64:
		return strconv.FormatUint(x, 10)
	case map[string]any:
		return text(x["id"])
	}
	return ""
}
