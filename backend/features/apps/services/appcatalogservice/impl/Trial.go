package impl

import (
	"cmp"
	"context"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
)

// A tenant's free trial (forge 88k-5b, documentation/SignUp.md): what it
// subscribes to but has not paid for yet, a bundle and the plan charged
// beside it, taken as one.

// trying are the tenant's subscriptions in their trial, the bundle's first.
func (s *service) trying(ctx context.Context, tenant uint64) (uint64, []catalog.Entitlement, error) {
	seller, sales, subs, err := s.ofSeller(ctx)
	if err != nil || tenant == 0 {
		return seller, nil, err
	}
	subs = slices.DeleteFunc(subs, func(e catalog.Entitlement) bool { return e.TenantID != tenant || e.Status != "trialing" })
	slices.SortStableFunc(subs, func(a, b catalog.Entitlement) int {
		return boolInt(sales[a.Item].Plan) - boolInt(sales[b.Item].Plan)
	})
	return seller, subs, nil
}

// going are those of a trial that are charged at its end: the ones not
// canceled, or all of them once all are, which is what starting them now or
// keeping them brings back. On Stripe's own page each is canceled by itself.
func going(subs []catalog.Entitlement) []catalog.Entitlement {
	on := slices.DeleteFunc(slices.Clone(subs), func(e catalog.Entitlement) bool { return e.Ends })
	if len(on) == 0 {
		return subs
	}
	return on
}

func (s *service) trial(ctx context.Context, tenant uint64, prices bool) (*appcatalogservice.Trial, error) {
	seller, subs, err := s.trying(ctx, tenant)
	if err != nil || len(subs) == 0 {
		return nil, err
	}
	out := &appcatalogservice.Trial{Subscription: subs[0].Subscription, Ends: true, Charges: []appcatalogservice.Charge{}}
	for _, e := range subs {
		if e.PaidUntil != nil && (out.Until.IsZero() || e.PaidUntil.Before(out.Until)) {
			out.Until = *e.PaidUntil
		}
		out.Ends = out.Ends && e.Ends
	}
	if l, ok := trial.Of(tenant); ok {
		out.Limits = &l
	}
	read := s.deps().Selling
	if !prices || read == nil {
		return out, nil
	}
	shop, err := read(ctx, seller)
	if err != nil {
		log.With("seller", seller).Warn(ctx, "what a trial will be charged cannot be read: %v", err)
		return out, nil
	}
	total := new(big.Rat)
	charges := []appcatalogservice.Charge{}
	named := func(item string) string {
		if i := slices.IndexFunc(shop.Items, func(x appcatalogservice.SaleItem) bool { return x.Item == item }); i >= 0 {
			return shop.Items[i].Name
		}
		return item
	}
	on := going(subs)
	if len(on) < len(subs) {
		for _, e := range subs {
			if e.Ends {
				out.Stops = append(out.Stops, named(e.Item))
			}
		}
	}
	for _, e := range on {
		b := shop.Bills[e.Subscription]
		rate, ok := billed(b, e.Quantity, s.now())
		if !ok {
			return out, nil // half a price is worse than none
		}
		total.Add(total, rate)
		charges = append(charges, appcatalogservice.Charge{Name: named(e.Item), Amount: decimal.String(rate, 2), Interval: b.Interval})
	}
	out.Charges, out.Total, out.Currency = charges, decimal.String(total, 2), cmp.Or(shop.Currency, "usd")
	return out, nil
}

// billed is what a subscription is billed for a quantity at a time, false
// when it cannot be read.
func billed(b appcatalogservice.Bill, quantity int, at time.Time) (*big.Rat, bool) {
	rate, err := decimal.Parse(b.Rate)
	if err != nil || b.Rate == "" {
		return nil, false
	}
	off := 0
	if b.Discount != "" && (b.DiscountUntil.IsZero() || at.Before(b.DiscountUntil)) {
		off = b.DiscountOff
	}
	return decimal.Round(rate.Mul(rate, big.NewRat(int64(max(quantity, 1))*int64(100-off), 100)), 2, decimal.HalfUp), true
}

// CancelTrial has a tenant's trial end without a charge, or go on after all.
// It runs to its end either way. The server does it too, for whoever opened
// the link it mailed them.
func (s *service) CancelTrial(args appcatalogservice.CancelTrialArgs) appcatalogservice.CancelTrialResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.CancelTrialResponse {
		return appcatalogservice.CancelTrialResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return refuse(f)
	}
	if args.Principal.Kind != features.PrincipalUser && args.Principal.Kind != features.PrincipalService {
		return refuse(fail(args.ServiceArgs, http.StatusForbidden, "person_only", "only a person cancels a subscription"))
	}
	_, subs, err := s.trying(args.Context(), args.TenantID)
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	if len(subs) == 0 {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "no_trial", "the free trial is over"))
	}
	ends, what := "yes", "canceled: "
	if args.Keep {
		ends, what = "no", "kept: "
	}
	var changed []string
	for _, e := range subs {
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
		s.settle(args.Context(), args.TenantID, !args.Keep)
	}
	if left := s.deps().Left; left != nil && !args.Keep && args.Reason+args.Text != "" {
		if err := left(args.Context(), args.TenantID, args.Reason, args.Text); err != nil { // it is canceled all the same
			log.With("tenant", args.TenantID).Warn(args.Context(), "why a trial was canceled is not kept: %v", err)
		}
	}
	return appcatalogservice.CancelTrialResponse{Common: features.OK()}
}

// SettleFor is how long a change is waited for to come back from Stripe.
var SettleFor = 8 * time.Second

// settle waits until the tenant's trial is known here to end, or to go on,
// so that whoever changes their mind at once is not told that nothing is to
// be changed.
func (s *service) settle(ctx context.Context, tenant uint64, ends bool) {
	s.wait(ctx, func() bool {
		_, subs, err := s.trying(ctx, tenant)
		return err != nil || !slices.ContainsFunc(subs, func(e catalog.Entitlement) bool { return e.Ends != ends })
	})
}

// wait waits a while until what was changed in Stripe is known here.
func (s *service) wait(ctx context.Context, known func() bool) {
	for until := time.Now().Add(SettleFor); time.Now().Before(until) && !known(); {
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// StartNow ends a tenant's trial and has its card charged. Each subscription
// is changed once however often it is asked, so one that failed half way is
// asked again.
func (s *service) StartNow(args appcatalogservice.StartNowArgs) appcatalogservice.StartNowResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.StartNowResponse {
		return appcatalogservice.StartNowResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return refuse(f)
	}
	if args.Principal.Kind != features.PrincipalUser {
		return refuse(fail(args.ServiceArgs, http.StatusForbidden, "person_only", "only a person starts a subscription, since it charges a card"))
	}
	_, subs, err := s.trying(args.Context(), args.TenantID)
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	var started []string
	for _, e := range going(subs) {
		out, _, f := s.billing(args.ServiceArgs, "fn-billing-changeSubscription", map[string]any{"subscription": e.Subscription, "start": true, "ends": "no"})
		if f != nil {
			return refuse(f)
		}
		if changed, _ := out["changed"].(bool); changed {
			started = append(started, e.Subscription)
		}
	}
	if len(started) == 0 {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "no_trial", "there is no free trial to end here. If the page still shows one in a minute, write to whoever sold you the subscription"))
	}
	s.audit(args.ServiceArgs, "subscription", args.TenantID, "sales", "started now: "+strings.Join(started, ", "))
	return appcatalogservice.StartNowResponse{Common: features.OK()}
}
