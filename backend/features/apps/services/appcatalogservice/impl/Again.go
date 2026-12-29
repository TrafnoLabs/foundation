package impl

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	"github.com/SgtFlame/foundation/backend/features/payments"
)

// Subscribing again to what ended (forge 88k-4b, documentation/SignUp.md):
// a bundle and the plan charged beside it ended together, and come back
// together on the card its customer gave.

const (
	// endedWith is how far apart two subscriptions end that ended together.
	endedWith = 48 * time.Hour
	// tryFor is how long one try is the same try, which charges once
	// however often it is asked: Stripe keeps a key for a day.
	tryFor = 23 * time.Hour
)

func over(e catalog.Entitlement) bool {
	return e.Status == "canceled" || e.Status == "incompleteExpired"
}

// again is what is subscribed to again.
type again struct {
	seller uint64
	first  catalog.Entitlement // the one asked about, whose card is charged
	subs   []catalog.Entitlement
	items  map[string]appcatalogservice.SaleItem
	offer  appcatalogservice.Again
}

// ended finds what ended together with a tenant's subscription and is not
// subscribed to again yet, the bundle first.
func (s *service) ended(args features.ServiceArgs, tenant uint64, subscription string) (a again, f *features.ServiceResponse) {
	ctx := args.Context()
	seller, sales, all, err := s.ofSeller(ctx)
	if err != nil {
		return a, internal(args, err)
	}
	// what somebody pays for themselves in a personal tenant is for them
	// alone to begin again, by paying anew (forge 79b-3)
	theirs, err := s.personalTenants(ctx, all)
	if err != nil {
		return a, internal(args, err)
	}
	all = slices.DeleteFunc(all, func(e catalog.Entitlement) bool {
		return e.TenantID != tenant || tenant == 0 || e.UserID != 0 && theirs[tenant]
	})
	i := slices.IndexFunc(all, func(e catalog.Entitlement) bool { return e.Subscription == subscription })
	if i < 0 {
		return a, fail(args, http.StatusNotFound, "subscription_not_found", "there is no such subscription")
	}
	a.seller, a.first = seller, all[i]
	if !over(a.first) {
		return a, fail(args, http.StatusConflict, "not_ended", "this subscription has not ended: pay what is open on it instead")
	}
	slices.Reverse(all) // the newest first
	for _, e := range all {
		same := func(x catalog.Entitlement) bool { return x.Item == e.Item && x.UserID == e.UserID }
		if !over(e) || e.ID != a.first.ID && (e.StoppedAt == nil || a.first.StoppedAt == nil || e.StoppedAt.Sub(*a.first.StoppedAt).Abs() > endedWith) ||
			slices.ContainsFunc(a.subs, same) || slices.ContainsFunc(all, func(x catalog.Entitlement) bool { return same(x) && !over(x) }) {
			continue
		}
		if _, sold := sales[e.Item]; !sold && e.ID != a.first.ID {
			continue
		}
		if member := s.deps().Member; e.UserID != 0 && member != nil {
			is, err := member(ctx, tenant, e.UserID)
			if err != nil {
				return a, internal(args, err)
			}
			if !is { // they have left
				continue
			}
		}
		a.subs = append(a.subs, e)
	}
	if len(a.subs) == 0 {
		return a, fail(args, http.StatusConflict, "subscribed_already", "this is subscribed to again already. If the page does not show it in a minute, write to whoever sold you the subscription")
	}
	rank := func(e catalog.Entitlement) int { return 2*boolInt(e.ID != a.first.ID) + boolInt(sales[e.Item].Plan) }
	slices.SortStableFunc(a.subs, func(x, y catalog.Entitlement) int { return rank(x) - rank(y) })
	return a, s.offerAgain(args, sales, &a)
}

// offerAgain works out what they cost today.
func (s *service) offerAgain(args features.ServiceArgs, sales map[string]catalog.Sale, a *again) *features.ServiceResponse {
	read := s.deps().Selling
	if read == nil {
		return fail(args, http.StatusConflict, "no_billing", "the seller has no Billing here")
	}
	shop, err := read(args.Context(), a.seller)
	if err != nil {
		return internal(args, err)
	}
	a.items, a.offer = map[string]appcatalogservice.SaleItem{}, appcatalogservice.Again{Currency: cmp.Or(shop.Currency, "usd")}
	total := new(big.Rat)
	for _, e := range a.subs {
		i := slices.IndexFunc(shop.Items, func(x appcatalogservice.SaleItem) bool { return x.Item == e.Item })
		_, sold := sales[e.Item]
		if i < 0 || shop.Items[i].Ended || !sold {
			return fail(args, http.StatusConflict, "not_sold", "this is not sold any more. Write to whoever sold you the subscription")
		}
		it := shop.Items[i]
		rate, err := decimal.Parse(it.Rate)
		if err != nil || it.Rate == "" {
			return internal(args, log.Errorf("item %s has no price", e.Item))
		}
		rate.Mul(rate, big.NewRat(int64(max(e.Quantity, 1)), 1))
		total.Add(total, rate)
		a.items[e.Item] = it
		a.offer.Charges = append(a.offer.Charges, appcatalogservice.Charge{Name: it.Name, Amount: decimal.String(rate, 2), Interval: it.Interval})
	}
	a.offer.Total = decimal.String(total, 2)
	return nil
}

// Till reaches the seller's Stripe: its connection, Stripe's prices of the
// items by item, and any operation of payments.stripe@1.
type Till struct {
	Prices func(ctx context.Context, items []appcatalogservice.SaleItem) (connection string, prices map[string]string, err error)
	// Connection is the seller's Stripe, asked with an item sold there.
	Connection func(ctx context.Context, item string) (string, error)
	Stripe     func(ctx context.Context, seller uint64, connection, operation string, args any) (json.RawMessage, *connectors.Error)
}

func (t Till) subscription(ctx context.Context, seller uint64, connection, operation string, args any) (out payments.Subscription, no *connectors.Error) {
	raw, no := t.Stripe(ctx, seller, connection, operation, args)
	if no == nil {
		if err := json.Unmarshal(raw, &out); err != nil {
			no = connectors.Errorf(connectors.CodeUnavailable, "Stripe's answer cannot be read: %v", err)
		}
	}
	return out, no
}

// pays reads what is charged: the card the customer gave last.
func (s *service) pays(args features.ServiceArgs, a again) (connection string, prices map[string]string, was payments.Subscription, f *features.ServiceResponse) {
	till, away := s.deps().Till, "the payment service does not answer now, and nothing was charged. Try again in a few minutes"
	if till.Stripe == nil || till.Prices == nil {
		return "", nil, was, fail(args, http.StatusConflict, "no_billing", "nothing can be paid here")
	}
	items := make([]appcatalogservice.SaleItem, 0, len(a.items))
	for _, it := range a.items {
		items = append(items, it)
	}
	connection, prices, err := till.Prices(args.Context(), items)
	if err != nil {
		log.With("seller", a.seller).Error(args.Context(), err, "what ended cannot be subscribed to again")
		return "", nil, was, fail(args, http.StatusBadGateway, "till_away", "%s", away)
	}
	was, no := till.subscription(args.Context(), a.seller, connection, "subscription.get", map[string]any{"id": a.first.Subscription})
	if no != nil {
		log.With("subscription", a.first.Subscription).Error(args.Context(), no, "an ended subscription cannot be read")
		return "", nil, was, fail(args, http.StatusBadGateway, "till_away", "%s", away)
	}
	return connection, prices, was, nil
}

// Again tells what subscribing again to what ended costs, and on which card.
func (s *service) Again(args appcatalogservice.AgainArgs) appcatalogservice.AgainResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.AgainResponse {
		return appcatalogservice.AgainResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return refuse(f)
	}
	a, f := s.ended(args.ServiceArgs, args.TenantID, args.Subscription)
	if f != nil {
		return refuse(f)
	}
	_, _, was, f := s.pays(args.ServiceArgs, a)
	if f != nil {
		return refuse(f)
	}
	if was.PaymentMethod != "" {
		a.offer.Card = &appcatalogservice.Card{}
		if c := was.Card; c != nil {
			*a.offer.Card = appcatalogservice.Card{Brand: c.Brand, Last4: c.Last4}
		}
	}
	return appcatalogservice.AgainResponse{Common: features.OK(), Again: a.offer}
}

// StartAgain subscribes a tenant again to what ended together, on the card
// its customer gave. Only what the card pays is started. Asked again after
// no clear answer it charges once; after a refusal it is a new try.
func (s *service) StartAgain(args appcatalogservice.StartAgainArgs) appcatalogservice.StartAgainResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.StartAgainResponse {
		return appcatalogservice.StartAgainResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return refuse(f)
	}
	if args.Principal.Kind != features.PrincipalUser {
		return refuse(fail(args.ServiceArgs, http.StatusForbidden, "person_only", "only a person starts a subscription, since it charges a card"))
	}
	a, f := s.ended(args.ServiceArgs, args.TenantID, args.Subscription)
	if f != nil {
		return refuse(f)
	}
	if args.Total != a.offer.Total {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "offer_changed", "the price has changed since you looked. Read it again before you go on"))
	}
	connection, prices, was, f := s.pays(args.ServiceArgs, a)
	if f != nil {
		return refuse(f)
	}
	if was.PaymentMethod == "" {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "no_card", "there is no card to charge: give one first"))
	}
	var started []string
	for _, e := range a.subs {
		id, f := s.startOne(args, a, e, connection, prices[e.Item], was)
		if f != nil {
			if len(started) > 0 {
				f.Message = "Paid: " + strings.Join(started, ", ") + ". But not " + a.items[e.Item].Name + ": " + f.Message
			}
			return refuse(f)
		}
		started = append(started, a.items[e.Item].Name)
		s.audit(args.ServiceArgs, "subscription", args.TenantID, "sales", "subscribed again: "+id+" for "+e.Subscription)
	}
	return appcatalogservice.StartAgainResponse{Common: features.OK()}
}

func (s *service) startOne(args appcatalogservice.StartAgainArgs, a again, e catalog.Entitlement, connection, price string, was payments.Subscription) (string, *features.ServiceResponse) {
	ctx := args.Context()
	if price == "" {
		return "", internal(args.ServiceArgs, log.Errorf("Stripe has no price of item %s", e.Item))
	}
	key, fresh, err := s.try(ctx, e)
	if err != nil {
		return "", internal(args.ServiceArgs, err)
	}
	if fresh { // one of a try long ago may have been paid all the same
		var n int64
		if err := s.db.WithContext(ctx).Model(&catalog.Entitlement{}).Where("seller_id = ? AND customer = ? AND item = ? AND tenant_id = 0 AND status IN ? AND id > ?",
			e.SellerID, e.Customer, e.Item, []string{"active", "trialing"}, e.ID).Count(&n).Error; err != nil {
			return "", internal(args.ServiceArgs, err)
		}
		if n > 0 {
			return "", fail(args.ServiceArgs, http.StatusConflict, "paid_unjoined", "it was paid for already, and is being looked at. Write to whoever sold you the subscription")
		}
	}
	as := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(a.seller)}
	if r := s.Reserve(appcatalogservice.ReserveArgs{ServiceArgs: as, Key: key, Item: e.Item, Quantity: e.Quantity, TenantID: e.TenantID, Personal: e.UserID != 0, UserID: e.UserID,
		By: args.Principal.UserID, Customer: e.Customer, Until: s.now().Add(tryFor)}); r.Common.Code >= 300 {
		return "", &r.Common
	}
	metadata := map[string]string{}
	for k, v := range was.Metadata {
		metadata[k] = v
	}
	metadata["company"], metadata["item"] = e.Customer, e.Item
	sub, no := s.deps().Till.subscription(ctx, a.seller, connection, "subscription.create", payments.NewSubscription{Key: key, Customer: was.Customer, PaymentMethod: was.PaymentMethod,
		Price: price, Quantity: int64(max(e.Quantity, 1)), OrNothing: true, Metadata: metadata})
	switch {
	case no != nil && !no.Retry && no.Code == connectors.CodeInvalid:
		if err := s.refusedTry(ctx, a.seller, key); err != nil {
			return "", internal(args.ServiceArgs, err)
		}
		return "", fail(args.ServiceArgs, http.StatusPaymentRequired, "card_refused", "%s", strings.TrimPrefix(no.Message, "Stripe refused it: "))
	case no != nil:
		log.With("subscription", e.Subscription).Error(ctx, no, "it is not known whether a subscription was started again")
		return "", fail(args.ServiceArgs, http.StatusBadGateway, "till_away", "the payment service did not answer. Press it again in a minute: you are charged once at most")
	}
	until, _ := time.Parse(time.RFC3339, sub.CurrentPeriodEnd)
	if r := s.JoinPurchase(appcatalogservice.JoinPurchaseArgs{ServiceArgs: as, Key: key, Subscription: sub.ID, Item: e.Item, Quantity: e.Quantity, Status: sub.Status, PaidUntil: until,
		TenantID: e.TenantID, UserID: e.UserID}); r.Common.Code >= 300 {
		return "", &r.Common
	}
	return sub.ID, nil
}

// try is the key of the try that is going on, or of the next one, which is
// then fresh.
func (s *service) try(ctx context.Context, e catalog.Entitlement) (key string, fresh bool, err error) {
	base := "again-" + e.Subscription + "-"
	var had []catalog.Purchase
	if err := s.db.WithContext(ctx).Where("seller_id = ? AND key LIKE ? AND joined_at IS NULL", e.SellerID, base+"%").Find(&had).Error; err != nil {
		return "", false, err
	}
	n := 0
	for _, p := range had {
		at, err := strconv.Atoi(strings.TrimPrefix(p.Key, base))
		if err != nil { // LIKE takes an underscore for any letter
			continue
		}
		if s.now().Before(p.ExpiresAt) {
			return p.Key, false, nil
		}
		n = max(n, at+1)
	}
	return base + strconv.Itoa(n), true, nil
}

// refusedTry ends a try the card refused.
func (s *service) refusedTry(ctx context.Context, seller uint64, key string) error {
	r := s.db.WithContext(ctx).Model(&catalog.Purchase{}).Where("seller_id = ? AND key = ? AND joined_at IS NULL", seller, key).Update("expires_at", s.now().Add(-time.Second))
	if r.Error == nil && r.RowsAffected == 0 {
		return errors.New("the try is gone")
	}
	return r.Error
}
