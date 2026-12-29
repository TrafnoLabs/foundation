package impl

import (
	"context"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	"gorm.io/gorm"
)

// Seats for a tenant's members (forge 79b-1, documentation/MultiTenant.md ›
// Built in forge 79b-1). How many there are is SeatsOf's to say, and
// who may come in identity's; this is adding one.

// SeatsOf are the seats the tenant's subscriptions hold at now, read inside
// tx. One that stopped holds its seats through its grace, as it holds its
// applications, and none after: the tenant is limited still, at what the
// others hold.
func SeatsOf(tx *gorm.DB, tenant uint64, now time.Time) (out catalog.TenantSeats, err error) {
	if tenant == 0 {
		return out, nil
	}
	q := func() *gorm.DB { return tx.Session(&gorm.Session{NewDB: true}) }
	var seller catalog.Seller
	if err := q().Where("name = ?", catalog.SalesID).Limit(1).Find(&seller).Error; err != nil || seller.TenantID == 0 {
		return out, err
	}
	var sales []catalog.Sale
	if err := q().Where("seller_id = ? AND members = ?", seller.TenantID, true).Find(&sales).Error; err != nil || len(sales) == 0 {
		return out, err
	}
	of := map[string]catalog.Sale{}
	items := make([]string, 0, len(sales))
	for _, s := range sales {
		of[s.Item] = s
		items = append(items, s.Item)
	}
	var subs []catalog.Entitlement
	// one for a person (UserID) is theirs, not a seat of the tenant's
	if err := q().Where("seller_id = ? AND tenant_id = ? AND user_id = 0 AND opened_at IS NOT NULL AND item IN ?", seller.TenantID, tenant, items).Find(&subs).Error; err != nil {
		return out, err
	}
	for _, e := range subs {
		out.Limited = true
		if standing, _ := e.Standing(now); standing != catalog.StandingPaid && standing != catalog.StandingGrace {
			continue
		}
		n := of[e.Item].Holds(e.Quantity)
		out.Total += n
		if e.Status != "trialing" {
			out.Paid += n
		}
	}
	return out, nil
}

// oneMore is how one more seat is added: to the subscription sub, or, for
// one with none to add to, by subscribing to item.
type oneMore struct {
	price appcatalogservice.SeatPriceResponse
	sub   sold
	item  string
}

// seatPrice works out what one more seat costs the tenant.
func (s *service) seatPrice(ctx context.Context, tenant uint64) (oneMore, error) {
	out := oneMore{price: appcatalogservice.SeatPriceResponse{Common: features.OK()}}
	p := &out.price
	now := s.now()
	seats, err := SeatsOf(s.db.WithContext(ctx), tenant, now)
	if err != nil || !seats.Limited {
		return out, err
	}
	p.Limited, p.Seats = true, seats.Total
	seller, sales, _, err := s.ofSeller(ctx)
	if err != nil {
		return out, err
	}
	main, extra, err := s.sold(ctx)
	if err != nil {
		return out, err
	}
	// the ones that can take one more: those whose every one is a seat
	var ones []sold
	for _, x := range slices.Concat(main, extra) {
		if x.TenantID != tenant || x.UserID != 0 || !x.members {
			continue
		}
		if x.StoppedAt != nil && p.Unpaid == "" {
			p.Unpaid = x.Subscription
		}
		if x.paid.Standing == catalog.StandingPaid && sales[x.Item].Holds(1) == 1 {
			ones = append(ones, x)
		}
	}
	if p.Unpaid != "" && len(ones) == 0 {
		p.Why = "The subscription that pays for the people here is not paid. Pay it first"
		return out, nil
	}
	p.Unpaid = ""
	read := s.deps().Selling
	if read == nil || s.deps().Billing == nil {
		p.Why = "A seat cannot be added here. Ask whoever sold you the subscription"
		return out, nil
	}
	shop, err := read(ctx, seller)
	if err != nil {
		return out, err
	}
	items := map[string]appcatalogservice.SaleItem{}
	for _, it := range shop.Items {
		items[it.Item] = it
	}
	p.Currency = shop.Currency
	least := new(big.Rat)
	cheaper := func(rate, interval string) bool {
		n, err := decimal.Parse(rate)
		if err != nil || rate == "" {
			return false
		}
		if interval == "year" {
			n.Quo(n, big.NewRat(12, 1))
		}
		if p.Can && n.Cmp(least) >= 0 {
			return false
		}
		least = n
		return true
	}
	for _, x := range ones {
		b, it := shop.Bills[x.Subscription], items[x.Item]
		if !shop.Manages || !cheaper(b.Rate, b.Interval) {
			continue
		}
		out.sub, p.Can, p.Item, p.Rate, p.Interval, p.Trial = x, true, it.Name, b.Rate, b.Interval, x.Status == "trialing"
		p.DiscountOff = 0
		if b.Discount != "" && (b.DiscountUntil.IsZero() || now.Before(b.DiscountUntil)) {
			p.DiscountOff, p.DiscountUntil = b.DiscountOff, b.DiscountUntil
		}
	}
	if p.Can {
		return out, nil
	}
	for _, it := range shop.Items {
		sale := sales[it.Item]
		if it.Ended || sale.Extra || sale.Holds(1) != 1 || !cheaper(it.Rate, it.Interval) {
			continue
		}
		out.item, p.Can, p.Link, p.Item, p.Rate, p.Interval = it.Item, true, true, it.Name, it.Rate, it.Interval
	}
	if !p.Can {
		p.Why = "No single seat is sold for this subscription. Ask whoever sold it to you"
	}
	return out, nil
}

// SeatPrice is what one more seat costs the tenant.
func (s *service) SeatPrice(args appcatalogservice.SeatPriceArgs) appcatalogservice.SeatPriceResponse {
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return appcatalogservice.SeatPriceResponse{Common: *f}
	}
	one, err := s.seatPrice(args.Context(), args.TenantID)
	if err != nil {
		return appcatalogservice.SeatPriceResponse{Common: *internal(args.ServiceArgs, err)}
	}
	return one.price
}

// AddSeat adds one.
func (s *service) AddSeat(args appcatalogservice.AddSeatArgs) appcatalogservice.AddSeatResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.AddSeatResponse {
		return appcatalogservice.AddSeatResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return refuse(f)
	}
	defer s.lock(args.TenantID)()
	ctx := args.Context()
	one, err := s.seatPrice(ctx, args.TenantID)
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	switch p := one.price; {
	case !p.Limited:
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "no_seats", "this tenant takes as many people as it likes"))
	case !p.Can:
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "no_seat_sold", "%s", p.Why))
	case p.Seats != args.Seats:
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "seats_changed", "somebody changed the seats meanwhile: there are %d now", p.Seats))
	case p.Link:
		seller, f := s.needsSeller(args.ServiceArgs)
		if f != nil {
			return refuse(f)
		}
		r := s.subscribeLink(appcatalogservice.SubscribeLinkArgs{ServiceArgs: args.ServiceArgs, TenantID: args.TenantID, Item: one.item}, seller)
		return appcatalogservice.AddSeatResponse{Common: r.Common, Seats: p.Seats, URL: r.URL}
	}
	had := max(one.sub.Quantity, 1)
	if _, _, f := s.billing(args.ServiceArgs, "fn-billing-changeSubscription", map[string]any{"subscription": one.sub.Subscription, "quantity": had + 1, "ends": "", "discount": ""}); f != nil {
		return refuse(f)
	}
	// Stripe has it now, so the seat is there now; its event says the same
	// a moment later. Another process that was quicker, or that event, has
	// written it already
	if err := s.db.WithContext(ctx).Model(&catalog.Entitlement{}).Where("id = ? AND quantity = ?", one.sub.ID, one.sub.Quantity).Update("quantity", had+1).Error; err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	s.audit(args.ServiceArgs, "subscription", args.TenantID, "sales", one.sub.Subscription+" for "+strconv.Itoa(had+1)+", a seat more")
	s.changed()
	seats, err := SeatsOf(s.db.WithContext(ctx), args.TenantID, s.now())
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	return appcatalogservice.AddSeatResponse{Common: features.OK(), Seats: seats.Total}
}
