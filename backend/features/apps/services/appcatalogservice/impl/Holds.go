package impl

import (
	"maps"
	"net/http"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
)

// alone are the apps the subscription includes in its tenant that nothing
// else does: no person's offer and no other subscription that is live (that
// is paid, for one in its grace), and that not every tenant has. Those of a
// stopped subscription are held.
func (s *service) alone(o offers, sub sold) (map[string]bool, error) {
	var others []string
	switch covered, err := o.personal(catalog.PersonalPlan, sub.TenantID); {
	case err != nil:
		return nil, err
	case covered:
		others = append(others, catalog.PersonalPlan)
	}
	for _, x := range o.sales {
		if x.TenantID == sub.TenantID && x.ID != sub.ID && x.live() && (!sub.live() || x.paid.Standing == catalog.StandingPaid) {
			others = append(others, x.app)
		}
	}
	return s.less(o, sub.TenantID, sub.app, others...), nil
}

// less is what is within an app or bundle and neither within the others, nor
// offered to the tenant by a person, nor every tenant's.
func (s *service) less(o offers, tenant uint64, app string, others ...string) map[string]bool {
	d := s.deps()
	others = append(slices.Clone(d.Always), others...)
	for _, p := range catalog.Packages.All(d.Registry) {
		if p.Offerable() && o.itself(p.ID, tenant) {
			others = append(others, p.ID)
		}
	}
	out := catalog.Within(d.Registry, app)
	maps.DeleteFunc(catalog.Within(d.Registry, others...), func(id string, _ bool) bool {
		delete(out, id)
		return false
	})
	return out
}

// leftApps are the applications a tenant had by what it left, and nothing
// that is live includes.
func (s *service) leftApps(o offers, l catalog.Left) (map[string]bool, error) {
	return s.alone(o, sold{Entitlement: catalog.Entitlement{TenantID: l.TenantID}, app: l.AppID, paid: appcatalogservice.Paid{Standing: catalog.StandingStopped}})
}

// title is an application's name.
func (s *service) title(app string) string {
	if p, ok := catalog.Find(s.deps().Registry, app); ok {
		return p.Title
	}
	return app
}

// Holds is what every tenant's stopped subscriptions hold, and whom to tell.
func (s *service) Holds(args appcatalogservice.HoldsArgs) appcatalogservice.HoldsResponse {
	if f := onlyServer(args.ServiceArgs); f != nil {
		return appcatalogservice.HoldsResponse{Common: *f}
	}
	refuse := func(err error) appcatalogservice.HoldsResponse {
		return appcatalogservice.HoldsResponse{Common: *internal(args.ServiceArgs, err)}
	}
	ctx := args.Context()
	d := s.deps()
	seller, err := s.seller(ctx)
	if err != nil {
		return refuse(err)
	}
	o, err := s.offers(ctx)
	if err != nil {
		return refuse(err)
	}
	out := appcatalogservice.HoldsResponse{Common: features.OK(), Seller: seller}
	if out.Seats, err = s.seatsOfAll(ctx, o); err != nil {
		return refuse(err)
	}
	now := s.now()
	held := map[uint64]map[string]bool{}
	own, err := s.ownPlans(ctx, o)
	if err != nil {
		return refuse(err)
	}
	if out.Holds, err = s.personHolds(ctx, o); err != nil {
		return refuse(err)
	}
	for _, sub := range o.sales {
		if sub.StoppedAt == nil || own[sub.ID] {
			continue
		}
		if sub.app == "" {
			if sub.TrialOver { // the bundle's notice says it
				continue
			}
			if step := sub.Step(now); step != sub.Told {
				out.Tell = append(out.Tell, appcatalogservice.Tell{TenantID: sub.TenantID, Subscription: sub.Subscription, Step: step, Members: true, Stopped: *sub.StoppedAt, Until: sub.paid.Until})
			}
			continue
		}
		apps, err := s.alone(o, sub)
		if err != nil {
			return refuse(err)
		}
		if len(apps) == 0 {
			continue
		}
		if step := sub.Step(now); step != sub.Told {
			all, err := installs.All(ctx, d.Projections, sub.TenantID)
			if err != nil {
				return refuse(err)
			}
			// nobody is told of applications the tenant does not have
			if slices.ContainsFunc(slices.Collect(maps.Keys(apps)), func(id string) bool { return all[id].Installed() }) {
				out.Tell = append(out.Tell, appcatalogservice.Tell{TenantID: sub.TenantID, Subscription: sub.Subscription, With: sub.paid.With, Step: step, Trial: sub.TrialOver, Stopped: *sub.StoppedAt, Until: sub.paid.Until})
			}
		}
		if sub.live() {
			continue
		}
		if held[sub.TenantID] == nil {
			held[sub.TenantID] = map[string]bool{}
		}
		for _, id := range slices.Sorted(maps.Keys(apps)) {
			if held[sub.TenantID][id] {
				continue
			}
			held[sub.TenantID][id] = true
			out.Holds = append(out.Holds, appcatalogservice.Hold{TenantID: sub.TenantID, App: id, Name: s.title(id), With: sub.paid.With, Since: sub.paid.Until})
		}
	}
	for _, l := range o.left {
		apps, err := s.leftApps(o, l)
		if err != nil {
			return refuse(err)
		}
		if held[l.TenantID] == nil {
			held[l.TenantID] = map[string]bool{}
		}
		for _, id := range slices.Sorted(maps.Keys(apps)) {
			if !held[l.TenantID][id] {
				held[l.TenantID][id] = true
				out.Holds = append(out.Holds, appcatalogservice.Hold{TenantID: l.TenantID, App: id, Name: s.title(id), With: s.title(l.AppID), Since: l.At, Left: true})
			}
		}
	}
	return out
}

// Standing is a tenant's stopped subscriptions that matter to it.
func (s *service) Standing(args appcatalogservice.StandingArgs) appcatalogservice.StandingResponse {
	resource := tenantResource(args.TenantID)
	if f := check(args.ServiceArgs, "app.read", resource); f != nil {
		return appcatalogservice.StandingResponse{Common: *f}
	}
	o, err := s.offers(args.Context())
	if err != nil {
		return appcatalogservice.StandingResponse{Common: *internal(args.ServiceArgs, err)}
	}
	out := appcatalogservice.StandingResponse{Common: features.OK(), Stopped: []appcatalogservice.Stopped{}, MayPay: authz.Check(args.Context(), args.Principal, "app.install", resource).Allowed}
	own, err := s.ownPlans(args.Context(), o)
	if err != nil {
		return appcatalogservice.StandingResponse{Common: *internal(args.ServiceArgs, err)}
	}
	for _, sub := range o.sales {
		if sub.TenantID != args.TenantID || sub.StoppedAt == nil || own[sub.ID] {
			continue
		}
		apps, err := s.alone(o, sub)
		if err != nil {
			return appcatalogservice.StandingResponse{Common: *internal(args.ServiceArgs, err)}
		}
		if len(apps) > 0 {
			out.Stopped = append(out.Stopped, appcatalogservice.Stopped{Subscription: sub.Subscription, Paid: sub.paid, Apps: slices.Sorted(maps.Keys(apps)), Ended: over(sub.Entitlement)})
		}
	}
	if out.Left, err = s.heldSinceLeft(args.Context(), o, args.TenantID); err != nil {
		return appcatalogservice.StandingResponse{Common: *internal(args.ServiceArgs, err)}
	}
	if out.MayPay {
		if out.Has, out.Currency, err = s.has(args.Context(), args.TenantID, args.Principal.UserID); err != nil {
			return appcatalogservice.StandingResponse{Common: *internal(args.ServiceArgs, err)}
		}
	}
	if out.Trial, err = s.trial(args.Context(), args.TenantID, out.MayPay); err != nil {
		return appcatalogservice.StandingResponse{Common: *internal(args.ServiceArgs, err)}
	}
	if goes := s.deps().Goes; goes != nil && len(out.Stopped) > 0 {
		if out.Goes, err = goes(args.Context(), args.TenantID); err != nil {
			return appcatalogservice.StandingResponse{Common: *internal(args.ServiceArgs, err)}
		}
	}
	return out
}

// PayLink makes a link where a tenant's subscription is paid.
func (s *service) PayLink(args appcatalogservice.PayLinkArgs) appcatalogservice.PayLinkResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.PayLinkResponse {
		return appcatalogservice.PayLinkResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return refuse(f)
	}
	o, err := s.offers(args.Context())
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	i := slices.IndexFunc(o.sales, func(x sold) bool { return x.TenantID == args.TenantID && x.Subscription == args.Subscription })
	if i < 0 {
		return refuse(fail(args.ServiceArgs, http.StatusNotFound, "subscription_not_found", "there is no such subscription"))
	}
	sub, pay := o.sales[i], s.deps().PayLink
	if pay == nil {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "no_pay_link", "a link to pay cannot be made here"))
	}
	ended := over(sub.Entitlement) && !args.Card
	url, err := pay(args.Context(), sub.SellerID, sub.Subscription, sub.Customer, sub.Item, ended)
	if err != nil {
		// why is the seller's to know, in the log
		log.With("subscription", sub.Subscription).Error(args.Context(), err, "a link to pay a subscription cannot be made")
		return refuse(fail(args.ServiceArgs, http.StatusBadGateway, "no_pay_link", "the link to pay cannot be made now: write to whoever sold you the subscription"))
	}
	return appcatalogservice.PayLinkResponse{Common: features.OK(), URL: url}
}
