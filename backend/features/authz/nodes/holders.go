package authznodes

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
)

// RoleHoldersID is Role holders (forge 23e-5c).
const RoleHoldersID = "authz.roleHolders"

// contributeRoleHolders registers Role holders: the people holding some
// roles on the tenant, for a trigger that notifies them (the
// Infrastructure administrators when a run fails).
func contributeRoleHolders(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: RoleHoldersID, Source: source, Order: 964}, Title: "Role holders", Category: "Access",
		Description: "The people holding any of some roles on the tenant itself, by a grant or through a group, expired grants left out: for a trigger or job that tells them something, such as Notify to the Infrastructure administrators. A role is a role's id as text (5 is Owner), an app role as <app>:<role>, or the running app's own role by its id in the manifest. An app's own principal or the service may list them; a person needs grant.read on the tenant. Agents are left out.",
		Example:     "Role holders of 5 and infrastructure:administrator, into Notify's recipients",
		Examples:    cognition.ConfigExample(RoleHoldersID, `{}`),
		Tags:        []string{"rbac", "role", "people", "notify", "audience"},
		Kinds:       append([]string{livenodes.KindQuery}, kinds...),
		Volatile:    true,
		Sample:      cognition.Values{"users": []any{"1"}, "error": ""},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.DataPin("roles", "Roles", "json", "The roles: ids as text, <app>:<role>, or the running app's own role ids"),
		}, Out: []cognition.Pin{
			cognition.DataPin("users", "Users", "json", "The holders' user ids as text, each once, in order"),
			cognition.DataPin("error", "Error", "string", "Why they cannot be listed; empty when they could"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			users, err := roleHolders(x, in)
			if err != "" {
				return cognition.Values{"users": []any{}, "error": err}, "", nil
			}
			return cognition.Values{"users": users, "error": ""}, "", nil
		},
	})
}

func roleHolders(x *cognition.Exec, in cognition.Values) ([]any, string) {
	pol := authz.Installed()
	if pol == nil {
		return nil, "access control is not installed"
	}
	p := x.Principal
	tenant := authz.Tenant(p)
	if p.Kind != features.PrincipalApp && p.Kind != features.PrincipalService {
		if err := authz.Check(x.Context(), p, "grant.read", tenant).Err("grant.read", tenant); err != nil {
			return nil, err.Error()
		}
	}
	var names []string
	switch v := in["roles"].(type) {
	case string:
		names = []string{v}
	case []any:
		for _, n := range v {
			if s, ok := n.(string); ok {
				names = append(names, s)
			} else if f, ok := n.(float64); ok {
				names = append(names, strconv.FormatFloat(f, 'f', -1, 64))
			}
		}
	case []string:
		names = v
	}
	roles, err := pol.Roles()
	if err != nil {
		return nil, "roles cannot be read"
	}
	app, _ := strings.CutPrefix(x.Owner, "app:")
	want := map[uint64]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if n, err := strconv.ParseUint(name, 10, 64); err == nil {
			if r, ok := roles[n]; ok && (r.TenantID == 0 || r.TenantID == p.TenantID) { // built-in and contributed roles have none
				want[n] = true
			}
			continue
		}
		a, role, ok := strings.Cut(name, ":")
		if !ok {
			a, role = app, name
		}
		for id, r := range roles {
			if r.App == a && r.AppRole == role && r.TenantID == p.TenantID {
				want[id] = true
			}
		}
	}
	if len(want) == 0 {
		return []any{}, ""
	}
	grants, err := pol.HoldersOn(nil, p.TenantID)
	if err != nil {
		return nil, "the grants cannot be read"
	}
	now := time.Now()
	seen := map[uint64]bool{}
	var ids []uint64
	for _, g := range grants {
		if g.UserID == 0 || !want[g.RoleID] || seen[g.UserID] || (g.ExpiresAt != nil && g.ExpiresAt.Before(now)) {
			continue
		}
		seen[g.UserID] = true
		ids = append(ids, g.UserID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, strconv.FormatUint(id, 10))
	}
	return out, ""
}
