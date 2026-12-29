// Package selling keeps what tenants pay for in step with the seller's
// Billing (forge 88j-2 and 88j-3, documentation/Apps.md › Built in forge
// 88j-2): it follows the seller's subscriptions, remembers in every
// process which applications are held and who has a seat of one (88j-5), and tells a tenant's owners when a
// subscription stops.
package selling

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	appcatalogimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice/impl"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

var log = logging.In("apps").Tags("selling")

const (
	billing            = "billing"
	entityItem         = "billingItem"
	entitySubscription = "billingSubscription"
	entityCustomer     = "crmCompany"
	entityDiscount     = "billingDiscount"
	// changeGraph is in a Billing that can change subscriptions and give
	// discounts (forge 88m)
	changeGraph = "fn-billing-changeSubscription"
)

// Shop is what the seller's Billing sells again and again, its customers'
// names, what each subscription is billed and its discounts.
func Shop(ctx context.Context, d data.Deps, seller uint64) (appcatalogservice.Shop, error) {
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(seller)}
	out := appcatalogservice.Shop{Items: []appcatalogservice.SaleItem{}, Customers: map[string]string{}, Bills: map[string]appcatalogservice.Bill{}, Discounts: []appcatalogservice.Discount{}}
	all := func(entity string, fields []string, each func(data.Record)) error {
		for cursor := ""; ; {
			res, err := data.Find(args, d, data.Query{Entity: entity, Fields: fields, Limit: 200, Cursor: cursor})
			if err != nil {
				return err
			}
			for _, r := range res.Records {
				each(r)
			}
			if cursor = res.Next; cursor == "" {
				return nil
			}
		}
	}
	// this is read because a subscription changed: with that change in it
	settle(ctx, d, seller)
	err := all(entityItem, []string{"name", "rate", "interval", "active"}, func(r data.Record) {
		every := text(r, "interval")
		if every == "" || every == "none" {
			return
		}
		price := text(r, "rate") + " a " + every
		if string(r["active"]) == "false" {
			price += ", no longer sold"
		}
		out.Items = append(out.Items, appcatalogservice.SaleItem{Item: text(r, "_id"), Name: text(r, "name"), Price: price, Interval: every,
			Rate: text(r, "rate"), Ended: string(r["active"]) == "false"})
	})
	if err != nil {
		return out, err
	}
	if err := all(entityCustomer, []string{"name"}, func(r data.Record) { out.Customers[text(r, "_id")] = text(r, "name") }); err != nil {
		return out, err
	}
	// all its fields: a Billing not updated yet has no discount in them
	if err := all(entitySubscription, nil, func(r data.Record) {
		out.Bills[text(r, "_id")] = appcatalogservice.Bill{Rate: text(r, "rate"), Interval: text(r, "interval"),
			Discount: text(r, "discount"), DiscountName: text(r, "discountName"), DiscountOff: number(r, "discountPercent"), DiscountUntil: when(r, "discountUntil"), NextDiscount: text(r, "nextDiscount")}
	}); err != nil {
		return out, err
	}
	if err := all("billingSettings", []string{"currency"}, func(r data.Record) { out.Currency = text(r, "currency") }); err != nil {
		return out, err
	}
	in, ok := installs.Running(ctx, d.Projections, seller, billing)
	if _, has := in.Version.Graphs[changeGraph]; !ok || !has {
		return out, nil
	}
	out.Manages = true
	return out, all(entityDiscount, nil, func(r data.Record) {
		x := appcatalogservice.Discount{ID: text(r, "_id"), Name: text(r, "name"), Percent: number(r, "percent"), Lasts: text(r, "lasts"), Months: number(r, "months"),
			Items: []string{}, Offered: string(r["offered"]) == "true", From: when(r, "from"), Until: when(r, "until"), Active: string(r["active"]) != "false"}
		if x.Lasts == "" { // made before a discount said so
			x.Lasts = appcatalogservice.LastsMonths
		}
		_ = json.Unmarshal(r["items"], &x.Items)
		out.Discounts = append(out.Discounts, x)
	})
}

// settle waits a little for the seller's records to have every event.
func settle(ctx context.Context, d data.Deps, seller uint64) {
	soon, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := d.Projections.Settle(soon, seller, data.Projector); err != nil && ctx.Err() == nil {
		log.With("seller", seller).Warn(ctx, "the seller's records are behind: %v", err)
	}
}

func number(r data.Record, field string) int {
	var n float64
	_ = json.Unmarshal(r[field], &n)
	return int(n)
}

func when(r data.Record, field string) time.Time {
	t, err := time.Parse(time.RFC3339, text(r, field))
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func text(r data.Record, field string) string {
	var s string
	if json.Unmarshal(r[field], &s) != nil {
		return ""
	}
	return s
}

// Run runs one of the seller's Billing graphs as its Billing app, as the
// seller's own page would, and gives its outputs; what it answers as its
// error comes back as *appcatalogimpl.Refused.
func Run(ctx context.Context, d data.Deps, e *engine.Engine, seller uint64, graph string, inputs map[string]any) (map[string]any, error) {
	in, ok := installs.Running(ctx, d.Projections, seller, billing)
	if !ok || e == nil {
		return nil, &appcatalogimpl.Refused{Why: "the tenant that sells the applications has no Billing"}
	}
	g, ok := in.Version.Graphs[graph]
	if !ok {
		return nil, &appcatalogimpl.Refused{Why: "the Billing of the tenant that sells the applications is too old for this: press Update on it in Administration › Tenants › Applications"}
	}
	settle(ctx, d, seller) // a discount made a moment ago can be given now
	res, err := e.Run(engine.RunArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(seller, billing)}, Graph: &g,
		Event: cognition.EventCall, Inputs: inputs, Trigger: "apps:selling", Trace: engine.TraceFailures})
	if err != nil {
		return nil, err
	}
	if msg, _ := res.Outputs["error"].(string); msg != "" {
		return nil, &appcatalogimpl.Refused{Why: msg}
	}
	return res.Outputs, nil
}

// PayLink makes a link in the seller's Billing where a subscription is
// paid: Stripe's customer portal, or, for one that ended, a new
// subscription to the same item. They come back to returnTo, or without it to
// the seller's page after paying.
func PayLink(ctx context.Context, d data.Deps, e *engine.Engine, seller uint64, subscription, customer, item, returnTo string, ended bool) (string, error) {
	id, inputs := "fn-billing-portalLink", map[string]any{"subscription": subscription, "returnTo": returnTo}
	if ended {
		id, inputs = "fn-billing-subscribeLink", map[string]any{"customer": customer, "item": item, "returnTo": returnTo}
	}
	res, err := Run(ctx, d, e, seller, id, inputs)
	if err != nil {
		return "", err
	}
	link, _ := res["link"].(map[string]any)
	url, _ := link["url"].(string)
	if url == "" {
		return "", log.Code("no_pay_link").Errorf("the graph %s gave no link", id)
	}
	return url, nil
}

// Deps are what the background work needs.
type Deps struct {
	Records func() data.Deps
	Service func() appcatalogservice.Service
	// Owners are the people to tell in a tenant.
	Owners func(ctx context.Context, tenant uint64) ([]uint64, error)
	// Changed tells that offers, sales or subscriptions may have changed.
	Changed func(ctx context.Context) (<-chan struct{}, error)
	// Working is false while a restored server's work is held: nobody is
	// told and nothing followed then.
	Working func() bool
	// Every is how often to look all the same; 0 is a minute.
	Every time.Duration
}

// held is what is held, by tenant and app, with why.
type held map[uint64]map[string]string

// people is what is held for a person alone, by tenant, person and app, with
// why (forge 79b-4).
type people map[uint64]map[uint64]map[string]string

// seats are who has one, by tenant and app.
type seats map[uint64]map[string][]uint64

// Keeper is one process's part: Start it once.
type Keeper struct {
	d     Deps
	held  atomic.Pointer[held]
	alone atomic.Pointer[people]
	seats atomic.Pointer[seats]
	// personal is held while personal tenants' plans are kept in step, which
	// may install applications and so take a while, by a second look's side
	personal sync.Mutex
	// following is the seller whose subscriptions this process follows
	following map[uint64]bool
}

// Start begins the work and stops it when ctx ends. What is held is read
// once before it returns, so that nothing is changed at start that should
// not be.
func Start(ctx context.Context, d Deps) *Keeper {
	if d.Every <= 0 {
		d.Every = time.Minute
	}
	k := &Keeper{d: d, following: map[uint64]bool{}}
	authz.SetHolds(k.Why)
	authz.SetPersonHolds(k.WhyFor)
	first, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	k.look(first, ctx)
	go k.keep(ctx)
	return k
}

// Why is authz.Holds.
func (k *Keeper) Why(tenant uint64, app string) string {
	h := k.held.Load()
	if h == nil {
		return ""
	}
	return (*h)[tenant][app]
}

// WhyFor is authz.PersonHolds.
func (k *Keeper) WhyFor(tenant, user uint64, app string) string {
	h := k.alone.Load()
	if h == nil {
		return ""
	}
	return (*h)[tenant][user][app]
}

// Seated tells whether a person has a seat of an app in a tenant (forge
// 88j-5). Until the seats could be read once it says yes, as Why says no.
func (k *Keeper) Seated(tenant, user uint64, app string) bool {
	s := k.seats.Load()
	return s == nil || slices.Contains((*s)[tenant][app], user)
}

func (k *Keeper) keep(ctx context.Context) {
	tick := time.NewTicker(k.d.Every)
	defer tick.Stop()
	changed, err := k.d.Changed(ctx)
	if err != nil {
		log.Error(ctx, err, "changes to what is sold are seen only every %s", k.d.Every)
	}
	// serve starts this before the records can be read
	soon := time.NewTicker(time.Second)
	defer soon.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-tick.C:
		case <-soon.C:
			if !k.ready() {
				continue
			}
			soon.Stop()
		}
		k.look(ctx, ctx)
	}
}

// ready tells whether the records can be read yet.
func (k *Keeper) ready() bool { return k.d.Records().Projections != nil }

// look reads what is held and whom to tell; what could not be read stays
// as it was. on is what a follower it starts runs on.
func (k *Keeper) look(ctx, on context.Context) {
	resp := k.d.Service().Holds(appcatalogservice.HoldsArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(features.LocalTenantID)}})
	if resp.Common.Code >= 300 {
		if ctx.Err() == nil {
			log.Error(ctx, log.Errorf("%s", resp.Common.Message), "which applications are held cannot be read")
		}
		return
	}
	next, alone := held{}, people{}
	for _, h := range resp.Holds {
		if h.UserID != 0 {
			if alone[h.TenantID] == nil {
				alone[h.TenantID] = map[uint64]map[string]string{}
			}
			if alone[h.TenantID][h.UserID] == nil {
				alone[h.TenantID][h.UserID] = map[string]string{}
			}
			alone[h.TenantID][h.UserID][h.App] = Sentence(h)
			continue
		}
		if next[h.TenantID] == nil {
			next[h.TenantID] = map[string]string{}
		}
		next[h.TenantID][h.App] = Sentence(h)
	}
	sits := seats{}
	for _, s := range resp.Seats {
		if sits[s.TenantID] == nil {
			sits[s.TenantID] = map[string][]uint64{}
		}
		sits[s.TenantID][s.App] = s.Users
	}
	was, apart, sat := k.held.Swap(&next), k.alone.Swap(&alone), k.seats.Swap(&sits)
	if was == nil || apart == nil || sat == nil || !reflect.DeepEqual(*was, next) || !reflect.DeepEqual(*apart, alone) || !reflect.DeepEqual(*sat, sits) {
		authz.AppsChanged()
	}
	if k.d.Working != nil && !k.d.Working() || !k.ready() {
		return
	}
	if resp.Seller != 0 && !k.following[resp.Seller] {
		if err := k.follow(on, resp.Seller); err != nil {
			log.With("seller", resp.Seller).Error(ctx, err, "the seller's subscriptions cannot be followed; trying again")
		} else {
			k.following[resp.Seller] = true
		}
	}
	if resp.Seller != 0 && k.personal.TryLock() {
		go func() {
			defer k.personal.Unlock()
			resp := k.d.Service().KeepPersonal(appcatalogservice.KeepPersonalArgs{ServiceArgs: features.ServiceArgs{Ctx: on, Principal: features.ServicePrincipal(features.LocalTenantID)}})
			if resp.Common.Code >= 300 && on.Err() == nil {
				log.Error(on, log.Errorf("%s", resp.Common.Message), "who pays for personal tenants cannot be kept in step; trying again")
			}
		}()
	}
	for _, t := range resp.Tell {
		if err := k.tell(ctx, resp.Seller, t); err != nil {
			log.With("tenant", t.TenantID, "subscription", t.Subscription).Error(ctx, err, "a tenant could not be told of its subscription; trying again")
		}
	}
}

// Sentence is why an app is held, as whoever meets it reads it.
func Sentence(h appcatalogservice.Hold) string {
	switch {
	case h.Personal && h.UserID != 0:
		return fmt.Sprintf("You can read and export %s but not change it, because your Personal plan is not paid for. You can pay for it in Account › Tenants.", h.Name)
	case h.Personal:
		return fmt.Sprintf("%s can be read and exported but not changed, because nobody pays for this personal tenant. You can pay for your Personal plan in Account › Tenants.", h.Name)
	case h.Left:
		return fmt.Sprintf("%s can be read and exported but not changed, because it is not in what this workspace subscribes to now. An owner can change that in Administration › Tenants › Applications.", h.Name)
	}
	return fmt.Sprintf("%s can be read and exported but not changed, because the %s subscription is not paid. An owner can pay it in Administration › Tenants › Applications.", h.Name, h.With)
}

// follow applies every event of the seller's subscriptions, from the first
// one its Billing had: one process at a time takes each, in order, and the
// service applies none twice.
func (k *Keeper) follow(ctx context.Context, seller uint64) error {
	d := k.d.Records()
	return d.Projections.Follow(ctx, seller, live.AreaRecords, "apps.sales", "Opens and stops the applications the tenant's subscriptions pay for.",
		[]string{live.Target{Area: live.AreaRecords, Type: entitySubscription, ID: "*"}.Subjects(seller)}, func(e live.Event) error {
			var c data.Change
			if len(e.Data) > 0 {
				if err := json.Unmarshal(e.Data, &c); err != nil {
					log.Error(ctx, err, "a subscription's event cannot be read; skipped")
					return nil
				}
			}
			values := c.Values
			if values == nil {
				values = map[string]json.RawMessage{}
			}
			for f, v := range c.Computed {
				values[f] = v
			}
			resp := k.d.Service().Subscribed(appcatalogservice.SubscribedArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(seller)},
				SellerID: seller, Subscription: e.Target.ID, Values: values, Deleted: e.Type == data.EventDeleted, At: e.Time, Seq: e.Seq})
			if resp.Common.Code >= 300 {
				return log.Errorf("%s", resp.Common.Message)
			}
			return nil
		})
}

// tell notifies a tenant's owners of a step, once however many processes
// do it, and has it noted.
func (k *Keeper) tell(ctx context.Context, seller uint64, t appcatalogservice.Tell) error {
	to, err := k.d.Owners(ctx, t.TenantID)
	if err != nil {
		return err
	}
	if len(to) > 0 {
		n := News(t)
		for _, id := range to {
			n.Recipients = append(n.Recipients, strconv.FormatUint(id, 10))
		}
		if _, f := notifications.Notify(features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(t.TenantID)}, k.d.Records(), n); f != nil {
			return log.Errorf("%s", f.Message)
		}
	}
	resp := k.d.Service().Told(appcatalogservice.ToldArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(features.LocalTenantID)},
		SellerID: seller, Subscription: t.Subscription, Stopped: t.Stopped, Step: t.Step})
	if resp.Common.Code >= 300 {
		return log.Errorf("%s", resp.Common.Message)
	}
	return nil
}

// News is what a tenant's owners are told at a step.
func News(t appcatalogservice.Tell) notifications.Notification {
	day := t.Until.UTC().Format("2 January 2006")
	n := notifications.Notification{Kind: "subscription", App: "apps", Link: Link(t.TenantID),
		Key: fmt.Sprintf("apps:%s:%d:%s", t.Subscription, t.Stopped.Unix(), t.Step)}
	switch {
	case t.Members && t.Step == catalog.TellEnded:
		n.Title = "Nobody new can be added until your subscription is paid"
		n.Body = "The subscription that pays for the people here is not paid. Everybody who is in stays."
		return n
	case t.Members:
		n.Title = "The subscription for your people is not paid"
		n.Body = "Everything goes on as before. From " + day + " nobody new can be added until it is paid. Everybody who is in stays."
		return n
	}
	if t.Trial { // forge 88k-4a
		n.Title = "Your free trial of " + t.With + " is over"
		n.Body = "It was canceled, so nothing was charged. What was made in it can be read and exported but not changed. Subscribe, and everything works again as you left it."
		return n
	}
	switch t.Step {
	case catalog.TellGrace:
		n.Title = "Your " + t.With + " subscription is not paid"
		n.Body = "Everything goes on working until " + day + ". After that its applications can be read and exported but not changed, until it is paid. Nothing is deleted."
	case catalog.TellSoon:
		n.Title = t.With + " can be changed until " + day
		n.Body = "Your subscription is not paid. After that day its applications can be read and exported but not changed, until it is paid. Nothing is deleted."
	default:
		n.Title = t.With + " can only be read and exported now"
		n.Body = "Your subscription is not paid. Nothing was deleted: everything is as you left it, and works again as soon as it is paid."
	}
	return n
}

// Link opens a tenant's Applications, where its subscription is renewed.
func Link(tenant uint64) string { return "workbench:tenantApps/" + strconv.FormatUint(tenant, 10) }

// Owners are the people holding a role on the tenant itself that may
// install its applications.
func Owners(pol *authz.Policy) func(ctx context.Context, tenant uint64) ([]uint64, error) {
	return func(ctx context.Context, tenant uint64) ([]uint64, error) {
		if pol == nil {
			return nil, nil
		}
		resource := authz.Resource("tenant", tenant)
		grants, err := pol.GrantsOn(nil, resource, false)
		if err != nil {
			return nil, err
		}
		groups, err := pol.GroupGrantsOn(resource)
		if err != nil {
			return nil, err
		}
		var out []uint64
		for _, g := range append(grants, groups...) {
			if (g.RoleID == authz.RoleOwner || g.RoleID == authz.RoleAdmin) && g.UserID != 0 && !g.Helping && !slices.Contains(out, g.UserID) && (g.ExpiresAt == nil || g.ExpiresAt.After(time.Now())) {
				out = append(out, g.UserID)
			}
		}
		return out, nil
	}
}
