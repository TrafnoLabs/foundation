package impl

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
)

// mayAsk fails unless the caller is the server's or a member of the tenant
// who may read its apps.
func mayAsk(args features.ServiceArgs, tenant uint64) *features.ServiceResponse {
	if args.Principal.Kind == features.PrincipalService {
		return nil
	}
	return check(args, "app.read", tenantResource(tenant))
}

// Offered tells whether a tenant's people may install an app.
func (s *service) Offered(args appcatalogservice.OfferedArgs) appcatalogservice.OfferedResponse {
	if f := mayAsk(args.ServiceArgs, args.TenantID); f != nil {
		return appcatalogservice.OfferedResponse{Common: *f}
	}
	p, known := catalog.Find(s.deps().Registry, args.App)
	if !known {
		return appcatalogservice.OfferedResponse{Common: features.OK(), Offered: true}
	}
	if !p.Offerable() {
		// a library or the root tenant's app comes with others or the server
		return appcatalogservice.OfferedResponse{Common: features.OK()}
	}
	o, err := s.offers(args.Context())
	if err != nil {
		return appcatalogservice.OfferedResponse{Common: *internal(args.ServiceArgs, err)}
	}
	return appcatalogservice.OfferedResponse{Common: features.OK(), Offered: o.to(args.App, args.TenantID)}
}

// Includes tells whether a tenant has the use of an app, and by what.
func (s *service) Includes(args appcatalogservice.IncludesArgs) appcatalogservice.IncludesResponse {
	if f := mayAsk(args.ServiceArgs, args.TenantID); f != nil {
		return appcatalogservice.IncludesResponse{Common: *f}
	}
	reg := s.deps().Registry
	p, known := catalog.Find(reg, args.App)
	if !known {
		return appcatalogservice.IncludesResponse{Common: features.OK(), Included: true, By: appcatalogservice.ByTenant}
	}
	o, err := s.offers(args.Context())
	if err != nil {
		return appcatalogservice.IncludesResponse{Common: *internal(args.ServiceArgs, err)}
	}
	out := appcatalogservice.IncludesResponse{Common: features.OK()}
	take := func(app string) {
		if o.byHand(app, args.TenantID) {
			out.Included, out.By = true, appcatalogservice.ByOffer
		}
		if sub := o.paying(app, args.TenantID); sub != nil && (out.Paid == nil || sub.live() && !out.Included) {
			out.Paid = &sub.paid
			if sub.live() && !out.Included {
				out.Included, out.By = true, appcatalogservice.BySubscription
			}
		}
	}
	if p.Offerable() {
		take(args.App)
		return out
	}
	// a library is included by any app that needs it
	for _, over := range catalog.Packages.All(reg) {
		if over.Offerable() && out.By != appcatalogservice.ByOffer && catalog.Within(reg, over.ID)[args.App] {
			take(over.ID)
		}
	}
	return out
}
