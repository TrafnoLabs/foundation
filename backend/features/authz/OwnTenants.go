package authz

import (
	"context"
	"slices"
	"sync/atomic"
)

// OwnTenants gives the tenants that are a person's own, which nothing held on
// the whole server reaches (forge 79a-2, RBAC.md › Changed in forge 79a-2). It
// is asked where the application database is and kept until grants change, so
// whoever makes a tenant one of them calls Policy.Changed.
type OwnTenants func(ctx context.Context) ([]uint64, error)

var ownTenants atomic.Pointer[OwnTenants]

// SetOwnTenants sets who answers; nil forgets it, and there are none.
func SetOwnTenants(f OwnTenants) {
	if f == nil {
		ownTenants.Store(nil)
		return
	}
	ownTenants.Store(&f)
}

func (s dbSource) OwnTenants(ctx context.Context) ([]uint64, error) {
	f := ownTenants.Load()
	if f == nil {
		return nil, nil
	}
	return (*f)(ctx)
}

// Closed tells whether the tenant is somebody's own, so that only what was
// granted in it counts there. When that cannot be read it is, since taking it
// for a business's would open it.
func (pol *Policy) Closed(ctx context.Context, tenant uint64) bool {
	if tenant == 0 {
		return false
	}
	own, err := pol.ownAll(ctx)
	if err != nil {
		log.Error(ctx, err, "authz: cannot read which tenants are a person's own")
		return true
	}
	return slices.Contains(own, tenant)
}

// ownAll is the tenants that are a person's own, read once until grants
// change.
func (pol *Policy) ownAll(ctx context.Context) ([]uint64, error) {
	pol.mu.Lock()
	own, known, gen := pol.own, pol.ownKnown, pol.gen
	pol.mu.Unlock()
	if known {
		return own, nil
	}
	own, err := pol.source.OwnTenants(context.WithoutCancel(ctx))
	if err != nil {
		return nil, err
	}
	pol.mu.Lock()
	defer pol.mu.Unlock()
	if pol.gen == gen {
		pol.own, pol.ownKnown = own, true
	}
	return own, nil
}

// closedTo is the paths that p's grants on the whole server do not reach,
// none for whoever has no such grant.
func (pol *Policy) closedTo(ctx context.Context, grants []RoleGrant) ([]string, error) {
	if !slices.ContainsFunc(grants, func(g RoleGrant) bool { return len(Split(g.Resource)) == 0 }) {
		return nil, nil
	}
	own, err := pol.ownAll(ctx)
	out := make([]string, len(own))
	for i, t := range own {
		out[i] = Resource("tenant", t)
	}
	return out, err
}

// AllOwnTenants is the tenants that are a person's own, for what reads across
// tenants without a check of each: whoever looks after the server gets
// figures of them and no more. An error means that it is not known, so
// nothing may be shown.
func AllOwnTenants(ctx context.Context) ([]uint64, error) {
	pol := installed.Load()
	if pol == nil {
		return nil, nil
	}
	return pol.ownAll(ctx)
}
