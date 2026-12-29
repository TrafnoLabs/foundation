package impl

import (
	"cmp"
	"context"
	"math/big"
	"net/http"
	"slices"
	"strings"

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

func (s *service) trial(ctx context.Context, tenant uint64, prices bool) (*appcatalogservice.Trial, error) {
	seller, subs, err := s.trying(ctx, tenant)
	if err != nil || len(subs) == 0 {
		return nil, err
	}
	out := &appcatalogservice.Trial{Ends: true, Charges: []appcatalogservice.Charge{}}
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
	for _, e := range subs {
		b := shop.Bills[e.Subscription]
		rate, err := decimal.Parse(b.Rate)
		if err != nil || b.Rate == "" {
			return out, nil // half a price is worse than none
		}
		off := 0
		if b.Discount != "" && (b.DiscountUntil.IsZero() || s.now().Before(b.DiscountUntil)) {
			off = b.DiscountOff
		}
		rate = decimal.Round(rate.Mul(rate, big.NewRat(int64(max(e.Quantity, 1))*int64(100-off), 100)), 2, decimal.HalfUp)
		name := e.Item
		if i := slices.IndexFunc(shop.Items, func(x appcatalogservice.SaleItem) bool { return x.Item == e.Item }); i >= 0 {
			name = shop.Items[i].Name
		}
		total.Add(total, rate)
		charges = append(charges, appcatalogservice.Charge{Name: name, Amount: decimal.String(rate, 2), Interval: b.Interval})
	}
	out.Charges, out.Total, out.Currency = charges, decimal.String(total, 2), cmp.Or(shop.Currency, "usd")
	return out, nil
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
	for _, e := range subs {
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
