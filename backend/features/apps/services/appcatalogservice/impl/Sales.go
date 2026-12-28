package impl

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s *service) now() time.Time {
	if f := s.deps().Now; f != nil {
		return f().UTC()
	}
	return time.Now().UTC()
}

// seller is the tenant that sells the applications, 0 for nobody.
func (s *service) seller(ctx context.Context) (uint64, error) {
	var row catalog.Seller
	err := s.db.WithContext(ctx).Where("name = ?", catalog.SalesID).Limit(1).Find(&row).Error
	return row.TenantID, err
}

// ofSeller is the seller's items' applications and its subscriptions, both
// empty with no seller.
func (s *service) ofSeller(ctx context.Context) (seller uint64, sales map[string]catalog.Sale, subs []catalog.Entitlement, err error) {
	sales = map[string]catalog.Sale{}
	if seller, err = s.seller(ctx); err != nil || seller == 0 {
		return
	}
	var rows []catalog.Sale
	if err = s.db.WithContext(ctx).Where("seller_id = ?", seller).Find(&rows).Error; err != nil {
		return
	}
	for _, r := range rows {
		sales[r.Item] = r
	}
	err = s.db.WithContext(ctx).Where("seller_id = ?", seller).Order("id").Find(&subs).Error
	return
}

// paidFor is the subscription as it stands now, for an application.
func (s *service) paidFor(e catalog.Entitlement, app string, now time.Time) appcatalogservice.Paid {
	standing, until := e.Standing(now)
	with := app
	if p, ok := catalog.Find(s.deps().Registry, app); ok {
		with = p.Title
	}
	return appcatalogservice.Paid{With: with, Standing: standing, Until: until, Ends: e.Ends}
}

// sold are the subscriptions that say something of a tenant: joined to
// one, for an application, and paid at least once; those that only add
// people are apart.
func (s *service) sold(ctx context.Context) (main, extra []sold, err error) {
	_, sales, subs, err := s.ofSeller(ctx)
	if err != nil {
		return nil, nil, err
	}
	now := s.now()
	for _, e := range subs {
		sale := sales[e.Item]
		app := sale.AppID
		if e.TenantID == 0 || app == "" || e.OpenedAt == nil {
			continue
		}
		x := sold{Entitlement: e, app: app, paid: s.paidFor(e, app, now), people: sale.Seats * max(e.Quantity, 1)}
		if sale.Extra {
			x.people = max(e.Quantity, 1)
			extra = append(extra, x)
			continue
		}
		main = append(main, x)
	}
	return main, extra, nil
}

// Sales is who sells, what, and to whom.
func (s *service) Sales(args appcatalogservice.SalesArgs) appcatalogservice.SalesResponse {
	if f := check(args.ServiceArgs, "appCatalog.offer", "app"); f != nil {
		return appcatalogservice.SalesResponse{Common: *f}
	}
	ctx := args.Context()
	seller, sales, subs, err := s.ofSeller(ctx)
	if err != nil {
		return appcatalogservice.SalesResponse{Common: *internal(args.ServiceArgs, err)}
	}
	out := appcatalogservice.SalesResponse{Common: features.OK(), Seller: seller, Items: []appcatalogservice.SaleItem{}, Subscriptions: []appcatalogservice.Subscription{}}
	if seller == 0 {
		return out
	}
	names := map[string]string{}
	customers := map[string]string{}
	if read := s.deps().Selling; read != nil {
		items, who, err := read(ctx, seller)
		if err != nil {
			log.With("seller", seller).Warn(ctx, "the seller's subscription items cannot be read: %v", err)
			out.Problem = "Its subscription items cannot be read. Is Billing installed there?"
		}
		for _, it := range items {
			sale := sales[it.Item]
			it.App, it.Seats, it.Extra = sale.AppID, sale.Seats, sale.Extra
			names[it.Item] = it.Name
			out.Items = append(out.Items, it)
		}
		customers = who
	}
	// one joined before and no longer offered there is still shown, so that
	// it can be taken away
	for item, sale := range sales {
		if _, ok := names[item]; !ok {
			out.Items = append(out.Items, appcatalogservice.SaleItem{Item: item, Name: item, App: sale.AppID, Seats: sale.Seats, Extra: sale.Extra})
		}
	}
	slices.SortFunc(out.Items, func(a, b appcatalogservice.SaleItem) int {
		return strings.Compare(strings.ToLower(a.Name)+a.Item, strings.ToLower(b.Name)+b.Item)
	})
	or := func(name, id string) string {
		if name == "" {
			return id
		}
		return name
	}
	now := s.now()
	for _, e := range subs {
		out.Subscriptions = append(out.Subscriptions, appcatalogservice.Subscription{Subscription: e.Subscription, Customer: or(customers[e.Customer], e.Customer),
			Item: or(names[e.Item], e.Item), App: sales[e.Item].AppID, TenantID: e.TenantID, Status: e.Status, Paid: s.paidFor(e, sales[e.Item].AppID, now)})
	}
	slices.SortStableFunc(out.Subscriptions, func(a, b appcatalogservice.Subscription) int {
		// those waiting for a tenant first
		if w := boolInt(a.TenantID != 0) - boolInt(b.TenantID != 0); w != 0 {
			return w
		}
		return strings.Compare(strings.ToLower(a.Customer), strings.ToLower(b.Customer))
	})
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SetSeller names the tenant whose Billing sells applications.
func (s *service) SetSeller(args appcatalogservice.SetSellerArgs) appcatalogservice.SetSellerResponse {
	if f := check(args.ServiceArgs, "appCatalog.offer", "app"); f != nil {
		return appcatalogservice.SetSellerResponse{Common: *f}
	}
	if args.TenantID != 0 {
		if f := s.tenant(args.ServiceArgs, args.TenantID); f != nil {
			return appcatalogservice.SetSellerResponse{Common: *f}
		}
	}
	row := catalog.Seller{Name: catalog.SalesID, TenantID: args.TenantID, SetBy: args.Principal.UserID}
	if err := s.db.WithContext(args.Context()).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "name"}}, DoUpdates: clause.AssignmentColumns([]string{"tenant_id", "set_by", "updated_at"})}).Create(&row).Error; err != nil {
		return appcatalogservice.SetSellerResponse{Common: *internal(args.ServiceArgs, err)}
	}
	s.audit(args.ServiceArgs, "seller", args.TenantID, "sales", "")
	s.changed()
	return appcatalogservice.SetSellerResponse{Common: features.OK()}
}

// needsSeller is the seller, or a refusal when there is none.
func (s *service) needsSeller(args features.ServiceArgs) (uint64, *features.ServiceResponse) {
	seller, err := s.seller(args.Context())
	if err != nil {
		return 0, internal(args, err)
	}
	if seller == 0 {
		return 0, fail(args, http.StatusConflict, "no_seller", "choose the tenant that sells the applications first")
	}
	return seller, nil
}

// SetSale says which application an item pays for.
func (s *service) SetSale(args appcatalogservice.SetSaleArgs) appcatalogservice.SetSaleResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.SetSaleResponse {
		return appcatalogservice.SetSaleResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "appCatalog.offer", "app"); f != nil {
		return refuse(f)
	}
	seller, f := s.needsSeller(args.ServiceArgs)
	if f != nil {
		return refuse(f)
	}
	if args.Item == "" {
		return refuse(fail(args.ServiceArgs, http.StatusBadRequest, "bad_item", "name the item"))
	}
	if args.Seats < 0 {
		return refuse(fail(args.ServiceArgs, http.StatusBadRequest, "bad_seats", "say how many people it includes, or 0 for as many as there are"))
	}
	if args.Extra {
		args.Seats = 0
	}
	gdb := s.db.WithContext(args.Context())
	var err error
	if args.App == "" {
		err = gdb.Where("seller_id = ? AND item = ?", seller, args.Item).Delete(&catalog.Sale{}).Error
	} else {
		if _, f := s.pkg(args.ServiceArgs, args.App); f != nil {
			return refuse(f)
		}
		row := catalog.Sale{SellerID: seller, Item: args.Item, AppID: args.App, Seats: args.Seats, Extra: args.Extra, SetBy: args.Principal.UserID}
		err = gdb.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "seller_id"}, {Name: "item"}}, DoUpdates: clause.AssignmentColumns([]string{"app_id", "seats", "extra", "set_by", "updated_at"})}).Create(&row).Error
	}
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	s.audit(args.ServiceArgs, "sale", 0, args.App, "item "+args.Item)
	s.changed()
	return appcatalogservice.SetSaleResponse{Common: features.OK()}
}

// JoinSubscription says which tenant a subscription is for.
func (s *service) JoinSubscription(args appcatalogservice.JoinSubscriptionArgs) appcatalogservice.JoinSubscriptionResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.JoinSubscriptionResponse {
		return appcatalogservice.JoinSubscriptionResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "appCatalog.offer", "app"); f != nil {
		return refuse(f)
	}
	seller, f := s.needsSeller(args.ServiceArgs)
	if f != nil {
		return refuse(f)
	}
	if args.TenantID != 0 {
		if f := s.tenant(args.ServiceArgs, args.TenantID); f != nil {
			return refuse(f)
		}
	}
	var app string
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		var e catalog.Entitlement
		if err := tx.Where("seller_id = ? AND subscription = ?", seller, args.Subscription).Limit(1).Find(&e).Error; err != nil {
			return err
		}
		if e.ID == 0 {
			return gorm.ErrRecordNotFound
		}
		to := map[string]any{"tenant_id": args.TenantID, "joined_by": args.Principal.UserID, "told": ""}
		if err := tx.Model(&catalog.Entitlement{}).Where("id = ?", e.ID).Updates(to).Error; err != nil {
			return err
		}
		app = e.Subscription
		if args.TenantID == 0 || e.Customer == "" {
			return nil
		}
		return tx.Model(&catalog.Entitlement{}).Where("seller_id = ? AND customer = ? AND tenant_id = 0", seller, e.Customer).Updates(to).Error
	})
	if err == gorm.ErrRecordNotFound {
		return refuse(fail(args.ServiceArgs, http.StatusNotFound, "subscription_not_found", "there is no such subscription"))
	}
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	s.audit(args.ServiceArgs, "subscription", args.TenantID, "sales", app+" for tenant "+strconv.FormatUint(args.TenantID, 10))
	s.changed()
	return appcatalogservice.JoinSubscriptionResponse{Common: features.OK()}
}
