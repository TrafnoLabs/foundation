package impl

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	"github.com/SgtFlame/foundation/backend/features/payments"
)

// What a tenant subscribes to, changed by whoever pays for it (forge
// 88k-4c, documentation/SignUp.md › Changing and canceling): to something
// dearer at once, for the difference, and to something cheaper when what is
// paid for ends. Stripe works out the money, and what it did comes back as
// its events.

// asWorkedOut is how old what a person saw may be when they agree to it.
const asWorkedOut = time.Hour

// goesOn tells whether Stripe still bills the subscription.
func goesOn(e catalog.Entitlement) bool {
	return e.Status == "active" || e.Status == "trialing" || e.Status == "pastDue"
}

// billedTo are a tenant's subscriptions that go on, as one of its people may
// know them: another's own plan is theirs, unless the workspace pays it. In
// a personal tenant each looks after their own in Account › Tenants.
func (s *service) billedTo(ctx context.Context, tenant, user uint64) (seller uint64, sales map[string]catalog.Sale, subs []catalog.Entitlement, err error) {
	seller, sales, subs, err = s.ofSeller(ctx)
	if err != nil {
		return
	}
	theirs, err := s.personalTenants(ctx, subs)
	if err != nil {
		return
	}
	subs = slices.DeleteFunc(subs, func(e catalog.Entitlement) bool {
		return tenant == 0 || e.TenantID != tenant || e.OpenedAt == nil || !goesOn(e) || e.UserID != 0 && theirs[tenant]
	})
	pays := map[string]bool{}
	for _, e := range subs {
		pays[e.Customer] = pays[e.Customer] || e.UserID == 0
	}
	subs = slices.DeleteFunc(subs, func(e catalog.Entitlement) bool { return e.UserID != 0 && e.UserID != user && !pays[e.Customer] })
	slices.SortStableFunc(subs, func(a, b catalog.Entitlement) int {
		return boolInt(!bundle(sales[a.Item])) - boolInt(!bundle(sales[b.Item]))
	})
	return
}

// bundle tells whether an item opens applications for everybody, rather
// than being charged beside one that does.
func bundle(x catalog.Sale) bool { return x.AppID != "" && !x.Plan && !x.Extra }

// changeable is why a subscription cannot change to another bundle now.
func changeable(e catalog.Entitlement, sales map[string]catalog.Sale, subs []catalog.Entitlement) (code, why string) {
	switch {
	case !bundle(sales[e.Item]) || e.UserID != 0:
		return "no_bundle", "this is charged beside your bundle, and cannot be changed to another"
	case e.Status == "pastDue":
		return "unpaid", "pay what is open on this subscription first"
	case e.Ends:
		return "ends", "this subscription was canceled. Keep it first, and then change it"
	case e.NextItem != "":
		return "change_planned", "a change is planned already. Take it back first"
	case slices.ContainsFunc(subs, func(x catalog.Entitlement) bool {
		return sales[x.Item].Extra && sales[x.Item].AppID == sales[e.Item].AppID && !x.Ends
	}):
		return "has_extra", "you also pay for more people on it. Cancel that first, or write to whoever sold you the subscription"
	}
	return "", ""
}

// change is a subscription about to change, and what it can change to.
type change struct {
	seller uint64
	sales  map[string]catalog.Sale
	subs   []catalog.Entitlement // the tenant's
	e      catalog.Entitlement
	bill   appcatalogservice.Bill
	shop   appcatalogservice.Shop
	offers []appcatalogservice.SignUpOffer
}

// person is who may change what a tenant pays.
func person(args features.ServiceArgs, tenant uint64) *features.ServiceResponse {
	if f := check(args, "app.install", tenantResource(tenant)); f != nil {
		return f
	}
	if args.Principal.Kind != features.PrincipalUser {
		return fail(args, http.StatusForbidden, "person_only", "only a person changes what is paid for")
	}
	return nil
}

func (s *service) subscription(args features.ServiceArgs, tenant uint64, subscription string) (c change, f *features.ServiceResponse) {
	var err error
	if c.seller, c.sales, c.subs, err = s.billedTo(args.Context(), tenant, args.Principal.UserID); err != nil {
		return c, internal(args, err)
	}
	i := slices.IndexFunc(c.subs, func(e catalog.Entitlement) bool { return e.Subscription == subscription })
	if i < 0 {
		return c, fail(args, http.StatusNotFound, "subscription_not_found", "there is no such subscription")
	}
	c.e = c.subs[i]
	return c, nil
}

// changing finds a subscription that can change, and what it can change to.
func (s *service) changing(args features.ServiceArgs, tenant uint64, subscription string) (change, *features.ServiceResponse) {
	c, f := s.subscription(args, tenant, subscription)
	if f != nil {
		return c, f
	}
	if code, why := changeable(c.e, c.sales, c.subs); code != "" {
		return c, fail(args, http.StatusConflict, code, "%s", why)
	}
	read := s.deps().Selling
	if read == nil {
		return c, fail(args, http.StatusConflict, "no_billing", "the seller has no Billing here")
	}
	var err error
	if c.shop, err = read(args.Context(), c.seller); err != nil {
		return c, internal(args, err)
	}
	if c.bill = c.shop.Bills[subscription]; c.bill.Rate == "" {
		return c, internal(args, log.Errorf("what subscription %s is billed cannot be read", subscription))
	}
	r := s.SignUpOffers(appcatalogservice.SignUpOffersArgs{ServiceArgs: features.ServiceArgs{Ctx: args.Context(), Principal: features.ServicePrincipal(c.seller)}})
	if r.Common.Code >= 300 {
		return c, &r.Common
	}
	c.offers = r.Offers
	return c, nil
}

// quantity is how many of another item it would be.
func (c change) quantity(to appcatalogservice.SaleItem) int {
	if c.sales[c.e.Item].Members || c.sales[c.e.Item].AppID == to.App {
		return max(c.e.Quantity, 1)
	}
	return 1
}

// fits tells whether the subscription can change to an item: another one,
// that counts people as this one does.
func (c change) fits(to appcatalogservice.SaleItem) bool {
	return to.Item != c.e.Item && !to.Plan && !to.Extra && to.Members == c.sales[c.e.Item].Members
}

// now tells whether a change to an item begins at once: in the free trial,
// and for more than is paid. A year is never given back for a month.
func (c change) now(to appcatalogservice.SaleItem) bool {
	if c.e.Status == "trialing" {
		return true
	}
	if c.bill.Interval == "year" && to.Interval != "year" {
		return false
	}
	if c.sales[c.e.Item].AppID == to.App && c.bill.Interval != to.Interval {
		return true
	}
	month := func(rate, interval string, quantity int) *big.Rat {
		r, err := decimal.Parse(rate)
		if err != nil {
			return new(big.Rat)
		}
		if interval == "year" {
			r.Quo(r, big.NewRat(12, 1))
		}
		return r.Mul(r, big.NewRat(int64(quantity), 1))
	}
	return month(to.Rate, to.Interval, c.quantity(to)).Cmp(month(c.bill.Rate, c.bill.Interval, max(c.e.Quantity, 1))) > 0
}

// discounted tells whether the discount it has goes along to an item, and
// its name where it does not.
func (c change) discounted(to appcatalogservice.SaleItem, at time.Time) (keeps bool, drops string) {
	b := c.bill
	if b.Discount == "" || !b.DiscountUntil.IsZero() && !at.Before(b.DiscountUntil) {
		return false, ""
	}
	i := slices.IndexFunc(c.shop.Discounts, func(d appcatalogservice.Discount) bool { return d.ID == b.Discount })
	if c.now(to) && to.Interval == "month" && i >= 0 && (len(c.shop.Discounts[i].Items) == 0 || slices.Contains(c.shop.Discounts[i].Items, to.Item)) {
		return true, ""
	}
	return false, cmp.Or(b.DiscountName, "discount")
}

// to is the item a change is to.
func (c change) to(args features.ServiceArgs, item string) (appcatalogservice.SaleItem, *features.ServiceResponse) {
	for _, o := range c.offers {
		for _, it := range o.Items {
			if it.Item == item && c.fits(it) {
				return it, nil
			}
		}
	}
	return appcatalogservice.SaleItem{}, fail(args, http.StatusConflict, "not_sold", "this subscription cannot be changed to that")
}

// Changes are what one of a tenant's subscriptions can change to.
func (s *service) Changes(args appcatalogservice.ChangesArgs) appcatalogservice.ChangesResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.ChangesResponse {
		return appcatalogservice.ChangesResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return refuse(f)
	}
	c, f := s.changing(args.ServiceArgs, args.TenantID, args.Subscription)
	if f != nil {
		return refuse(f)
	}
	out := appcatalogservice.ChangesResponse{Common: features.OK(), Currency: cmp.Or(c.shop.Currency, "usd"), Bundles: []appcatalogservice.Bundle{}}
	for _, o := range c.offers {
		for _, it := range o.Items {
			if amount, ok := billed(appcatalogservice.Bill{Rate: it.Rate}, c.quantity(it), s.now()); ok && c.fits(it) {
				out.Bundles = append(out.Bundles, appcatalogservice.Bundle{Item: it.Item, App: o.App, Name: o.Name, Description: o.Description, Holds: o.Holds,
					Amount: decimal.String(amount, 2), Interval: it.Interval, Now: c.now(it)})
			}
		}
	}
	return out
}

// moves are the names of the installed applications a change takes from a
// tenant, and of those it opens.
func (s *service) moves(ctx context.Context, tenant uint64, e catalog.Entitlement, app string) (loses, gains []string, err error) {
	o, err := s.offers(ctx)
	if err != nil {
		return nil, nil, err
	}
	i := slices.IndexFunc(o.sales, func(x sold) bool { return x.ID == e.ID })
	if i < 0 {
		return nil, nil, log.Errorf("subscription %s gives nothing", e.Subscription)
	}
	had, err := s.alone(o, o.sales[i])
	if err != nil {
		return nil, nil, err
	}
	all, err := installs.All(ctx, s.deps().Projections, tenant)
	if err != nil {
		return nil, nil, err
	}
	reg := s.deps().Registry
	then := catalog.Within(reg, app)
	names := func(ids map[string]bool, keep func(id string) bool) (out []string) {
		for id := range ids {
			if p, ok := catalog.Find(reg, id); ok && p.Kind == catalog.KindApp && keep(id) {
				out = append(out, p.Title)
			}
		}
		slices.Sort(out)
		return out
	}
	loses = names(had, func(id string) bool { return !then[id] && all[id].Installed() })
	held, err := s.heldSinceLeft(ctx, o, tenant)
	if err != nil {
		return nil, nil, err
	}
	var bad error
	gains = names(then, func(id string) bool {
		has, err := o.to(id, tenant)
		bad = cmp.Or(bad, err)
		return !has && (!all[id].Installed() || slices.Contains(held, id)) && !slices.Contains(s.deps().Always, id)
	})
	return loses, gains, bad
}

// away is the refusal of a till that does not answer.
func away(args features.ServiceArgs, what string) *features.ServiceResponse {
	return fail(args, http.StatusBadGateway, "till_away", "the payment service does not answer now, and %s. Try again in a few minutes", what)
}

// reading is what Stripe says of a subscription that is to change, and
// Stripe's price of what it changes to.
type reading struct {
	connection, price string
	was               payments.Subscription
}

func (s *service) reading(args features.ServiceArgs, c change, to appcatalogservice.SaleItem) (r reading, f *features.ServiceResponse) {
	till := s.deps().Till
	if till.Stripe == nil || till.Prices == nil {
		return r, fail(args, http.StatusConflict, "no_billing", "nothing can be paid here")
	}
	connection, prices, err := till.Prices(args.Context(), []appcatalogservice.SaleItem{to})
	if err != nil {
		log.With("seller", c.seller).Error(args.Context(), err, "a subscription cannot be changed")
		return r, away(args, "nothing was changed")
	}
	was, no := till.subscription(args.Context(), c.seller, connection, "subscription.get", map[string]any{"id": c.e.Subscription})
	if no != nil {
		log.With("subscription", c.e.Subscription).Error(args.Context(), no, "a subscription cannot be read")
		return r, away(args, "nothing was changed")
	}
	return reading{connection: connection, price: prices[to.Item], was: was}, nil
}

// today is what Stripe would charge now for a change worked out for a
// moment.
func (s *service) today(args features.ServiceArgs, c change, to appcatalogservice.SaleItem, r reading, prorate string) (string, *features.ServiceResponse) {
	if !c.now(to) || c.e.Status == "trialing" {
		return "0.00", nil
	}
	_, drops := c.discounted(to, s.now())
	in := map[string]any{"id": c.e.Subscription, "price": r.price, "quantity": c.quantity(to), "prorateAt": prorate}
	if drops != "" {
		in["removeDiscount"] = true
	}
	raw, no := s.deps().Till.Stripe(args.Context(), c.seller, r.connection, "subscription.preview", in)
	var out payments.Preview
	switch {
	case no != nil && no.Code == connectors.CodeConflict: // planned in Stripe by hand
		return "", fail(args, http.StatusConflict, "change_planned", "a change of this subscription is planned already. Write to whoever sold you the subscription")
	case no != nil:
		log.With("subscription", c.e.Subscription).Error(args.Context(), no, "what a change costs cannot be read")
		return "", away(args, "nothing was changed")
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", internal(args, err)
	}
	return decimal.String(big.NewRat(out.AmountDue, 100), 2), nil
}

// PreviewChange tells what changing a subscription does.
func (s *service) PreviewChange(args appcatalogservice.PreviewChangeArgs) appcatalogservice.PreviewChangeResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.PreviewChangeResponse {
		return appcatalogservice.PreviewChangeResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return refuse(f)
	}
	c, f := s.changing(args.ServiceArgs, args.TenantID, args.Subscription)
	if f != nil {
		return refuse(f)
	}
	to, f := c.to(args.ServiceArgs, args.Item)
	if f != nil {
		return refuse(f)
	}
	r, f := s.reading(args.ServiceArgs, c, to)
	if f != nil {
		return refuse(f)
	}
	at := s.now().Truncate(time.Second)
	name := s.title(to.App)
	out := appcatalogservice.Change{Name: name, Now: c.now(to), Trial: c.e.Status == "trialing", Currency: cmp.Or(c.shop.Currency, "usd"), Prorate: at.Format(time.RFC3339)}
	if out.Today, f = s.today(args.ServiceArgs, c, to, r, out.Prorate); f != nil {
		return refuse(f)
	}
	if c.e.PaidUntil != nil {
		out.At = *c.e.PaidUntil
	}
	if out.Now && !out.Trial && c.bill.Interval != to.Interval { // a new period begins today
		if out.At = at.AddDate(0, 1, 0); to.Interval == "year" {
			out.At = at.AddDate(1, 0, 0)
		}
	}
	bill := appcatalogservice.Bill{Rate: to.Rate}
	keeps, drops := c.discounted(to, at)
	if out.Discount = drops; keeps {
		bill.Discount, bill.DiscountOff, bill.DiscountUntil = c.bill.Discount, c.bill.DiscountOff, c.bill.DiscountUntil
	}
	then, ok := billed(bill, c.quantity(to), out.At)
	if !ok {
		return refuse(internal(args.ServiceArgs, log.Errorf("item %s has no price", to.Item)))
	}
	out.Then = appcatalogservice.Charge{Name: name, Amount: decimal.String(then, 2), Interval: to.Interval}
	var err error
	if out.Loses, out.Gains, err = s.moves(args.Context(), args.TenantID, c.e, to.App); err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	if x := r.was.Card; x != nil {
		out.Card = &appcatalogservice.Card{Brand: x.Brand, Last4: x.Last4}
	}
	return appcatalogservice.PreviewChangeResponse{Common: features.OK(), Change: out}
}

// noDiscount takes off a subscription's metadata what Billing says of its
// discount there.
var noDiscount = []string{"discount", "discountName", "discountPercent", "discountMonths", "discountLasts", "discountUntil"}

// ChangeBundle changes a tenant's subscription to another bundle.
func (s *service) ChangeBundle(args appcatalogservice.ChangeBundleArgs) appcatalogservice.ChangeBundleResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.ChangeBundleResponse {
		return appcatalogservice.ChangeBundleResponse{Common: *f}
	}
	if f := person(args.ServiceArgs, args.TenantID); f != nil {
		return refuse(f)
	}
	defer s.lock(args.TenantID)()
	done := appcatalogservice.ChangeBundleResponse{Common: features.OK()}
	switch c, f := s.subscription(args.ServiceArgs, args.TenantID, args.Subscription); {
	case f != nil:
		return refuse(f)
	case c.e.Item == args.Item && c.e.NextItem != "":
		if f := s.unplan(args.ServiceArgs, c); f != nil {
			return refuse(f)
		}
		return done
	case c.e.Item == args.Item, args.Item != "" && c.e.NextItem == args.Item: // asked again
		return done
	}
	c, f := s.changing(args.ServiceArgs, args.TenantID, args.Subscription)
	if f != nil {
		return refuse(f)
	}
	to, f := c.to(args.ServiceArgs, args.Item)
	if f != nil {
		return refuse(f)
	}
	changed := func() appcatalogservice.ChangeBundleResponse {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "offer_changed", "what it costs has changed since you looked. Read it again before you go on"))
	}
	if at, err := time.Parse(time.RFC3339, args.Prorate); err != nil || s.now().Sub(at).Abs() > asWorkedOut {
		return changed()
	}
	r, f := s.reading(args.ServiceArgs, c, to)
	if f != nil {
		return refuse(f)
	}
	known := func() bool {
		c, f := s.subscription(args.ServiceArgs, args.TenantID, args.Subscription)
		return f != nil || c.e.Item == to.Item
	}
	if len(r.was.Items) == 1 && r.was.Items[0].Price == r.price && r.was.Metadata["item"] == to.Item { // changed, though the answer was lost
		s.wait(args.Context(), known)
		return done
	}
	metadata := map[string]string{"item": to.Item}
	_, drops := c.discounted(to, s.now())
	if drops != "" {
		for _, k := range noDiscount {
			metadata[k] = ""
		}
	}
	key := strings.Join([]string{"change", c.e.Subscription, to.Item, args.Prorate}, "-")
	in := map[string]any{"key": key, "id": c.e.Subscription, "price": r.price, "quantity": c.quantity(to), "metadata": metadata}
	op, now := "subscription.update", c.now(to)
	switch {
	case !now:
		op = "subscription.plan"
	case c.e.Status == "trialing":
		in["prorate"] = false
	default:
		today, f := s.today(args.ServiceArgs, c, to, r, args.Prorate)
		if f != nil {
			return refuse(f)
		}
		if today != args.Today {
			return changed()
		}
		in["prorateAt"], in["orNothing"] = args.Prorate, true
	}
	if now && drops != "" {
		in["removeDiscount"] = true
	}
	_, no := s.deps().Till.subscription(args.Context(), c.seller, r.connection, op, in)
	switch {
	case no != nil && no.Code == connectors.CodeInvalid && !no.Retry:
		return refuse(fail(args.ServiceArgs, http.StatusPaymentRequired, "card_refused", "%s", strings.TrimPrefix(no.Message, "Stripe refused it: ")))
	case no != nil && no.Code == connectors.CodeConflict:
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "change_planned", "a change of this subscription is planned already. Write to whoever sold you the subscription"))
	case no != nil:
		log.With("subscription", c.e.Subscription).Error(args.Context(), no, "it is not known whether a subscription was changed")
		return refuse(fail(args.ServiceArgs, http.StatusBadGateway, "till_away", "the payment service did not answer. Press it again in a minute: you are charged once at most"))
	}
	if now {
		s.audit(args.ServiceArgs, "subscription", args.TenantID, "sales", c.e.Subscription+" changed from "+c.e.Item+" to "+to.Item)
		s.wait(args.Context(), known)
		return done
	}
	if err := s.next(args.Context(), c.e, to.Item); err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	s.audit(args.ServiceArgs, "subscription", args.TenantID, "sales", c.e.Subscription+" changes from "+c.e.Item+" to "+to.Item+" when its period ends")
	return done
}

// next keeps what a subscription changes to when its period ends.
func (s *service) next(ctx context.Context, e catalog.Entitlement, item string) error {
	err := s.db.WithContext(ctx).Model(&catalog.Entitlement{}).Where("id = ? AND item = ?", e.ID, e.Item).Update("next_item", item).Error
	s.changed()
	return err
}

// unplan takes back a change that waits for the end of the period.
func (s *service) unplan(args features.ServiceArgs, c change) *features.ServiceResponse {
	till := s.deps().Till
	if till.Stripe == nil || till.Connection == nil {
		return fail(args, http.StatusConflict, "no_billing", "nothing can be paid here")
	}
	connection, err := till.Connection(args.Context(), c.e.Item)
	if err == nil {
		if _, no := till.subscription(args.Context(), c.seller, connection, "subscription.plan", map[string]any{"key": "keep-" + c.e.Subscription + "-" + s.now().Format(time.RFC3339), "id": c.e.Subscription}); no != nil {
			err = no
		}
	}
	if err != nil {
		log.With("subscription", c.e.Subscription).Error(args.Context(), err, "a planned change cannot be taken back")
		return away(args, "the change is still planned")
	}
	if err := s.next(args.Context(), c.e, ""); err != nil {
		return internal(args, err)
	}
	s.audit(args, "subscription", args.Principal.TenantID, "sales", c.e.Subscription+" stays "+c.e.Item)
	return nil
}

// together are the subscriptions that end, or are kept, with one: a
// tenant's last bundle takes along what the same customer pays beside it.
func (c change) together() []catalog.Entitlement {
	if !bundle(c.sales[c.e.Item]) {
		return []catalog.Entitlement{c.e}
	}
	last := !slices.ContainsFunc(c.subs, func(x catalog.Entitlement) bool { return x.ID != c.e.ID && bundle(c.sales[x.Item]) && !x.Ends })
	out := []catalog.Entitlement{c.e}
	for _, x := range c.subs {
		if sale := c.sales[x.Item]; x.ID != c.e.ID && x.Customer == c.e.Customer && !bundle(sale) && (last || sale.Extra && sale.AppID == c.sales[c.e.Item].AppID) {
			out = append(out, x)
		}
	}
	return out
}

// alone tells whether a subscription may be ended by itself: a bundle, what
// only adds people, or a person's plan where there is no bundle.
func (c change) alone(user uint64) bool {
	sale := c.sales[c.e.Item]
	if bundle(sale) || sale.Extra {
		return true
	}
	if c.e.UserID != 0 && c.e.UserID != user {
		return false
	}
	return !slices.ContainsFunc(c.subs, func(x catalog.Entitlement) bool { return bundle(c.sales[x.Item]) && !x.Ends })
}

// EndSubscription has a tenant's subscription end with what is paid, or go
// on after all.
func (s *service) EndSubscription(args appcatalogservice.EndSubscriptionArgs) appcatalogservice.EndSubscriptionResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.EndSubscriptionResponse {
		return appcatalogservice.EndSubscriptionResponse{Common: *f}
	}
	if f := person(args.ServiceArgs, args.TenantID); f != nil {
		return refuse(f)
	}
	defer s.lock(args.TenantID)()
	c, f := s.subscription(args.ServiceArgs, args.TenantID, args.Subscription)
	if f != nil {
		return refuse(f)
	}
	if !c.alone(args.Principal.UserID) {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "beside_bundle", "this is charged beside your bundle, and ends when you cancel that"))
	}
	ends, what := "yes", "canceled: "
	if args.Keep {
		ends, what = "no", "kept: "
	}
	var changed []string
	for _, e := range c.together() {
		out, _, f := s.billing(args.ServiceArgs, "fn-billing-changeSubscription", map[string]any{"subscription": e.Subscription, "ends": ends})
		if f != nil {
			return refuse(f)
		}
		if is, _ := out["changed"].(bool); is {
			changed = append(changed, e.Subscription)
		}
	}
	if len(changed) > 0 {
		s.audit(args.ServiceArgs, "subscription", args.TenantID, "sales", what+strings.Join(changed, ", "))
		s.wait(args.Context(), func() bool {
			c, f := s.subscription(args.ServiceArgs, args.TenantID, args.Subscription)
			return f != nil || !slices.ContainsFunc(c.subs, func(e catalog.Entitlement) bool {
				return slices.Contains(changed, e.Subscription) && e.Ends == args.Keep
			})
		})
	}
	if left := s.deps().Left; left != nil && !args.Keep && args.Reason+args.Text != "" {
		if err := left(args.Context(), args.TenantID, args.Reason, args.Text); err != nil { // it is canceled all the same
			log.With("tenant", args.TenantID).Warn(args.Context(), "why a subscription was canceled is not kept: %v", err)
		}
	}
	return appcatalogservice.EndSubscriptionResponse{Common: features.OK()}
}

// heldSinceLeft are the ids of a tenant's installed applications that are
// held because it changed to a bundle without them.
func (s *service) heldSinceLeft(ctx context.Context, o offers, tenant uint64) ([]string, error) {
	held := map[string]bool{}
	for _, l := range o.left {
		if l.TenantID == tenant {
			apps, err := s.leftApps(o, l)
			if err != nil {
				return nil, err
			}
			maps.Copy(held, apps)
		}
	}
	if len(held) == 0 {
		return nil, nil
	}
	all, err := installs.All(ctx, s.deps().Projections, tenant)
	if err != nil {
		return nil, err
	}
	maps.DeleteFunc(held, func(id string, _ bool) bool {
		p, ok := catalog.Find(s.deps().Registry, id)
		return !ok || p.Kind != catalog.KindApp || !all[id].Installed()
	})
	return slices.Sorted(maps.Keys(held)), nil
}

// has is what a tenant subscribes to, as its payers read it.
func (s *service) has(ctx context.Context, tenant, user uint64) ([]appcatalogservice.Subscribed, string, error) {
	seller, sales, subs, err := s.billedTo(ctx, tenant, user)
	read := s.deps().Selling
	if err != nil || len(subs) == 0 || read == nil {
		return nil, "", err
	}
	shop, err := read(ctx, seller)
	if err != nil { // the rest of how it stands is still told
		log.With("seller", seller).Warn(ctx, "what a tenant pays cannot be read: %v", err)
		return nil, "", nil
	}
	item := func(id string) appcatalogservice.SaleItem {
		if i := slices.IndexFunc(shop.Items, func(x appcatalogservice.SaleItem) bool { return x.Item == id }); i >= 0 {
			return shop.Items[i]
		}
		return appcatalogservice.SaleItem{Item: id, Name: id}
	}
	pays := s.deps().Till.Stripe != nil
	out := []appcatalogservice.Subscribed{}
	for _, e := range subs {
		c := change{sales: sales, subs: subs, e: e}
		x := appcatalogservice.Subscribed{Subscription: e.Subscription, Name: item(e.Item).Name, Item: e.Item, App: sales[e.Item].AppID, Bundle: bundle(sales[e.Item]),
			Interval: shop.Bills[e.Subscription].Interval, Quantity: max(e.Quantity, 1), Ends: e.Ends, Trial: e.Status == "trialing", Unpaid: e.Status == "pastDue", End: shop.Manages && c.alone(user)}
		if x.Bundle {
			x.Name = s.title(x.App)
		}
		if amount, ok := billed(shop.Bills[e.Subscription], e.Quantity, s.now()); ok {
			x.Amount = decimal.String(amount, 2)
		}
		if e.PaidUntil != nil {
			x.Until = *e.PaidUntil
		}
		if e.NextItem != "" {
			to := item(e.NextItem)
			said(&to, sales[e.NextItem])
			x.Next = &appcatalogservice.Charge{Name: s.title(to.App), Interval: to.Interval}
			if amount, ok := billed(appcatalogservice.Bill{Rate: to.Rate}, c.quantity(to), s.now()); ok {
				x.Next.Amount = decimal.String(amount, 2)
			}
		}
		code, _ := changeable(e, sales, subs)
		x.Change = pays && code == ""
		out = append(out, x)
	}
	return out, cmp.Or(shop.Currency, "usd"), nil
}
