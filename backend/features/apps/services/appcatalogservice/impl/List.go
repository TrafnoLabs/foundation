package impl

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
)

// List lists a tenant's applications by name.
func (s *service) List(args appcatalogservice.ListArgs) appcatalogservice.ListResponse {
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return appcatalogservice.ListResponse{Common: *f}
	}
	if f := s.tenant(args.ServiceArgs, args.TenantID); f != nil {
		return appcatalogservice.ListResponse{Common: *f}
	}
	items, err := s.items(args.ServiceArgs, args.TenantID)
	if err != nil {
		return appcatalogservice.ListResponse{Common: *internal(args.ServiceArgs, err)}
	}
	if !authz.Check(args.Context(), args.Principal, "appCatalog.offer", "app").Allowed {
		items = slices.DeleteFunc(items, func(i appcatalogservice.Item) bool { return i.State == appcatalogservice.StateNotOffered })
	}
	return appcatalogservice.ListResponse{Common: features.OK(), Apps: items}
}

// items is every application as the tenant has it, the ones not offered too.
func (s *service) items(args features.ServiceArgs, tenant uint64) ([]appcatalogservice.Item, error) {
	d := s.deps()
	ctx := args.Context()
	all, err := installs.All(ctx, d.Projections, tenant)
	if err != nil {
		return nil, err
	}
	drafts, err := publishedApps(ctx, d.Projections, tenant)
	if err != nil {
		return nil, err
	}
	o, err := s.offers(ctx)
	if err != nil {
		return nil, err
	}
	grants, err := s.grants(ctx, tenant)
	if err != nil {
		return nil, err
	}
	find := func(id string) (catalog.Package, bool) { return catalog.Find(d.Registry, id) }
	installed := func(id string) bool { return all[id].Installed() }
	behind, libraryBehind, err := s.behind(ctx, tenant, find)
	if err != nil {
		return nil, err
	}
	// The libraries under an installed app are updated with it; one under
	// none has its own update
	under := map[string]bool{}
	update := func(id string) bool {
		out := behind(id)
		for _, l := range libraries(id, find) {
			under[l] = true
			out = out || installed(l) && libraryBehind(l)
		}
		return out
	}
	name := func(id string) string {
		if p, ok := find(id); ok {
			return p.Title
		}
		if n := all[id].Version.Manifest.Name; n != "" {
			return n
		}
		return id
	}
	names := func(ids []string) []string {
		out := make([]string, 0, len(ids))
		for _, id := range ids {
			out = append(out, name(id))
		}
		return out
	}
	// what both kinds have once installed
	running := func(it *appcatalogservice.Item) {
		in := all[it.App]
		it.State, it.Version, it.Grants = appcatalogservice.StateInstalled, in.Version.Version, grants[it.App]
		it.NeededBy = names(installs.Dependents(all, it.App))
		slices.Sort(it.NeededBy)
	}

	out := []appcatalogservice.Item{}
	for _, p := range catalog.Packages.All(d.Registry) {
		offered, err := o.to(p.ID, tenant)
		if err != nil {
			return nil, err
		}
		it := appcatalogservice.Item{App: p.ID, Name: p.Title, Description: p.Description, Icon: p.Icon, Kind: p.Kind,
			Offered: offered, OfferedAll: o.audience[p.ID] == catalog.OfferAll, Included: !p.Offerable(), Contains: []string{}, Installs: []string{}, NeededBy: []string{}}
		if !o.itself(p.ID, tenant) {
			it.OfferedWith = o.with(p.ID, tenant)
		}
		it.ByHand = o.byHand(p.ID, tenant)
		if it.Personal, err = o.personal(p.ID, tenant); err != nil {
			return nil, err
		}
		if sub := o.paying(p.ID, tenant); sub != nil && p.Offerable() {
			it.Paid = &sub.paid
		}
		if p.Kind == catalog.KindBundle {
			it.Contains = names(p.Requires)
		}
		if s.hasSeats(p.ID) {
			seats, err := s.seats(ctx, o, tenant, p.ID)
			if err != nil {
				return nil, err
			}
			it.Seats = &seats
		}
		switch {
		case installed(p.ID):
			running(&it)
			it.Update = p.Offerable() && update(p.ID)
		case !p.Offerable():
			continue
		default:
			it.State = appcatalogservice.StateAvailable
			if !it.Offered {
				it.State = appcatalogservice.StateNotOffered
			}
			// the libraries among them mean nothing to a person, and often
			// have the name of the app over them
			it.Installs = names(slices.DeleteFunc(needs(p.ID, find, installed), func(id string) bool {
				r, ok := find(id)
				return ok && !r.Offerable() || p.Kind == catalog.KindBundle && slices.Contains(p.Requires, id)
			}))
		}
		out = append(out, it)
	}
	for i := range out {
		if it := &out[i]; it.Kind == catalog.KindLibrary && !under[it.App] {
			it.Update = behind(it.App)
		}
	}
	// The tenant's own apps, and those the server installs itself, which no
	// person made
	for id, dr := range drafts {
		if _, ok := find(id); ok {
			continue
		}
		it := appcatalogservice.Item{App: id, Name: dr.Manifest.Name, Description: dr.Manifest.Description, Icon: dr.Manifest.Icon,
			Kind: appcatalogservice.SourceTenant, State: appcatalogservice.StateAvailable, Offered: true, ByHand: true, Included: dr.CreatedBy == 0, Contains: []string{}, Installs: []string{}, NeededBy: []string{}}
		if dr.Manifest.Bundle() {
			it.Contains = names(dr.Manifest.Requires.Apps)
		}
		if it.Included {
			it.Kind = catalog.KindLibrary
		}
		if installed(id) {
			running(&it)
		} else if it.Included {
			continue
		}
		out = append(out, it)
	}
	slices.SortFunc(out, func(a, b appcatalogservice.Item) int {
		return strings.Compare(strings.ToLower(a.Name)+a.App, strings.ToLower(b.Name)+b.App)
	})
	return out, nil
}

// grants counts the role grants of each app's roles in the tenant.
func (s *service) grants(ctx context.Context, tenant uint64) (map[string]int, error) {
	var rows []struct {
		AppID string
		N     int
	}
	err := s.db.WithContext(ctx).Model(&authz.RoleGrant{}).
		Select("custom_roles.app_id AS app_id, COUNT(*) AS n").
		Joins("JOIN custom_roles ON custom_roles.id = role_grants.role_id").
		Where("custom_roles.tenant_id = ? AND custom_roles.app_id <> ''", tenant).
		Group("custom_roles.app_id").Scan(&rows).Error
	out := map[string]int{}
	for _, r := range rows {
		out[r.AppID] = r.N
	}
	return out, err
}

// publishedApps are the drafts of the tenant's apps that have a published
// version, by id.
func publishedApps(ctx context.Context, store installs.Projections, tenant uint64) (map[string]manifests.Draft, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	entries, err := store.Watch(ctx, tenant, manifests.DraftProjector, manifests.TargetType+".*")
	if err != nil {
		return nil, err
	}
	out := map[string]manifests.Draft{}
	for e := range entries {
		if e == nil {
			return out, nil
		}
		var d manifests.Draft
		if e.Deleted || json.Unmarshal(e.Value.Value, &d) != nil || d.Published == 0 || d.Deleted {
			continue
		}
		out[strings.TrimPrefix(e.Key, manifests.TargetType+".")] = d
	}
	return out, ctx.Err()
}
