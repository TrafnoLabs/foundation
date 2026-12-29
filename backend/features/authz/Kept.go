package authz

import (
	"context"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
)

// Kept are the grants a person held in a tenant when they left it (forge
// 79a-4), for the one thing still done as them there: a copy of what they
// made. They let nothing but reading through, and live only in the context
// of that work, so nobody signs in with them.
type Kept struct {
	User   uint64
	Tenant uint64
	Grants []RoleGrant
}

type keptKey struct{}

// WithKept is ctx in which the person still reads the tenant as they did.
func WithKept(ctx context.Context, k Kept) context.Context {
	return context.WithValue(ctx, keptKey{}, &k)
}

// keptBy is what ctx keeps for p.
func keptBy(ctx context.Context, p features.Principal) []RoleGrant {
	if ctx == nil || p.Kind != features.PrincipalUser {
		return nil
	}
	k, _ := ctx.Value(keptKey{}).(*Kept)
	if k == nil || k.User != p.UserID || k.Tenant != p.TenantID || p.UserID == 0 {
		return nil
	}
	return k.Grants
}

// GrantsIn is what the user holds in the tenant now, groups' included, to be
// kept when they leave.
func GrantsIn(user, tenant uint64) ([]RoleGrant, error) {
	pol := installed.Load()
	if pol == nil {
		return nil, nil
	}
	all, err := pol.GrantsOf(user)
	if err != nil {
		return nil, err
	}
	root := Resource("tenant", tenant)
	var out []RoleGrant
	for _, g := range all {
		if path := Split(g.Resource); len(path) > 0 && path[0] == root && !g.Helping {
			out = append(out, g)
		}
	}
	return out, nil
}

// grantsHere are the user's grants, with those ctx keeps for them.
func (pol *Policy) grantsHere(ctx context.Context, p features.Principal) ([]RoleGrant, error) {
	grants, err := pol.GrantsOf(p.UserID)
	return append(slices.Clip(grants), keptBy(ctx, p)...), err
}

// readsOnly tells whether the type's action only reads.
func readsOnly(typ ResourceType, action string) bool {
	return slices.ContainsFunc(typ.Actions, func(a Action) bool {
		return a.Class == ClassRead && Permission(typ.ID, a.Name) == action
	})
}
