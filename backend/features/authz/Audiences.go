package authz

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"gorm.io/gorm"
)

// TenantRoles gives the ids, as text, of the roles a person holds on their
// tenant itself (forge 68a-2): built-in, custom and contributed tenant
// roles granted on tenant:<id>, so an app can give something to everyone
// holding a role (a Nexus space moderated by everyone with Support) and
// check it at each request. The groups they are in and their role in each
// are among them (forge 88e): a group's id stands for everyone in it, its
// role's id for those who hold that role in it. A guest holds none for this purpose, and so
// does anyone who is not a user.
func TenantRoles(ctx context.Context, p features.Principal) []string {
	pol := installed.Load()
	if pol == nil || p.Kind != features.PrincipalUser || p.Guest || p.UserID == 0 {
		return nil
	}
	grants, err := pol.grantsHere(ctx, p)
	if err != nil {
		return nil
	}
	tenant := Resource("tenant", p.TenantID)
	var out []string
	for _, g := range grants {
		path := Split(g.Resource)
		if len(path) == 1 && path[0] == tenant {
			out = append(out, strconv.FormatUint(g.RoleID, 10))
		}
	}
	groups, _ := pol.groupsOf(p.UserID)
	for _, g := range groups {
		if g.Resource == tenant {
			out = append(out, strconv.FormatUint(g.GroupID, 10), strconv.FormatUint(g.GroupRoleID, 10))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// HoldsRole tells whether p holds the tenant role with this id on their
// tenant (forge 68a-2); the id may carry a "role:" prefix, as a Nexus
// audience names it.
func HoldsRole(ctx context.Context, p features.Principal, role string) bool {
	role = strings.TrimPrefix(strings.TrimSpace(role), "role:")
	return role != "" && slices.Contains(TenantRoles(ctx, p), role)
}

// IsMember tells whether p is a person who is a member of their tenant,
// not a guest (forge 68a-2) nor someone helping it (forge 77b-4): an audience of "members" holds them. In the
// global tenant, which has no members (forge 68e-1), it is every Axiom
// member: a person who is a member of some tenant, as SetMembersAnywhere
// answers, so a global space's members audience is every Axiom member.
func IsMember(p features.Principal) bool {
	if p.Kind != features.PrincipalUser || p.UserID == 0 {
		return false
	}
	if p.TenantID == features.GlobalTenantID {
		f := anywhere.Load()
		return f != nil && (*f)(context.Background(), p.UserID)
	}
	return !p.Guest && !Helping(p)
}

// MemberAnywhere tells whether a user is a member (not a guest) of any
// tenant.
type MemberAnywhere func(ctx context.Context, user uint64) bool

var anywhere atomic.Pointer[MemberAnywhere]

// SetMembersAnywhere sets who answers whether a user is a member of some
// tenant (identity, wired by serve; forge 68e-1); nil forgets it, and
// nobody is then a member in the global tenant.
func SetMembersAnywhere(f MemberAnywhere) {
	if f == nil {
		anywhere.Store(nil)
		return
	}
	anywhere.Store(&f)
}

// RoleChoice is a tenant role an audience may name (forge 68f-1), with how
// many people hold it on the tenant.
type RoleChoice struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	People int    `json:"people"`
	// Group tells that it is a group or one of a group's roles (forge 88e)
	Group bool `json:"group,omitempty"`
}

// TenantRoleChoices lists the tenant roles an audience of the tenant may
// name (forge 68f-1, a space's Access tab): the built-in tenant roles, the
// contributed ones and the tenant's custom roles, never an app's roles or a
// role pinned to another tenant or giving nothing in this one (the root
// tenant's infrastructure roles), each with the people holding it on the
// tenant itself, by name; then the tenant's groups (forge 88e), each as a
// whole and then by its roles.
func TenantRoleChoices(ctx context.Context, tenant uint64) []RoleChoice {
	pol := installed.Load()
	out := []RoleChoice{}
	if pol == nil {
		return out
	}
	roles, err := pol.Roles()
	if err != nil {
		return out
	}
	people := map[uint64]map[uint64]bool{}
	if pol.db != nil {
		if grants, err := pol.HoldersOn(pol.db.WithContext(ctx), tenant); err == nil {
			for _, g := range grants {
				if g.UserID == 0 || g.AgentID != 0 || (g.ExpiresAt != nil && g.ExpiresAt.Before(time.Now())) {
					continue
				}
				if people[g.RoleID] == nil {
					people[g.RoleID] = map[uint64]bool{}
				}
				people[g.RoleID][g.UserID] = true
			}
		}
	}
	for id, r := range roles {
		if r.Scope != OnTenant || r.App != "" || (r.TenantID != 0 && r.TenantID != tenant) || (r.Pinned != 0 && r.Pinned != tenant) || !pol.heldIn(r, tenant) || pol.onlyNamed(r) {
			continue
		}
		out = append(out, RoleChoice{ID: strconv.FormatUint(id, 10), Name: r.Name, People: len(people[id])})
	}
	slices.SortFunc(out, func(a, b RoleChoice) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	if pol.db == nil {
		return out
	}
	return append(out, groupChoices(pol.db.WithContext(ctx), tenant)...)
}

// groupChoices is a tenant's groups as audiences: "Finance group", then
// "Finance group: Manager" and its other roles, in their order.
func groupChoices(tx *gorm.DB, tenant uint64) []RoleChoice {
	var groups []TenantGroup
	if tx.Where("tenant_id = ?", tenant).Find(&groups).Error != nil || len(groups) == 0 {
		return nil
	}
	ids := make([]uint64, len(groups))
	for i, g := range groups {
		ids[i] = g.ID
	}
	var roles []GroupRole
	var in []GroupMember
	if tx.Where("group_id IN ?", ids).Find(&roles).Error != nil || tx.Where("group_id IN ? AND user_id <> 0", ids).Find(&in).Error != nil {
		return nil
	}
	SortGroupRoles(roles)
	slices.SortFunc(groups, func(a, b TenantGroup) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	count := func(is func(GroupMember) bool) int {
		n := 0
		for _, m := range in {
			if is(m) {
				n++
			}
		}
		return n
	}
	var out []RoleChoice
	for _, g := range groups {
		out = append(out, RoleChoice{ID: strconv.FormatUint(g.ID, 10), Group: true, Name: g.Name + " group", People: count(func(m GroupMember) bool { return m.GroupID == g.ID })})
		for _, r := range roles {
			if r.GroupID == g.ID {
				out = append(out, RoleChoice{ID: strconv.FormatUint(r.ID, 10), Group: true, Name: g.Name + " group: " + r.Name, People: count(func(m GroupMember) bool { return m.GroupRoleID == r.ID })})
			}
		}
	}
	return out
}
