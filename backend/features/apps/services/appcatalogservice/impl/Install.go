package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/apps/updates"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

func tenantResource(tenant uint64) string { return authz.Resource("tenant", tenant) }

// asTenant is args as the tenant's service principal: the caller, whose
// access is checked, may not be signed in to it.
func asTenant(args features.ServiceArgs, tenant uint64) features.ServiceArgs {
	args.Principal = features.ServicePrincipal(tenant)
	return args
}

// needs are the apps that must be installed before app, each after what it
// needs itself, leaving out those installed. An app that is no package is
// named so its install says what is missing.
func needs(app string, find func(string) (catalog.Package, bool), installed func(string) bool) []string {
	var out []string
	seen := map[string]bool{app: true}
	var visit func(string)
	visit = func(id string) {
		p, ok := find(id)
		if !ok {
			return
		}
		for _, r := range p.Requires {
			if seen[r] || installed(r) {
				continue
			}
			seen[r] = true
			visit(r)
			out = append(out, r)
		}
	}
	visit(app)
	return out
}

// libraries are the library apps an app needs, each after what it needs
// itself: they are never offered, so a tenant's copies of them are updated
// with the apps built on them (forge 099-080).
func libraries(app string, find func(string) (catalog.Package, bool)) []string {
	return slices.DeleteFunc(needs(app, find, func(string) bool { return false }), func(id string) bool {
		p, ok := find(id)
		return !ok || p.Kind != catalog.KindLibrary
	})
}

// behind tells which of the tenant's copies are of older definitions than
// the deployment's packages; one whose digest was never recorded is not.
// The second tells it of a library under an application, where one never
// recorded is: a server's start puts libraries into a tenant without
// recording them, so which release's they are is not known, and taking an
// unchanged one again changes nothing (forge 97a-1).
func (s *service) behind(ctx context.Context, tenant uint64, find func(string) (catalog.Package, bool)) (app, library func(string) bool, err error) {
	var copies []catalog.Copy
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenant).Find(&copies).Error; err != nil {
		return nil, nil, err
	}
	old, known := map[string]bool{}, map[string]bool{}
	for _, c := range copies {
		p, ok := find(c.AppID)
		old[c.AppID] = ok && c.Digest != "" && c.Digest != p.Digest
		known[c.AppID] = c.Digest != ""
	}
	return func(id string) bool { return old[id] }, func(id string) bool { return old[id] || !known[id] }, nil
}

// Install installs or updates an application in a tenant.
func (s *service) Install(args appcatalogservice.InstallArgs) appcatalogservice.InstallResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.InstallResponse {
		return appcatalogservice.InstallResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return refuse(f)
	}
	if f := s.tenant(args.ServiceArgs, args.TenantID); f != nil {
		return refuse(f)
	}
	defer s.lock(args.TenantID)()
	d := s.deps()
	ctx := args.Context()
	all, err := installs.All(ctx, d.Projections, args.TenantID)
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	find := func(id string) (catalog.Package, bool) { return catalog.Find(d.Registry, id) }
	p, isPackage := find(args.App)
	here := all[args.App].Installed()
	if args.App == catalog.PersonalPlan && !isPackage && !here {
		return appcatalogservice.InstallResponse{Common: features.OK(), Installed: []string{}} // the plan holds nothing on this server
	}
	if isPackage && !p.Offerable() && !(p.Kind == catalog.KindLibrary && here && args.Update) {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "app_included", "%s comes with the applications that need it", p.Title))
	}
	if isPackage && !here {
		o, err := s.offers(ctx)
		if err != nil {
			return refuse(internal(args.ServiceArgs, err))
		}
		ok, err := o.to(args.App, args.TenantID)
		if err != nil {
			return refuse(internal(args.ServiceArgs, err))
		}
		if !ok {
			return refuse(fail(args.ServiceArgs, http.StatusForbidden, "app_not_offered", "%s is not offered to this tenant: a Super Administrator offers it first", p.Title))
		}
	}
	switch {
	case here && !args.Update:
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "app_installed", "it is installed already"))
	case !here && args.Update:
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "app_not_installed", "it is not installed"))
	case args.Update && !isPackage:
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "app_not_packaged", "the tenant made this application: upgrade it in the Applications editor"))
	}
	order, updated, err := s.order(ctx, args.TenantID, args.App, args.Update, all)
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	if args.Update && args.Choice.Back {
		order, updated = []string{args.App}, map[string]bool{args.App: true}
	}
	as := asTenant(args.ServiceArgs, args.TenantID)
	// Where the tenant and the new definitions changed one thing, nothing
	// is touched until it is chosen which stays
	if !args.Reset {
		reviews, err := s.review(as, args.App, order, updated, args.Picks, args.Choice, nil, "", false, true)
		if err != nil {
			return refuse(fail(args.ServiceArgs, http.StatusConflict, "install_failed", "the update could not be worked out: %v", err))
		}
		for _, r := range reviews {
			if len(r.Clashes) > 0 {
				return refuse(fail(args.ServiceArgs, http.StatusConflict, "update_clashes", "%s: you and the update changed the same thing (%s, %s): choose which stays", r.Name, r.Clashes[0].Part, r.Clashes[0].What))
			}
		}
	}
	done := []string{}
	for _, id := range order {
		choice := updates.Choice{}
		if id == args.App {
			choice = args.Choice
		}
		if err := s.install(as, id, updated[id], args.Reset, args.Picks, choice); err != nil {
			return appcatalogservice.InstallResponse{Common: *fail(args.ServiceArgs, http.StatusConflict, "install_failed", "%s could not be installed: %v", id, err), Installed: done}
		}
		done = append(done, id)
		kind := "install"
		switch {
		case args.Choice.Back:
			kind = "takeBack"
		case updated[id]:
			kind = "update"
		}
		s.audit(args.ServiceArgs, kind, args.TenantID, id, "")
		s.installer(args.ServiceArgs, args.TenantID, id)
		if !updated[id] {
			s.firstSeat(args.ServiceArgs, args.TenantID, id)
		}
	}
	s.changed()
	return appcatalogservice.InstallResponse{Common: features.OK(), Installed: done}
}

// order is what installing or updating app puts in, in order, and which of
// them are updates.
func (s *service) order(ctx context.Context, tenant uint64, app string, update bool, all map[string]apps.Install) ([]string, map[string]bool, error) {
	find := func(id string) (catalog.Package, bool) { return catalog.Find(s.deps().Registry, id) }
	_, behind, err := s.behind(ctx, tenant, find)
	if err != nil {
		return nil, nil, err
	}
	// Its definitions may name what only the newest libraries have, so those
	// the tenant has an older copy of are updated first
	first := needs(app, find, func(id string) bool { return all[id].Installed() })
	updated := map[string]bool{app: update}
	for _, id := range libraries(app, find) {
		updated[id] = all[id].Installed() && behind(id)
		if !all[id].Installed() && !slices.Contains(first, id) {
			first = append(first, id) // what an installed app has come to need
		}
	}
	return append(slices.DeleteFunc(needs(app, find, func(string) bool { return false }), func(id string) bool {
		return !updated[id] && !slices.Contains(first, id)
	}), app), updated, nil
}

// install puts one app into the tenant: a version the tenant published
// already is installed again as it is, keeping what the tenant changed,
// and anything else comes from the package, an update merged with what the
// tenant changed.
func (s *service) install(as features.ServiceArgs, app string, update, reset bool, picks []updates.Pick, choice updates.Choice) error {
	d := s.deps()
	p, isPackage := catalog.Find(d.Registry, app)
	_, published := manifests.GetVersion(as, d.Projections, app, 0)
	if published && !update {
		return send(as, d, "app.install", app)
	}
	if !isPackage || p.Install == nil {
		return fmt.Errorf("the deployment has no such application")
	}
	if kept, err := s.keep(as, p, update, reset, picks, choice); err != nil {
		return err
	} else if !kept {
		if err := p.Install(as, as.Principal.TenantID); err != nil {
			return err
		}
	}
	if choice.Back {
		// So that the update is offered again; what comes beside the parts
		// goes back with whoever asked for this
		return copied(s.db.WithContext(as.Context()), app, as.Principal.TenantID, "taken-back")
	}
	if p.Took != nil {
		if err := p.Took(as, as.Principal.TenantID); err != nil {
			return err
		}
	}
	return copied(s.db.WithContext(as.Context()), app, as.Principal.TenantID, p.Digest)
}

// send sends an install command, its problems in the error, and waits until
// the tenant's installs show it: the next app of the same request, and the
// caller's next read, count on it.
func send(as features.ServiceArgs, d Deps, typ, app string) error {
	raw, _ := json.Marshal(map[string]any{})
	res := d.Bus.Execute(bus.Request{ServiceArgs: as, ID: fmt.Sprintf("catalog-%d", features.NewTSID()), Type: typ, Target: app, Args: raw})
	if res.Common.Code < 300 {
		_, err := d.Projections.WaitFor(as.Context(), as.Principal.TenantID, installs.Projector, installs.TargetType+"."+app, res.Seq, 5*time.Second)
		return err
	}
	var why []string
	for _, p := range res.Problems {
		why = append(why, p.Message)
	}
	if len(why) == 0 {
		why = append(why, res.Common.Message)
	}
	return fmt.Errorf("%s", strings.Join(why, "; "))
}

// installer gives the caller the app's installer role, as an install they
// sent themselves would, when they are a member of the tenant. The roles
// follow the install, so they are waited for; a failure only leaves the
// role to be granted by hand.
func (s *service) installer(args features.ServiceArgs, tenant uint64, app string) {
	d := s.deps()
	if d.Policy == nil || d.Member == nil || args.Principal.Kind != features.PrincipalUser {
		return
	}
	if ok, err := d.Member(args.Context(), tenant, args.Principal.UserID); err != nil || !ok {
		return
	}
	in, ok := installs.Get(args.Context(), d.Projections, tenant, app)
	want := apps.InstallerRole(in.Version.Manifest)
	if !ok || want == "" {
		return
	}
	ctx, cancel := context.WithTimeout(args.Context(), 5*time.Second)
	defer cancel()
	for {
		roles, err := d.Policy.Roles()
		if err != nil {
			return
		}
		for _, r := range roles {
			if r.App == app && r.AppRole == want && r.TenantID == tenant {
				if _, err := d.Policy.Grant(ctx, nil, authz.GrantArgs{UserID: args.Principal.UserID, RoleID: r.ID, Resource: tenantResource(tenant), By: args.Principal.UserID}); err != nil {
					log.Error(args.Context(), err, "cannot give the installer of %s its role", app)
				}
				return
			}
		}
		select {
		case <-ctx.Done():
			log.Warn(args.Context(), "the roles of %s were not made in time to give its installer one", app)
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Uninstall takes an application out of a tenant.
func (s *service) Uninstall(args appcatalogservice.UninstallArgs) appcatalogservice.UninstallResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.UninstallResponse {
		return appcatalogservice.UninstallResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return refuse(f)
	}
	if f := s.tenant(args.ServiceArgs, args.TenantID); f != nil {
		return refuse(f)
	}
	defer s.lock(args.TenantID)()
	list, err := s.items(args.ServiceArgs, args.TenantID)
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	i := slices.IndexFunc(list, func(it appcatalogservice.Item) bool { return it.App == args.App })
	switch {
	case i < 0 || list[i].State != appcatalogservice.StateInstalled:
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "app_not_installed", "it is not installed"))
	case list[i].Included:
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "app_included", "%s comes with the server and the applications that need it", list[i].Name))
	case len(list[i].NeededBy) > 0:
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "app_needed", "%s is needed by %s: uninstall those first", list[i].Name, strings.Join(list[i].NeededBy, ", ")))
	}
	all, err := installs.All(args.Context(), s.deps().Projections, args.TenantID)
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	if err := send(asTenant(args.ServiceArgs, args.TenantID), s.deps(), "app.uninstall", args.App); err != nil {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "uninstall_failed", "%s could not be uninstalled: %v", list[i].Name, err))
	}
	s.audit(args.ServiceArgs, "uninstall", args.TenantID, args.App, "")
	defer s.changed()
	out := []string{args.App}
	if args.WithApps && len(list[i].Contains) > 0 {
		more, err := s.emptied(args, all[args.App])
		out = append(out, more...)
		if err != nil {
			return appcatalogservice.UninstallResponse{Common: *fail(args.ServiceArgs, http.StatusConflict, "uninstall_failed", "%v", err), Uninstalled: out}
		}
	}
	return appcatalogservice.UninstallResponse{Common: features.OK(), Uninstalled: out}
}

// emptied takes out the apps of a bundle just uninstalled that no
// installed app requires, one that only another of them required after it.
func (s *service) emptied(args appcatalogservice.UninstallArgs, bundle apps.Install) ([]string, error) {
	d := s.deps()
	left := slices.Clone(bundle.Version.Manifest.Requires.Apps)
	var out []string
	for {
		all, err := installs.All(args.Context(), d.Projections, args.TenantID)
		if err != nil {
			return out, err
		}
		i := slices.IndexFunc(left, func(id string) bool {
			p, ok := catalog.Find(d.Registry, id)
			return all[id].Installed() && (!ok || p.Offerable()) && len(installs.Dependents(all, id)) == 0
		})
		if i < 0 {
			return out, nil
		}
		if err := send(asTenant(args.ServiceArgs, args.TenantID), d, "app.uninstall", left[i]); err != nil {
			return out, fmt.Errorf("%s could not be uninstalled: %w", left[i], err)
		}
		s.audit(args.ServiceArgs, "uninstall", args.TenantID, left[i], "with "+args.App)
		out = append(out, left[i])
		left = slices.Delete(left, i, i+1)
	}
}
