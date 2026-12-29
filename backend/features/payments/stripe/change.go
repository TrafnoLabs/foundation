package stripe

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/payments"
)

// Changing what a subscription is to (forge 88k-4c): what a change costs
// now, and one that waits for the end of the paid period, which Stripe
// keeps as a subscription schedule.

func oneItem(s sSubscription) error {
	if len(s.Items.Data) != 1 {
		return connectors.Errorf(connectors.CodeInvalid, "the subscription has %d items; only one item's quantity or price can be changed", len(s.Items.Data))
	}
	return nil
}

type sPhase struct {
	StartDate int64 `json:"start_date"`
	EndDate   int64 `json:"end_date"`
	Items     []struct {
		Price    ref   `json:"price"`
		Quantity int64 `json:"quantity"`
	} `json:"items"`
	Discounts []struct {
		Discount ref `json:"discount"`
		Coupon   ref `json:"coupon"`
	} `json:"discounts"`
}

type sSchedule struct {
	ID           string   `json:"id"`
	Status       string   `json:"status"`
	Phases       []sPhase `json:"phases"`
	CurrentPhase *struct {
		StartDate int64 `json:"start_date"`
		EndDate   int64 `json:"end_date"`
	} `json:"current_phase"`
}

// waits tells whether a change of the schedule is still to come.
func (s sSchedule) waits() bool {
	n := len(s.Phases)
	return s.CurrentPhase != nil && n > 0 && s.Phases[n-1].StartDate > s.CurrentPhase.StartDate
}

// unplan takes a subscription off its schedule, without which Stripe would
// undo or refuse what is changed on it. A change that is still to come is
// given up only when it is said so.
func (x *Session) unplan(ctx adapter.Context, s sSubscription, giveUp bool) error {
	if s.Schedule == "" {
		return nil
	}
	path := "/v1/subscription_schedules/" + url.PathEscape(string(s.Schedule))
	var had sSchedule
	if err := x.call(ctx, http.MethodGet, path, nil, "", &had); err != nil {
		return err
	}
	if had.waits() && !giveUp {
		return connectors.Errorf(connectors.CodeConflict, "a change of this subscription is planned for the end of its period: take it back first")
	}
	return x.call(ctx, http.MethodPost, path+"/release", nil, "release-"+string(s.Schedule), nil)
}

// subscriptionPreview is what changing the price now would charge now.
func (x *Session) subscriptionPreview(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[struct {
		ID             string `json:"id"`
		Price          string `json:"price"`
		Quantity       int64  `json:"quantity"`
		RemoveDiscount bool   `json:"removeDiscount"`
		ProrateAt      string `json:"prorateAt"`
	}](args)
	if err != nil {
		return nil, err
	}
	id, err := idPath(in.ID)
	if err != nil {
		return nil, err
	}
	if in.Price == "" || in.Quantity < 0 || in.ProrateAt == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "give the price to change to and prorateAt")
	}
	var cur sSubscription
	if err := x.call(ctx, http.MethodGet, "/v1/subscriptions/"+id, nil, "", &cur); err != nil {
		return nil, err
	}
	if err := oneItem(cur); err != nil {
		return nil, err
	}
	if err := x.unplan(ctx, cur, false); err != nil {
		return nil, err
	}
	f := form{}
	f.set("subscription", in.ID)
	f.set("subscription_details[items][0][id]", cur.Items.Data[0].ID)
	f.set("subscription_details[items][0][price]", in.Price)
	f.num("subscription_details[items][0][quantity]", in.Quantity)
	f.set("subscription_details[proration_behavior]", "always_invoice")
	if err := f.at("subscription_details[proration_date]", "prorateAt", in.ProrateAt); err != nil {
		return nil, err
	}
	if in.RemoveDiscount {
		url.Values(f).Set("discounts", "")
	}
	var inv struct {
		Currency string `json:"currency"`
		Lines    struct {
			Data []struct {
				Amount    int64 `json:"amount"`
				Discounts []struct {
					Amount int64 `json:"amount"`
				} `json:"discount_amounts"`
				Period struct {
					Start int64 `json:"start"`
				} `json:"period"`
				Parent struct {
					Item struct {
						Proration bool `json:"proration"`
					} `json:"subscription_item_details"`
				} `json:"parent"`
			} `json:"data"`
		} `json:"lines"`
	}
	if err := x.call(ctx, http.MethodPost, "/v1/invoices/create_preview", url.Values(f), "", &inv); err != nil {
		return nil, err
	}
	out := payments.Preview{Currency: inv.Currency, ProrateAt: in.ProrateAt}
	at, _ := time.Parse(time.RFC3339, in.ProrateAt)
	for _, l := range inv.Lines.Data {
		// what the bill after this one adds is not charged now
		if !l.Parent.Item.Proration && l.Period.Start > at.Unix()+60 {
			continue
		}
		out.AmountDue += l.Amount
		for _, d := range l.Discounts {
			out.AmountDue -= d.Amount
		}
	}
	out.AmountDue = max(out.AmountDue, 0)
	return out, nil
}

// subscriptionPlan has another price begin when the paid period ends, or
// with none takes back the one that was to.
func (x *Session) subscriptionPlan(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[struct {
		Key      string            `json:"key"`
		ID       string            `json:"id"`
		Price    string            `json:"price"`
		Quantity int64             `json:"quantity"`
		Metadata map[string]string `json:"metadata"`
	}](args)
	if err != nil {
		return nil, err
	}
	if err := needKey(in.Key); err != nil {
		return nil, err
	}
	id, err := idPath(in.ID)
	if err != nil {
		return nil, err
	}
	var cur sSubscription
	if err := x.call(ctx, http.MethodGet, "/v1/subscriptions/"+id, nil, "", &cur); err != nil {
		return nil, err
	}
	if in.Price == "" {
		return cur.ours(), x.unplan(ctx, cur, true)
	}
	if err := oneItem(cur); err != nil {
		return nil, err
	}
	if cur.Status != "active" || cur.CancelAtPeriodEnd || cur.CancelAt != 0 {
		return nil, connectors.Errorf(connectors.CodeConflict, "only a paid subscription that goes on can have a change planned")
	}
	var price struct {
		Recurring struct {
			Interval string `json:"interval"`
			Count    int64  `json:"interval_count"`
		} `json:"recurring"`
	}
	if err := x.call(ctx, http.MethodGet, "/v1/prices/"+url.PathEscape(in.Price), nil, "", &price); err != nil {
		return nil, err
	}
	if price.Recurring.Interval == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the price is not charged again and again")
	}
	var s sSchedule
	if cur.Schedule != "" {
		if err := x.call(ctx, http.MethodGet, "/v1/subscription_schedules/"+url.PathEscape(string(cur.Schedule)), nil, "", &s); err != nil {
			return nil, err
		}
	} else if err := x.call(ctx, http.MethodPost, "/v1/subscription_schedules", url.Values{"from_subscription": {in.ID}}, "schedule-"+in.Key, &s); err != nil {
		return nil, err
	}
	// Stripe wants the phase that runs again as it is
	var now *sPhase
	for i, p := range s.Phases {
		if s.CurrentPhase != nil && p.StartDate == s.CurrentPhase.StartDate {
			now = &s.Phases[i]
		}
	}
	if now == nil || len(now.Items) != 1 {
		return nil, connectors.Errorf(connectors.CodeConflict, "the subscription's schedule cannot be changed")
	}
	end := cur.CurrentPeriodEnd
	for _, it := range cur.Items.Data {
		end = max(end, it.CurrentPeriodEnd)
	}
	f := form{}
	f.set("end_behavior", "release")
	f.set("proration_behavior", "none")
	f.num("phases[0][start_date]", now.StartDate)
	f.num("phases[0][end_date]", end)
	f.set("phases[0][items][0][price]", string(now.Items[0].Price))
	f.num("phases[0][items][0][quantity]", now.Items[0].Quantity)
	for i, d := range now.Discounts {
		if d.Discount != "" {
			f.set(fmt.Sprintf("phases[0][discounts][%d][discount]", i), string(d.Discount))
		} else {
			f.set(fmt.Sprintf("phases[0][discounts][%d][coupon]", i), string(d.Coupon))
		}
	}
	f.set("phases[1][items][0][price]", in.Price)
	f.num("phases[1][items][0][quantity]", max(in.Quantity, 1))
	f.set("phases[1][duration][interval]", price.Recurring.Interval)
	f.num("phases[1][duration][interval_count]", max(price.Recurring.Count, 1))
	f.set("phases[1][proration_behavior]", "none")
	url.Values(f).Set("phases[1][discounts]", "")
	f.metadata("phases[1][metadata]", in.Metadata)
	if err := x.call(ctx, http.MethodPost, "/v1/subscription_schedules/"+url.PathEscape(s.ID), url.Values(f), "plan-"+in.Key, nil); err != nil {
		return nil, err
	}
	return cur.ours(), nil
}
