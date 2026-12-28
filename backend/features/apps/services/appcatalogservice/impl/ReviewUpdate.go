package impl

import (
	"encoding/json"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/apps/updates"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// ReviewUpdate works out what updating an application would do.
func (s *service) ReviewUpdate(args appcatalogservice.ReviewUpdateArgs) appcatalogservice.ReviewUpdateResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.ReviewUpdateResponse {
		return appcatalogservice.ReviewUpdateResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return refuse(f)
	}
	if f := s.tenant(args.ServiceArgs, args.TenantID); f != nil {
		return refuse(f)
	}
	all, err := installs.All(args.Context(), s.deps().Projections, args.TenantID)
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	if !all[args.App].Installed() {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "app_not_installed", "it is not installed"))
	}
	if _, ok := catalog.Find(s.deps().Registry, args.App); !ok {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "app_not_packaged", "the tenant made this application: upgrade it in the Applications editor"))
	}
	order, updated, err := s.order(args.Context(), args.TenantID, args.App, true, all)
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	reviews, err := s.review(asTenant(args.ServiceArgs, args.TenantID), args.App, order, updated, args.Picks, false)
	if err != nil {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "review_failed", "the update could not be worked out: %v", err))
	}
	return appcatalogservice.ReviewUpdateResponse{Common: features.OK(), Apps: reviews}
}

// updating are what a merging update reads and sends; false when these
// projections cannot (a test's).
func (s *service) updating() (updates.Deps, bool) {
	d := s.deps()
	p, ok := d.Projections.(branches.Projections)
	return updates.Deps{Bus: d.Bus, Projections: p}, ok && d.Bus != nil
}

// review works out each update of the order that has something to say: the
// app itself, first, and the libraries the tenant changed. They are worked
// out in one dry run, since each may name what the ones before it bring.
// With clashes only, it looks no further when the tenant changed nothing.
func (s *service) review(as features.ServiceArgs, app string, order []string, updated map[string]bool, picks []updates.Pick, clashes bool) ([]updates.Review, error) {
	d, ok := s.updating()
	if !ok {
		return nil, nil
	}
	found := map[string]branches.App{}
	changed := map[string]bool{}
	for _, id := range order {
		if p, ok := catalog.Find(s.deps().Registry, id); !ok || p.Shipped == nil || !updated[id] {
			continue
		}
		a, c, err := updates.Changed(as, d, id)
		if err != nil {
			return nil, err
		}
		found[id], changed[id] = a, c
	}
	any := !clashes
	for _, c := range changed {
		any = any || c
	}
	if !any {
		return nil, nil
	}
	dry := as
	dry.Ctx = bus.WithDry(as.Context(), d.Bus.Dry())
	out := []updates.Review{}
	for _, id := range order {
		p, ok := catalog.Find(s.deps().Registry, id)
		if !ok || p.Shipped == nil {
			continue
		}
		a, has := found[id]
		parts, err := shipped(dry, p, a)
		if err != nil {
			return nil, err
		}
		if !has || id != app && !changed[id] {
			continue
		}
		r, err := updates.ReviewOf(as, d, a, parts, picks)
		if err != nil {
			return nil, err
		}
		if id == app {
			out = append([]updates.Review{r}, out...)
		} else {
			out = append(out, r)
		}
	}
	return out, nil
}

// shipped is a package over what the tenant last took of it.
func shipped(dry features.ServiceArgs, p catalog.Package, a branches.App) (updates.Package, error) {
	base := map[string]json.RawMessage{}
	for _, d := range a.Now {
		base[d.Key()] = nil
	}
	for k, d := range a.Taken.Parts {
		base[k] = d.Value
	}
	parts, err := p.Shipped(dry, dry.Principal.TenantID, base)
	out := updates.Package{App: p.ID, Title: p.Title, Digest: p.Digest}
	for _, x := range parts {
		out.Parts = append(out.Parts, branches.ShippedPart{Type: x.Type, ID: x.ID, State: x.State})
	}
	return out, err
}

// keep updates an app the tenant changed by merging, or resets it to the
// package; false when there is nothing to keep, or no way to.
func (s *service) keep(as features.ServiceArgs, p catalog.Package, update, reset bool, picks []updates.Pick) (bool, error) {
	d, ok := s.updating()
	if !ok || !update || p.Shipped == nil {
		return false, nil
	}
	a, changed, err := updates.Changed(as, d, p.ID)
	if err != nil || !changed {
		return false, err
	}
	if p.Shared != nil {
		if err := p.Shared(as, as.Principal.TenantID); err != nil {
			return false, err
		}
	}
	dry := as
	dry.Ctx = bus.WithDry(as.Context(), d.Bus.Dry())
	pkg, err := shipped(dry, p, a)
	if err != nil {
		return false, err
	}
	return true, updates.Take(as, d, pkg, reset, picks)
}
