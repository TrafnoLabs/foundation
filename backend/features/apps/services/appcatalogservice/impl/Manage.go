package impl

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// Changing what people subscribe to, and discounts (forge 88m,
// documentation/Apps.md › Built in forge 88m). Money and Stripe are the
// seller's Billing's: this runs its graphs, as it, for a Super
// Administrator, and what they change comes back as Stripe's events.

const billing = "billing"

// ask runs one of the seller's Billing graphs for who may offer
// applications.
func (s *service) ask(args features.ServiceArgs, graph string, inputs map[string]any) (map[string]any, uint64, *features.ServiceResponse) {
	if f := check(args, "appCatalog.offer", "app"); f != nil {
		return nil, 0, f
	}
	return s.billing(args, graph, inputs)
}

// billing runs one of the seller's Billing graphs, once the caller may have
// it run.
func (s *service) billing(args features.ServiceArgs, graph string, inputs map[string]any) (map[string]any, uint64, *features.ServiceResponse) {
	seller, f := s.needsSeller(args)
	if f != nil {
		return nil, 0, f
	}
	run := s.deps().Billing
	if run == nil {
		return nil, seller, fail(args, http.StatusConflict, "no_billing", "the seller has no Billing here")
	}
	out, err := run(args.Context(), seller, graph, inputs)
	var no *Refused
	switch {
	case errors.As(err, &no):
		return nil, seller, fail(args, http.StatusConflict, "billing_refused", "%s", no.Why)
	case err != nil:
		return nil, seller, internal(args, err)
	}
	return out, seller, nil
}

// SubscribeLink makes a link to subscribe to another item for a tenant.
func (s *service) SubscribeLink(args appcatalogservice.SubscribeLinkArgs) appcatalogservice.SubscribeLinkResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.SubscribeLinkResponse {
		return appcatalogservice.SubscribeLinkResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "appCatalog.offer", "app"); f != nil {
		return refuse(f)
	}
	seller, f := s.needsSeller(args.ServiceArgs)
	if f != nil {
		return refuse(f)
	}
	if args.Quantity < 0 || args.Quantity > 10000 {
		return refuse(fail(args.ServiceArgs, http.StatusBadRequest, "bad_quantity", "say how many it is for, 1 to 10000"))
	}
	return s.subscribeLink(args, seller)
}

// subscribeLink makes the link, once the caller may have it.
func (s *service) subscribeLink(args appcatalogservice.SubscribeLinkArgs, seller uint64) appcatalogservice.SubscribeLinkResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.SubscribeLinkResponse {
		return appcatalogservice.SubscribeLinkResponse{Common: *f}
	}
	// who pays for the tenant: the customer of its latest subscription
	var e catalog.Entitlement
	if err := s.db.WithContext(args.Context()).Where("seller_id = ? AND tenant_id = ? AND customer <> ''", seller, args.TenantID).Order("id DESC").Limit(1).Find(&e).Error; err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	if e.ID == 0 || args.TenantID == 0 {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "no_customer", "nobody pays for this tenant yet: make its first link in Billing, for the customer, and join the subscription to the tenant"))
	}
	out, _, f := s.billing(args.ServiceArgs, "fn-billing-subscribeLink", map[string]any{"customer": e.Customer, "item": args.Item, "quantity": max(args.Quantity, 1)})
	if f != nil {
		return refuse(f)
	}
	link, _ := out["link"].(map[string]any)
	url, _ := link["url"].(string)
	if url == "" {
		return refuse(internal(args.ServiceArgs, log.Errorf("the seller's Billing gave no link")))
	}
	off, _ := link["discount"].(string)
	return appcatalogservice.SubscribeLinkResponse{Common: features.OK(), URL: url, Discount: off}
}

// ChangeSubscription changes a subscription in Stripe.
func (s *service) ChangeSubscription(args appcatalogservice.ChangeSubscriptionArgs) appcatalogservice.ChangeSubscriptionResponse {
	out, _, f := s.ask(args.ServiceArgs, "fn-billing-changeSubscription", map[string]any{"subscription": args.Subscription, "quantity": args.Quantity, "ends": args.Ends, "discount": args.Discount})
	if f != nil {
		return appcatalogservice.ChangeSubscriptionResponse{Common: *f}
	}
	changed, _ := out["changed"].(bool)
	if changed {
		var what []string
		if args.Quantity > 0 {
			what = append(what, "for "+strconv.Itoa(args.Quantity))
		}
		if args.Ends != "" {
			what = append(what, "ends: "+args.Ends)
		}
		if args.Discount != "" {
			what = append(what, "discount "+args.Discount)
		}
		s.audit(args.ServiceArgs, "subscription", 0, "sales", args.Subscription+" "+strings.Join(what, ", "))
	}
	return appcatalogservice.ChangeSubscriptionResponse{Common: features.OK(), Changed: changed}
}

// SaveDiscount makes a discount.
func (s *service) SaveDiscount(args appcatalogservice.SaveDiscountArgs) appcatalogservice.SaveDiscountResponse {
	at := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	id := strconv.FormatUint(features.NewTSID(), 10)
	items := slices.Clone(args.Items)
	if items == nil {
		items = []string{}
	}
	if _, _, f := s.ask(args.ServiceArgs, "fn-billing-saveDiscount", map[string]any{"id": id, "name": args.Name, "percent": args.Percent, "lasts": args.Lasts, "months": args.Months,
		"items": items, "offered": args.Offered, "from": at(args.From), "until": at(args.Until)}); f != nil {
		return appcatalogservice.SaveDiscountResponse{Common: *f}
	}
	s.audit(args.ServiceArgs, "discount", 0, "sales", strconv.Itoa(args.Percent)+"% off, "+lasting(args)+": "+args.Name)
	s.changed()
	return appcatalogservice.SaveDiscountResponse{Common: features.OK(), ID: id}
}

// lasting says how long a discount lasts, for the audit.
func lasting(args appcatalogservice.SaveDiscountArgs) string {
	switch args.Lasts {
	case appcatalogservice.LastsUntilEnd:
		return "until it ends"
	case appcatalogservice.LastsForever:
		return "kept while subscribed"
	}
	return "for " + strconv.Itoa(args.Months) + " months"
}

// StopDiscount stops a discount from being given.
func (s *service) StopDiscount(args appcatalogservice.StopDiscountArgs) appcatalogservice.StopDiscountResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.StopDiscountResponse {
		return appcatalogservice.StopDiscountResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "appCatalog.offer", "app"); f != nil {
		return refuse(f)
	}
	seller, f := s.needsSeller(args.ServiceArgs)
	if f != nil {
		return refuse(f)
	}
	if s.deps().Bus == nil || args.ID == "" {
		return refuse(fail(args.ServiceArgs, http.StatusBadRequest, "bad_discount", "name the discount"))
	}
	as := args.ServiceArgs
	as.Principal = features.AppPrincipal(seller, billing)
	res := s.deps().Bus.Execute(bus.Request{ServiceArgs: as, ID: strconv.FormatUint(features.NewTSID(), 36), Type: "billing.discount.stop", Target: args.ID, Args: []byte(`{}`)})
	if res.Common.Code >= 300 {
		msg := res.Common.Message
		if len(res.Problems) > 0 {
			msg = res.Problems[0].Message
		}
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "billing_refused", "%s", msg))
	}
	s.audit(args.ServiceArgs, "discount", 0, "sales", "stopped "+args.ID)
	s.changed()
	return appcatalogservice.StopDiscountResponse{Common: features.OK()}
}
