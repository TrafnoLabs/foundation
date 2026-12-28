package impl

import (
	"encoding/json"
	"errors"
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
	old, _, err := s.behind(args.Context(), args.TenantID, func(id string) (catalog.Package, bool) { return catalog.Find(s.deps().Registry, id) })
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	if args.Choice.Back {
		order, updated = []string{args.App}, map[string]bool{args.App: true}
	}
	as := asTenant(args.ServiceArgs, args.TenantID)
	reviews, err := s.review(as, args.App, order, updated, args.Picks, args.Choice, args.Mine, args.Stage, args.Work, false)
	if err != nil {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "review_failed", "the update could not be worked out: %v", err))
	}
	return appcatalogservice.ReviewUpdateResponse{Common: features.OK(), Apps: reviews, Update: old(args.App)}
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
// With stage, the app as the update would leave it is put on that branch.
func (s *service) review(as features.ServiceArgs, app string, order []string, updated map[string]bool, picks []updates.Pick, choice updates.Choice, mine []updates.Mine, stage string, work, clashes bool) ([]updates.Review, error) {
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
		c := updates.Choice{} // a library is taken but for what was left of it
		if id == app {
			c = choice
		}
		parts, err := s.pack(as, dry, d, p, a, c)
		if err != nil {
			return nil, err
		}
		if !has || id != app && !changed[id] {
			continue
		}
		r, err := updates.ReviewChoice(as, dry, d, a, parts, picks, c, mine)
		if err != nil {
			return nil, err
		}
		if id == app && stage != "" {
			if err := updates.Stage(as, d, a, parts, picks, c, r.Along, stage, work); err != nil {
				return nil, err
			}
		}
		if id == app {
			out = append([]updates.Review{r}, out...)
		} else {
			out = append(out, r)
		}
	}
	return out, nil
}

// errNoUpdate says there is none to take back.
var errNoUpdate = errors.New("no update of it is there to take back")

// pack is what an update takes: the package as it ships, or what takes the
// last update back.
func (s *service) pack(as, dry features.ServiceArgs, d updates.Deps, p catalog.Package, a branches.App, c updates.Choice) (updates.Package, error) {
	if !c.Back {
		return shipped(dry, p, a)
	}
	b, err := updates.Back(as, d, a, p.Title)
	if err != nil {
		return updates.Package{}, err
	}
	if b == nil {
		return updates.Package{}, errNoUpdate
	}
	return *b, nil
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
func (s *service) keep(as features.ServiceArgs, p catalog.Package, update, reset bool, picks []updates.Pick, choice updates.Choice) (bool, error) {
	d, ok := s.updating()
	if !ok || !update || p.Shipped == nil {
		return false, nil
	}
	a, changed, err := updates.Changed(as, d, p.ID)
	if err != nil || !changed && len(choice.Declined) == 0 && !choice.Back {
		return false, err
	}
	if p.Shared != nil && !choice.Back {
		if err := p.Shared(as, as.Principal.TenantID); err != nil {
			return false, err
		}
	}
	dry := as
	dry.Ctx = bus.WithDry(as.Context(), d.Bus.Dry())
	pkg, err := s.pack(as, dry, d, p, a, choice)
	if err == nil && !choice.Back && !reset {
		pkg, err = pkg.Without(a, choice.Decision())
	}
	if err != nil {
		return false, err
	}
	return true, updates.Take(as, d, pkg, reset, picks)
}
