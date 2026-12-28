package invites

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
)

// The Access tab's nodes (forge 68f-1).
const (
	// AccessID is Space access facts.
	AccessID = "nexus.accessFacts"
	// GuestEmailID is Guest's email.
	GuestEmailID = "nexus.guestEmail"
)

// AccessDeps are what the Access tab's nodes read outside the records.
type AccessDeps struct {
	// SpaceGuests is how many guests joined the tenant by a space.
	SpaceGuests func(ctx context.Context, tenant uint64) int
	// Members is how many members the tenant has.
	Members func(ctx context.Context, tenant uint64) int
	// GuestEmail is a guest's address; empty for anyone else.
	GuestEmail func(ctx context.Context, tenant, user uint64) string
	// DeploymentMail tells which of the space's people are guests, whether the deployment's mail sender is set.
	DeploymentMail func(ctx context.Context) bool
	// Hosts are the guest hosts; the first is where join links point.
	Hosts func(ctx context.Context) []string
	// IsGuest tells whether the user is a guest of the tenant.
	IsGuest func(ctx context.Context, tenant, user uint64) bool
}

// insider is a person of the tenant who is not a guest (in the global
// tenant, a member of some tenant), or the app or the service: who may
// learn the tenant's counts.
func insider(p features.Principal) bool {
	switch p.Kind {
	case features.PrincipalApp, features.PrincipalService:
		return true
	case features.PrincipalUser:
		return !authz.IsOutsider(p) && p.UserID != 0
	}
	return false
}

// ContributeAccess registers Space access facts and Guest's email.
func ContributeAccess(reg *extensions.Registry, deps func() AccessDeps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: AccessID, Source: "nexus", Order: 993}, Title: "Space access facts", Category: "Messaging",
		Description: "What a Nexus space's Access tab shows about the tenant (forge 68f-1): how many guests joined its spaces (counted against the space guests allowance), how many members it has (whom a members audience reaches), the tenant roles an audience may name with how many people hold each, which of the space's people are guests, whether the deployment's mail sender is set (personal invites go out through it when the tenant names no invite sender), and where join links point, for Copy link. A guest learns none of it; only the Nexus app's graphs use it.",
		Example:     "Space access facts, then the allowance line: guests of guestAllowance",
		Tags:        []string{"guest", "space", "nexus", "audience", "allowance"},
		Kinds:       []string{livenodes.KindQuery},
		Sample:      cognition.Values{"guests": 3, "members": 12, "roles": []any{map[string]any{"id": "8", "name": "Editor", "people": 10}}, "deploymentMail": true, "joinBase": "https://chat.example.com/join/", "guestUsers": []any{"53"}, "outsiders": []any{"53"}},
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "users", Name: "Users", Type: "json", Optional: true, Description: "User ids (the space's people) to tell guests among, for People's guest mark"},
		}, Out: []cognition.Pin{
			cognition.DataPin("guests", "Space guests", "integer", "Guests who joined the tenant by a space"),
			cognition.DataPin("members", "Members", "integer", "The tenant's members, not guests"),
			cognition.DataPin("roles", "Roles", "json", "The tenant roles an audience may name by name, then the tenant's groups and their roles: [{id, name, people, group}]"),
			cognition.DataPin("deploymentMail", "Deployment mail", "bool", "Whether the deployment's mail sender is set"),
			cognition.DataPin("joinBase", "Join links", "string", "Where an invite's link points, before its token: https://<guest host>/join/"),
			cognition.DataPin("guestUsers", "Guests among them", "json", "Which of the users given are guests of the tenant, as text ids"),
			cognition.DataPin("outsiders", "Outsiders among them", "json", "Which of those guests never become an owner: all of them, but in the global tenant only who is a member of no tenant"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			p := x.Principal
			if x.Owner != "app:"+AppID {
				return nil, "", errors.New("only the Nexus app's graphs read space access facts")
			}
			out := cognition.Values{"guests": 0, "members": 0, "roles": []any{}, "deploymentMail": false, "joinBase": "", "guestUsers": []any{}, "outsiders": []any{}}
			if !insider(p) {
				return out, "", nil
			}
			d, ctx := deps(), x.Context()
			if d.SpaceGuests != nil {
				out["guests"] = d.SpaceGuests(ctx, p.TenantID)
			}
			if d.Members != nil {
				out["members"] = d.Members(ctx, p.TenantID)
			}
			if d.DeploymentMail != nil {
				out["deploymentMail"] = d.DeploymentMail(ctx)
			}
			if d.Hosts != nil {
				out["joinBase"] = JoinURL(d.Hosts(ctx), "")
			}
			roles := []any{}
			for _, r := range authz.TenantRoleChoices(ctx, p.TenantID) {
				roles = append(roles, map[string]any{"id": r.ID, "name": r.Name, "people": r.People, "group": r.Group})
			}
			out["roles"] = roles
			if d.IsGuest != nil {
				users, _ := cognition.Get[any](in, "users")
				list, _ := users.([]any)
				if len(list) > 1000 {
					list = list[:1000]
				}
				guests, outsiders := []any{}, []any{}
				for _, u := range list {
					id, err := strconv.ParseUint(strings.TrimSpace(fmt.Sprint(u)), 10, 64)
					if err == nil && d.IsGuest(ctx, p.TenantID, id) {
						guests = append(guests, strconv.FormatUint(id, 10))
						if authz.IsOutsider(features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: p.TenantID, Guest: true}) {
							outsiders = append(outsiders, strconv.FormatUint(id, 10))
						}
					}
				}
				out["guestUsers"], out["outsiders"] = guests, outsiders
			}
			return out, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: GuestEmailID, Source: "nexus", Order: 994}, Title: "Guest's email", Category: "Messaging",
		Description: "A guest's email address (forge 68f-1), for Block on a space's People tab, which blocks the address the guest joined with: empty for a member of the tenant or anyone who is not its guest, and for a sender who is a guest. Only the Nexus app's graphs use it.",
		Example:     "Guest's email of args.user, blocked when args.email is empty",
		Tags:        []string{"guest", "email", "block", "nexus"},
		Kinds:       []string{livenodes.KindCommand},
		Sample:      cognition.Values{"email": "ada@example.com"},
		Pins: cognition.Pins{
			In:  []cognition.Pin{{ID: "user", Name: "User", Type: "string", Optional: true, Description: "The guest's user id"}},
			Out: []cognition.Pin{cognition.DataPin("email", "Email", "string", "Their address; empty unless they are a guest of the tenant")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			if x.Owner != "app:"+AppID {
				return nil, "", errors.New("only the Nexus app's graphs read a guest's email")
			}
			s, _ := cognition.Get[string](in, "user")
			id, err := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
			d := deps()
			if err != nil || d.GuestEmail == nil || !insider(x.Principal) {
				return cognition.Values{"email": ""}, "", nil
			}
			return cognition.Values{"email": d.GuestEmail(x.Context(), x.Principal.TenantID, id)}, "", nil
		},
	})
}
