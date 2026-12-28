package impl

import (
	"net/http"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Offers lists every application that can be offered, by name.
func (s *service) Offers(args appcatalogservice.OffersArgs) appcatalogservice.OffersResponse {
	if f := check(args.ServiceArgs, "appCatalog.offer", "app"); f != nil {
		return appcatalogservice.OffersResponse{Common: *f}
	}
	o, err := s.offers(args.Context())
	if err != nil {
		return appcatalogservice.OffersResponse{Common: *internal(args.ServiceArgs, err)}
	}
	out := []appcatalogservice.OfferItem{}
	for _, p := range catalog.Packages.All(s.deps().Registry) {
		if !p.Offerable() {
			continue
		}
		item := appcatalogservice.OfferItem{App: p.ID, Name: p.Title, Description: p.Description, Icon: p.Icon, Kind: p.Kind, Audience: catalog.OfferNone, Tenants: []uint64{}, Paying: []uint64{},
			Named: s.hasNamed(p.ID)}
		if a := o.audience[p.ID]; a != "" {
			item.Audience = a
		}
		if item.Audience == catalog.OfferSelected {
			item.Tenants = append(item.Tenants, o.tenants[p.ID]...)
		}
		for _, sub := range o.sales {
			if p := o.paying(p.ID, sub.TenantID); p != nil && p.live() && !slices.Contains(item.Paying, sub.TenantID) {
				item.Paying = append(item.Paying, sub.TenantID)
			}
		}
		slices.Sort(item.Paying)
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, b appcatalogservice.OfferItem) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return appcatalogservice.OffersResponse{Common: features.OK(), Apps: out}
}

// SetOffer replaces who an application is offered to.
func (s *service) SetOffer(args appcatalogservice.SetOfferArgs) appcatalogservice.SetOfferResponse {
	if f := check(args.ServiceArgs, "appCatalog.offer", "app"); f != nil {
		return appcatalogservice.SetOfferResponse{Common: *f}
	}
	if _, f := s.pkg(args.ServiceArgs, args.App); f != nil {
		return appcatalogservice.SetOfferResponse{Common: *f}
	}
	var tenants []uint64
	switch args.Audience {
	case catalog.OfferNone, catalog.OfferAll:
	case catalog.OfferSelected:
		tenants = slices.Clone(args.Tenants)
		slices.Sort(tenants)
		tenants = slices.Compact(tenants)
		for _, t := range tenants {
			if f := s.tenant(args.ServiceArgs, t); f != nil {
				return appcatalogservice.SetOfferResponse{Common: *f}
			}
		}
	default:
		return appcatalogservice.SetOfferResponse{Common: *fail(args.ServiceArgs, http.StatusBadRequest, "bad_offer", "offer it to none, all or selected tenants, not %q", args.Audience)}
	}
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		return setOffer(tx, args.App, args.Audience, tenants, args.Principal.UserID)
	})
	if err != nil {
		return appcatalogservice.SetOfferResponse{Common: *internal(args.ServiceArgs, err)}
	}
	s.audit(args.ServiceArgs, "offer", 0, args.App, args.Audience)
	s.changed()
	return appcatalogservice.SetOfferResponse{Common: features.OK()}
}

// setOffer writes an app's audience and, for selected, its tenants.
func setOffer(tx *gorm.DB, app, audience string, tenants []uint64, by uint64) error {
	row := catalog.Offer{AppID: app, Audience: audience, SetBy: by}
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "app_id"}}, DoUpdates: clause.AssignmentColumns([]string{"audience", "set_by", "updated_at"})}).Create(&row).Error; err != nil {
		return err
	}
	if err := tx.Where("app_id = ?", app).Delete(&catalog.OfferTenant{}).Error; err != nil {
		return err
	}
	for _, t := range tenants {
		if err := tx.Create(&catalog.OfferTenant{AppID: app, TenantID: t}).Error; err != nil {
			return err
		}
	}
	return nil
}

// offerTo adds a tenant to an app's selected ones; one offered to all has
// it already.
func offerTo(tx *gorm.DB, app string, tenant, by uint64) error {
	var row catalog.Offer
	if err := tx.Where("app_id = ?", app).Limit(1).Find(&row).Error; err != nil || row.Audience == catalog.OfferAll {
		return err
	}
	if row.Audience != catalog.OfferSelected {
		return setOffer(tx, app, catalog.OfferSelected, []uint64{tenant}, by)
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&catalog.OfferTenant{AppID: app, TenantID: tenant}).Error
}

// OfferTenant offers an application to one tenant, or withdraws it there.
func (s *service) OfferTenant(args appcatalogservice.OfferTenantArgs) appcatalogservice.OfferTenantResponse {
	if f := check(args.ServiceArgs, "appCatalog.offer", "app"); f != nil {
		return appcatalogservice.OfferTenantResponse{Common: *f}
	}
	if _, f := s.pkg(args.ServiceArgs, args.App); f != nil {
		return appcatalogservice.OfferTenantResponse{Common: *f}
	}
	if f := s.tenant(args.ServiceArgs, args.TenantID); f != nil {
		return appcatalogservice.OfferTenantResponse{Common: *f}
	}
	o, err := s.offers(args.Context())
	if err != nil {
		return appcatalogservice.OfferTenantResponse{Common: *internal(args.ServiceArgs, err)}
	}
	if !args.Offered && o.audience[args.App] == catalog.OfferAll {
		return appcatalogservice.OfferTenantResponse{Common: *fail(args.ServiceArgs, http.StatusConflict, "offered_to_all", "it is offered to all tenants: choose selected tenants in Administration › Application catalog first")}
	}
	err = s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		if args.Offered {
			return offerTo(tx, args.App, args.TenantID, args.Principal.UserID)
		}
		return tx.Where("app_id = ? AND tenant_id = ?", args.App, args.TenantID).Delete(&catalog.OfferTenant{}).Error
	})
	if err != nil {
		return appcatalogservice.OfferTenantResponse{Common: *internal(args.ServiceArgs, err)}
	}
	kind := "offer"
	if !args.Offered {
		kind = "withdraw"
	}
	s.audit(args.ServiceArgs, kind, args.TenantID, args.App, "")
	s.changed()
	return appcatalogservice.OfferTenantResponse{Common: features.OK()}
}

// Seeded records what seeding did.
func (s *service) Seeded(args appcatalogservice.SeededArgs) appcatalogservice.SeededResponse {
	if args.Principal.Kind != features.PrincipalService {
		return appcatalogservice.SeededResponse{Common: *fail(args.ServiceArgs, http.StatusForbidden, "services_only", "only the server records what it seeded")}
	}
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		for _, app := range args.Apps {
			p, ok := catalog.Find(s.deps().Registry, app)
			if !ok {
				continue
			}
			if err := copied(tx, app, args.TenantID, p.Digest); err != nil {
				return err
			}
			if args.Offer && p.Offerable() {
				if err := offerTo(tx, app, args.TenantID, args.Principal.UserID); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return appcatalogservice.SeededResponse{Common: *internal(args.ServiceArgs, err)}
	}
	s.changed()
	return appcatalogservice.SeededResponse{Common: features.OK()}
}

// copied records the digest a tenant's app was taken to.
func copied(tx *gorm.DB, app string, tenant uint64, digest string) error {
	row := catalog.Copy{AppID: app, TenantID: tenant, Digest: digest}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "app_id"}, {Name: "tenant_id"}}, DoUpdates: clause.AssignmentColumns([]string{"digest", "updated_at"})}).Create(&row).Error
}
