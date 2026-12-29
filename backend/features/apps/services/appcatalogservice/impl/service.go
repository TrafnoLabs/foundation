package impl

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"gorm.io/gorm"
)

var log = apps.Log.Tags("catalog")

type service struct {
	db   *gorm.DB
	deps func() Deps
	// looked is when this process last went through every personal tenant
	looked atomic.Int64
	// tried is when a mail about a personal tenant last failed, by tenant and
	// person
	tried sync.Map
	busy  sync.Map // tenant → *sync.Mutex: one change of a tenant's apps at a time here
}

// check is authz.Check as a failure, nil when allowed.
func check(args features.ServiceArgs, action, resource string) *features.ServiceResponse {
	if err := authz.Check(args.Context(), args.Principal, action, resource).Err(action, resource); err != nil {
		return args.Fail(authz.Status, err)
	}
	return nil
}

func internal(args features.ServiceArgs, err error) *features.ServiceResponse {
	return args.Fail(http.StatusInternalServerError, log.Wrap(err))
}

// fail is a refusal whose message the caller reads.
func fail(args features.ServiceArgs, status uint16, code, format string, a ...any) *features.ServiceResponse {
	err := log.Code(code).Errorf(format, a...)
	return args.Fail(status, log.Code(code).Public(err.Error()).Wrap(err))
}

// tenant fails unless id is a tenant apps can be installed in.
func (s *service) tenant(args features.ServiceArgs, id uint64) *features.ServiceResponse {
	if id == 0 || id == features.GlobalTenantID {
		return fail(args, http.StatusBadRequest, "bad_tenant", "applications cannot be managed in tenant %d", id)
	}
	if id == features.LocalTenantID {
		return nil // single-user mode's tenant has no row
	}
	if ask := s.deps().Tenant; ask != nil {
		ok, err := ask(args.Context(), id)
		if err != nil {
			return internal(args, err)
		}
		if !ok {
			return fail(args, http.StatusNotFound, "tenant_not_found", "there is no such tenant")
		}
	}
	return nil
}

// pkg is an app that can be offered.
func (s *service) pkg(args features.ServiceArgs, app string) (catalog.Package, *features.ServiceResponse) {
	p, ok := catalog.Find(s.deps().Registry, app)
	if !ok || !p.Offerable() {
		return p, fail(args, http.StatusNotFound, "app_not_found", "there is no application %q to offer", app)
	}
	return p, nil
}

// offers are who each app is offered to, by app.
type offers struct {
	audience map[string]string
	tenants  map[string][]uint64
	within   map[string][]catalog.Package // app → the bundles that hold it
	sales    []sold
	extra    []sold                            // those that only add people
	left     []catalog.Left                    // what tenants had before they changed to something else
	covered  func(tenant uint64) (bool, error) // remembered while the offers are used
}

// personal tells whether the app is the Personal plan or in it, and the
// tenant a personal one where that is paid for (forge 79b-2).
func (o offers) personal(app string, tenant uint64) (bool, error) {
	if o.covered == nil || app != catalog.PersonalPlan && !slices.ContainsFunc(o.within[app], func(b catalog.Package) bool { return b.ID == catalog.PersonalPlan }) {
		return false, nil
	}
	return o.covered(tenant)
}

// sold is a subscription joined to a tenant and an application.
type sold struct {
	catalog.Entitlement
	app     string // "" for one that holds only seats
	members bool
	paid    appcatalogservice.Paid
	people  int // how many it includes, 0 for as many as there are
}

// live tells whether the subscription gives its application: paid, or
// stopped so lately that it still does.
func (s sold) live() bool {
	return s.paid.Standing == catalog.StandingPaid || s.paid.Standing == catalog.StandingGrace
}

// to tells whether a tenant may install an app: a person offered it, a
// subscription pays for it, itself or with a bundle that holds it, or the
// Personal plan has it where that is paid for.
func (o offers) to(app string, tenant uint64) (bool, error) {
	if o.byHand(app, tenant) {
		return true, nil
	}
	if s := o.paying(app, tenant); s != nil && s.live() {
		return true, nil
	}
	return o.personal(app, tenant)
}

// byHand tells whether a person offered it, itself or with a bundle.
func (o offers) byHand(app string, tenant uint64) bool {
	return o.itself(app, tenant) || o.with(app, tenant) != ""
}

// paying is the subscription that includes the app in the tenant, the one
// that does so longest first, or one that did; nil for none.
func (o offers) paying(app string, tenant uint64) *sold {
	order := []string{catalog.StandingPaid, catalog.StandingGrace, catalog.StandingStopped}
	var best *sold
	for i, s := range o.sales {
		if s.TenantID != tenant || !o.covers(s, app) {
			continue
		}
		if best == nil {
			best = &o.sales[i]
			continue
		}
		a, b := slices.Index(order, s.paid.Standing), slices.Index(order, best.paid.Standing)
		if a < b || a == b && s.paid.Until.After(best.paid.Until) {
			best = &o.sales[i]
		}
	}
	return best
}

// covers tells whether what the subscription is for is the app or a bundle
// that holds it.
func (o offers) covers(s sold, app string) bool {
	return s.app == app || slices.ContainsFunc(o.within[app], func(b catalog.Package) bool { return b.ID == s.app })
}

// people is how many people the tenant's subscriptions include of an app, 0
// for as many as there are: one a person offered, or one no subscription
// that is live says otherwise of.
func (o offers) people(app string, tenant uint64) int {
	if o.byHand(app, tenant) {
		return 0
	}
	n := 0
	for _, s := range o.sales {
		if s.TenantID != tenant || !s.live() || !o.covers(s, app) {
			continue
		}
		if s.people == 0 {
			return 0
		}
		n += s.people
	}
	if n == 0 {
		return 0
	}
	for _, s := range o.extra {
		if s.TenantID == tenant && s.live() && o.covers(s, app) {
			n += s.people
		}
	}
	return n
}

// with is the name of a bundle offered to the tenant that holds the
// app, or "".
func (o offers) with(app string, tenant uint64) string {
	for _, c := range o.within[app] {
		if o.itself(c.ID, tenant) {
			return c.Title
		}
	}
	return ""
}

func (o offers) itself(app string, tenant uint64) bool {
	switch o.audience[app] {
	case catalog.OfferAll:
		return true
	case catalog.OfferSelected:
		return slices.Contains(o.tenants[app], tenant)
	}
	return false
}

func (s *service) offers(ctx context.Context) (offers, error) {
	o := offers{audience: map[string]string{}, tenants: map[string][]uint64{}, within: map[string][]catalog.Package{}}
	for _, p := range catalog.Packages.All(s.deps().Registry) {
		if p.Kind == catalog.KindBundle {
			for _, a := range p.Requires {
				o.within[a] = append(o.within[a], p)
			}
		}
	}
	var rows []catalog.Offer
	if err := s.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return o, err
	}
	for _, r := range rows {
		o.audience[r.AppID] = r.Audience
	}
	var to []catalog.OfferTenant
	if err := s.db.WithContext(ctx).Order("tenant_id").Find(&to).Error; err != nil {
		return o, err
	}
	for _, r := range to {
		o.tenants[r.AppID] = append(o.tenants[r.AppID], r.TenantID)
	}
	var err error
	if o.sales, o.extra, err = s.sold(ctx); err != nil {
		return o, err
	}
	seller, err := s.seller(ctx)
	if err == nil && seller != 0 {
		err = s.db.WithContext(ctx).Where("seller_id = ?", seller).Order("id").Find(&o.left).Error
	}
	if ask := s.deps().Covered; ask != nil {
		known := map[uint64]bool{}
		o.covered = func(tenant uint64) (bool, error) {
			if yes, ok := known[tenant]; ok {
				return yes, nil
			}
			yes, err := ask(ctx, tenant)
			if err == nil && !yes { // or it was, and everything still goes on
				yes, err = s.stillFree(ctx, tenant)
			}
			if err == nil {
				known[tenant] = yes
			}
			return yes, err
		}
	}
	return o, err
}

// changed tells every process the offers changed.
func (s *service) changed() {
	if f := s.deps().Changed; f != nil {
		f()
	}
}

// audit records a change of an app's offer or install, as its person's.
func (s *service) audit(args features.ServiceArgs, kind string, tenant uint64, app, reason string) {
	pol := s.deps().Policy
	if pol == nil {
		return
	}
	resource := "app/appCatalog:" + app
	if tenant != 0 {
		resource = authz.Resource("tenant", tenant) + "/app:" + app
	}
	pol.Audit(args.Context(), authz.AccessAudit{Kind: kind, ActorID: args.Principal.UserID, TenantID: tenant, Action: app, Resource: resource, Reason: reason})
}

// lock keeps two changes of one tenant's apps apart in this process.
func (s *service) lock(tenant uint64) func() {
	m, _ := s.busy.LoadOrStore(tenant, &sync.Mutex{})
	m.(*sync.Mutex).Lock()
	return m.(*sync.Mutex).Unlock
}
