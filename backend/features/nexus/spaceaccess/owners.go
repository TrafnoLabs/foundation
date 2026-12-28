package spaceaccess

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Owners are a space's owners (forge 68x-3), by user id: everyone whose own
// membership has the role owner, and the space's first owner
// (nexusSpace.owner), who comes first; the others as they joined.
func Owners(space Record, members []any) []string {
	first := text(space["owner"])
	type owner struct{ user, since string }
	var held []owner
	for _, v := range members {
		m := record(v)
		if MemberRole(m) == Owner && text(m["via"]) != "audience" && (text(m["space"]) == "" || text(m["space"]) == text(space["_id"])) {
			held = append(held, owner{text(m["user"]), text(m["_createdAt"])})
		}
	}
	slices.SortStableFunc(held, func(a, b owner) int { return cmp.Compare(a.since, b.since) })
	var out []string
	if first != "" {
		out = append(out, first)
	}
	for _, o := range held {
		if o.user != "" && !slices.Contains(out, o.user) {
			out = append(out, o.user)
		}
	}
	return out
}

// Rescues tells whether p, holding no owner's role in a space, may still
// make and unmake its owners (forge 68x-3, question 1): a tenant
// administrator, in a space open to the tenant, and in a private one only
// once none of its owners is a member of the tenant any more, since
// otherwise an administrator could let themselves into any private space.
func Rescues(ctx context.Context, d data.Deps, p features.Principal, space Record, owners []string) bool {
	if space == nil || !Administers(ctx, p) {
		return false
	}
	if private, _ := space["private"].(bool); !private {
		return true
	}
	if d.Members == nil { // nobody can say who left: nobody did
		return false
	}
	for _, m := range d.Members(p.TenantID) {
		member := features.Principal{Kind: features.PrincipalUser, UserID: m.ID, TenantID: p.TenantID, Guest: m.Guest}
		if !authz.IsOutsider(member) && slices.Contains(owners, strconv.FormatUint(m.ID, 10)) {
			return false
		}
	}
	return true
}

// Administers tells whether p is an administrator of their tenant, or of
// its Nexus app, for its spaces: never a guest or someone let in to help.
func Administers(ctx context.Context, p features.Principal) bool {
	if p.Kind != features.PrincipalUser || p.UserID == 0 || p.Guest || authz.Helping(p) {
		return false
	}
	return authz.IsOwner(ctx, p) || authz.HoldsRole(ctx, p, strconv.FormatUint(authz.RoleOwner, 10)) ||
		authz.HoldsRole(ctx, p, strconv.FormatUint(authz.RoleAdmin, 10)) || authz.HasRole(ctx, p, "admin", "tenant")
}

func contributeOwners(reg *extensions.Registry, deps func() data.Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: OwnersID, Source: "nexus", Order: 998}, Title: "Space owners", Category: "Access",
		Description: "Who owns a Nexus space (forge 68x-3), from its record and memberships as the graph has read them: owners, everyone whose membership has the role owner, the first owner first; rescue, whether the run's principal may make and unmake owners though they are not one, as a tenant administrator of a space open to the tenant, or of a private one none of whose owners is still a member of the tenant; and guest, whether the person given is a guest, who is never made an owner (in the global tenant, only who is a member of no tenant). A command that ends an owner refuses the last one, and writes the space with its expected sequence, so two owners who lower each other at once leave one.",
		Example:     "Space owners of the space and its memberships, then refuse to lower the only one",
		Tags:        []string{"rbac", "role", "owner", "space", "nexus"},
		Kinds:       kinds,
		Sample:      cognition.Values{"owners": []any{"7"}, "rescue": false, "guest": false},
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "space", Name: "Space", Type: "json", Optional: true, Description: "The space's record (nexusSpace)"},
			{ID: "members", Name: "Members", Type: "json", Optional: true, Description: "Its memberships (nexusSpaceMember records), at least those with the role owner"},
			{ID: "user", Name: "User", Type: "string", Optional: true, Description: "The person who may become an owner, by user id"},
		}, Out: []cognition.Pin{
			cognition.DataPin("owners", "Owners", "json", "The owners' user ids, the first owner first"),
			cognition.DataPin("rescue", "May rescue", "bool", "Whether the run's principal may make and unmake owners as a tenant administrator"),
			cognition.DataPin("guest", "Is a guest", "bool", "Whether User is a guest of the tenant; in the global tenant, whether they are a member of no tenant"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			space := record(in["space"])
			if space == nil {
				return cognition.Values{"owners": []any{}, "rescue": false, "guest": false}, "", nil
			}
			owners := Owners(space, list(in["members"]))
			ids := make([]any, len(owners))
			for i, id := range owners {
				ids[i] = id
			}
			guest := false
			user, _ := cognition.Get[string](in, "user")
			if id, err := strconv.ParseUint(strings.TrimSpace(user), 10, 64); err == nil {
				guest = authz.IsOutsider(authz.MarkGuest(x.Context(), features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: x.Principal.TenantID}))
			}
			return cognition.Values{"owners": ids, "rescue": Rescues(x.Context(), deps(), x.Principal, space, owners), "guest": guest}, "", nil
		},
	})
}
