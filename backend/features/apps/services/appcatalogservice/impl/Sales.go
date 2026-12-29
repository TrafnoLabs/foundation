package impl

import (
	"cmp"
	"context"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	"github.com/SgtFlame/foundation/backend/features/identity"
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
	return appcatalogservice.Paid{With: with, Standing: standing, Until: until, Ends: e.Ends, Trial: e.Status == "trialing" || e.TrialOver}
}

// sold are the subscriptions that say something of a tenant: joined to
// one, for an application or its members' seats, and paid at least once;
// those that only add people are apart.
func (s *service) sold(ctx context.Context) (main, extra []sold, err error) {
	_, sales, subs, err := s.ofSeller(ctx)
	if err != nil {
		return nil, nil, err
	}
	// one a person pays for in a personal tenant is theirs: whether the
	// tenant has the plan is Covered's to say (forge 79b-3)
	theirs, err := s.personalTenants(ctx, subs)
	if err != nil {
		return nil, nil, err
	}
	now := s.now()
	for _, e := range subs {
		sale := sales[e.Item]
		app := sale.AppID
		if sale.Plan && e.UserID != 0 && theirs[e.TenantID] {
			continue
		}
		if e.TenantID == 0 || app == "" && !sale.Members || e.OpenedAt == nil {
			continue
		}
		x := sold{Entitlement: e, app: app, members: sale.Members, paid: s.paidFor(e, app, now), people: sale.Seats * max(e.Quantity, 1)}
		if sale.Extra {
			x.people = max(e.Quantity, 1)
			extra = append(extra, x)
			continue
		}
		main = append(main, x)
	}
	return main, extra, nil
}

// personalTenants are those of people's own subscriptions that are personal
// tenants.
func (s *service) personalTenants(ctx context.Context, subs []catalog.Entitlement) (map[uint64]bool, error) {
	out := map[uint64]bool{}
	var in, ids []uint64
	for _, e := range subs {
		if e.UserID != 0 && e.TenantID != 0 {
			in = append(in, e.TenantID)
		}
	}
	if len(in) == 0 {
		return out, nil
	}
	err := s.db.WithContext(ctx).Model(&identity.Tenant{}).Where("id IN ? AND kind = ?", in, identity.TenantPersonal).Pluck("id", &ids).Error
	for _, id := range ids {
		out[id] = true
	}
	return out, err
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
	var shop appcatalogservice.Shop
	if read := s.deps().Selling; read != nil {
		shop, err = read(ctx, seller)
		if err != nil {
			log.With("seller", seller).Warn(ctx, "the seller's subscription items cannot be read: %v", err)
			out.Problem = "Its subscription items cannot be read. Is Billing installed there?"
		}
		for _, it := range shop.Items {
			sale := sales[it.Item]
			said(&it, sale)
			names[it.Item] = it.Name
			out.Items = append(out.Items, it)
		}
	}
	out.Discounts, out.Currency, out.Manages = shop.Discounts, shop.Currency, shop.Manages
	if out.Discounts == nil {
		out.Discounts = []appcatalogservice.Discount{}
	}
	// one joined before and no longer offered there is still shown, so that
	// it can be taken away
	for item, sale := range sales {
		if _, ok := names[item]; !ok {
			it := appcatalogservice.SaleItem{Item: item, Name: item}
			said(&it, sale)
			out.Items = append(out.Items, it)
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
		sale := sales[e.Item]
		x := appcatalogservice.Subscription{Subscription: e.Subscription, Customer: or(shop.Customers[e.Customer], e.Customer), CustomerID: e.Customer,
			Item: or(names[e.Item], e.Item), ItemID: e.Item, App: sale.AppID, TenantID: e.TenantID, Status: e.Status, Paid: s.paidFor(e, sale.AppID, now),
			Quantity: max(e.Quantity, 1), Extra: sale.Extra}
		if !sale.Extra {
			x.People = sale.Seats * x.Quantity
		}
		b := shop.Bills[e.Subscription]
		x.Rate, x.Interval = b.Rate, b.Interval
		if b.Discount != "" && (b.DiscountUntil.IsZero() || now.Before(b.DiscountUntil)) {
			x.Discount, x.DiscountName, x.DiscountOff, x.DiscountUntil = b.Discount, b.DiscountName, b.DiscountOff, b.DiscountUntil
		}
		x.NextDiscount = b.NextDiscount
		if e.NextItem != "" {
			x.Next = or(names[e.NextItem], e.NextItem)
		}
		x.Monthly = monthly(x)
		out.Subscriptions = append(out.Subscriptions, x)
	}
	if out.Named, err = s.namedOfAll(ctx, out.Subscriptions); err != nil {
		return appcatalogservice.SalesResponse{Common: *internal(args.ServiceArgs, err)}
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

// said puts what was said of an item on it.
func said(it *appcatalogservice.SaleItem, sale catalog.Sale) {
	it.App, it.Seats, it.Extra, it.Members = sale.AppID, sale.Seats, sale.Extra, sale.Members
	it.Plan, it.SignUp, it.Trial, it.Preset = sale.Plan, sale.SignUp, sale.Trial, sale.Preset
}

// SignUpOffers is what the public sign-up page offers now.
func (s *service) SignUpOffers(args appcatalogservice.SignUpOffersArgs) appcatalogservice.SignUpOffersResponse {
	if f := onlyServer(args.ServiceArgs); f != nil {
		return appcatalogservice.SignUpOffersResponse{Common: *f}
	}
	ctx := args.Context()
	out := appcatalogservice.SignUpOffersResponse{Common: features.OK()}
	seller, sales, _, err := s.ofSeller(ctx)
	read := s.deps().Selling
	if err != nil {
		return appcatalogservice.SignUpOffersResponse{Common: *internal(args.ServiceArgs, err)}
	}
	if seller == 0 || read == nil || !slices.ContainsFunc(slices.Collect(maps.Values(sales)), func(x catalog.Sale) bool { return x.SignUp }) {
		return out
	}
	shop, err := read(ctx, seller)
	if err != nil {
		return appcatalogservice.SignUpOffersResponse{Common: *internal(args.ServiceArgs, err)}
	}
	out.Seller, out.Currency = seller, cmp.Or(shop.Currency, "usd") // Billing's own default
	for _, it := range shop.Items {
		sale := sales[it.Item]
		if !sale.SignUp || it.Ended || it.Interval != "month" && it.Interval != "year" {
			continue
		}
		said(&it, sale)
		if it.Plan {
			out.Plans = append(out.Plans, it)
			continue
		}
		p, ok := catalog.Find(s.deps().Registry, it.App)
		if !ok {
			continue
		}
		i := slices.IndexFunc(out.Offers, func(o appcatalogservice.SignUpOffer) bool { return o.App == it.App })
		if i < 0 {
			o := appcatalogservice.SignUpOffer{App: p.ID, Name: p.Title, Description: p.Description}
			for _, id := range p.Requires {
				if q, ok := catalog.Find(s.deps().Registry, id); ok && q.Kind == catalog.KindApp {
					o.Holds = append(o.Holds, q.Title)
				}
			}
			i, out.Offers = len(out.Offers), append(out.Offers, o)
		}
		out.Offers[i].Items = append(out.Offers[i].Items, it)
	}
	each := func(items []appcatalogservice.SaleItem) { // by the month first, then the cheapest
		slices.SortFunc(items, func(a, b appcatalogservice.SaleItem) int {
			if a.Interval != b.Interval {
				return strings.Compare(a.Interval, b.Interval)
			}
			return cheaper(a, b)
		})
	}
	each(out.Plans)
	for _, o := range out.Offers {
		each(o.Items)
	}
	slices.SortStableFunc(out.Offers, func(a, b appcatalogservice.SignUpOffer) int { return cheaper(a.Items[0], b.Items[0]) })
	return out
}

func cheaper(a, b appcatalogservice.SaleItem) int {
	x, ex := decimal.Parse(a.Rate)
	y, ey := decimal.Parse(b.Rate)
	if ex != nil || ey != nil {
		return strings.Compare(a.Item, b.Item)
	}
	return cmp.Or(x.Cmp(y), strings.Compare(a.Item, b.Item))
}

// monthly is what a subscription brings a month, in cents.
func monthly(x appcatalogservice.Subscription) int64 {
	rate, err := decimal.Parse(x.Rate)
	if x.Status != "active" || err != nil || x.Rate == "" {
		return 0
	}
	cents := rate.Mul(rate, big.NewRat(int64(x.Quantity)*int64(100-x.DiscountOff), 1)) // a hundred cents, a hundred percent
	if x.Interval == "year" {
		cents.Quo(cents, big.NewRat(12, 1))
	}
	return decimal.Round(cents, 0, decimal.HalfUp).Num().Int64()
}

// namedOfAll is how many people each subscriber named for the applications
// that have named users, of those its subscriptions are for.
func (s *service) namedOfAll(ctx context.Context, subs []appcatalogservice.Subscription) ([]appcatalogservice.NamedOf, error) {
	out := []appcatalogservice.NamedOf{}
	o, err := s.offers(ctx)
	if err != nil {
		return nil, err
	}
	for _, app := range authz.SeatApps(s.deps().Registry) {
		name := app
		if p, ok := catalog.Find(s.deps().Registry, app); ok {
			name = p.Title
		}
		seen := map[uint64]bool{}
		for _, x := range subs {
			if x.TenantID == 0 || seen[x.TenantID] || o.paying(app, x.TenantID) == nil {
				continue
			}
			seen[x.TenantID] = true
			now, err := s.seats(ctx, o, x.TenantID, app)
			if err != nil {
				return nil, err
			}
			out = append(out, appcatalogservice.NamedOf{TenantID: x.TenantID, App: app, Name: name, Named: len(now.Users), Limit: now.Limit})
		}
	}
	return out, nil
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
	if args.Members && args.Plan {
		return refuse(fail(args.ServiceArgs, http.StatusBadRequest, "bad_sale", "a person's own plan holds no seat of a tenant: it is one or the other"))
	}
	if args.Members {
		if args.App == "" { // there is nothing for it to add to
			args.Extra, args.SignUp = false, false
		}
		if !args.Extra {
			args.Seats = max(args.Seats, 1)
		}
	}
	if args.Extra && (args.Plan || args.SignUp) {
		return refuse(fail(args.ServiceArgs, http.StatusBadRequest, "bad_sale", "an item that only adds people to another subscription cannot be signed up for by itself"))
	}
	if !args.SignUp || args.Plan { // a person's plan has no trial of its own: beside a bundle it has the bundle's
		args.Trial = false
	}
	gdb := s.db.WithContext(args.Context())
	var err error
	if args.App == "" && !args.Plan && !args.Members {
		err = gdb.Where("seller_id = ? AND item = ?", seller, args.Item).Delete(&catalog.Sale{}).Error
	} else {
		if args.App != "" {
			if _, f := s.pkg(args.ServiceArgs, args.App); f != nil {
				return refuse(f)
			}
		}
		row := catalog.Sale{SellerID: seller, Item: args.Item, AppID: args.App, Seats: args.Seats, Extra: args.Extra, SetBy: args.Principal.UserID,
			Members: args.Members, Plan: args.Plan, SignUp: args.SignUp, Trial: args.Trial, Preset: args.Preset}
		err = gdb.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "seller_id"}, {Name: "item"}}, DoUpdates: clause.AssignmentColumns([]string{"app_id", "seats", "extra", "members", "plan", "sign_up", "trial", "preset", "set_by", "updated_at"})}).Create(&row).Error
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
