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
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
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
)

// Items are the seller's subscription items (what its Billing bills again
// and again) and its customers' names by id.
func Items(ctx context.Context, d data.Deps, seller uint64) ([]appcatalogservice.SaleItem, map[string]string, error) {
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(seller)}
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
	items := []appcatalogservice.SaleItem{}
	err := all(entityItem, []string{"name", "rate", "interval", "active"}, func(r data.Record) {
		every := text(r, "interval")
		if every == "" || every == "none" {
			return
		}
		price := text(r, "rate") + " a " + every
		if string(r["active"]) == "false" {
			price += ", no longer sold"
		}
		items = append(items, appcatalogservice.SaleItem{Item: text(r, "_id"), Name: text(r, "name"), Price: price})
	})
	if err != nil {
		return nil, nil, err
	}
	names := map[string]string{}
	err = all(entityCustomer, []string{"name"}, func(r data.Record) { names[text(r, "_id")] = text(r, "name") })
	return items, names, err
}

func text(r data.Record, field string) string {
	var s string
	if json.Unmarshal(r[field], &s) != nil {
		return ""
	}
	return s
}

// PayLink makes a link in the seller's Billing where a subscription is
// paid: Stripe's customer portal, or, for one that ended, a new
// subscription to the same item. It runs the graphs the seller's own page
// uses, as its Billing app.
func PayLink(ctx context.Context, d data.Deps, e *engine.Engine, seller uint64, subscription, customer, item string, ended bool) (string, error) {
	in, ok := installs.Running(ctx, d.Projections, seller, billing)
	if !ok || e == nil {
		return "", log.Code("no_billing").Errorf("the seller has no Billing")
	}
	id, inputs := "fn-billing-portalLink", cognition.Values{"subscription": subscription}
	if ended {
		id, inputs = "fn-billing-subscribeLink", cognition.Values{"customer": customer, "item": item}
	}
	g, ok := in.Version.Graphs[id]
	if !ok {
		return "", log.Code("no_billing").Errorf("the seller's Billing has no graph %s", id)
	}
	res, err := e.Run(engine.RunArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(seller, billing)}, Graph: &g,
		Event: cognition.EventCall, Inputs: inputs, Trigger: "apps:pay-link", Trace: engine.TraceFailures})
	if err != nil {
		return "", err
	}
	if msg, _ := res.Outputs["error"].(string); msg != "" {
		return "", log.Code("no_pay_link").Errorf("%s", msg)
	}
	raw, _ := json.Marshal(res.Outputs["link"])
	var link struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(raw, &link) != nil || link.URL == "" {
		return "", log.Code("no_pay_link").Errorf("the graph %s gave no link", id)
	}
	return link.URL, nil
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

// seats are who has one, by tenant and app.
type seats map[uint64]map[string][]uint64

// Keeper is one process's part: Start it once.
type Keeper struct {
	d     Deps
	held  atomic.Pointer[held]
	seats atomic.Pointer[seats]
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
	for {
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-tick.C:
		}
		k.look(ctx, ctx)
	}
}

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
	next := held{}
	for _, h := range resp.Holds {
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
	was, sat := k.held.Swap(&next), k.seats.Swap(&sits)
	if was == nil || sat == nil || !reflect.DeepEqual(*was, next) || !reflect.DeepEqual(*sat, sits) {
		authz.AppsChanged()
	}
	if k.d.Working != nil && !k.d.Working() {
		return
	}
	if resp.Seller != 0 && !k.following[resp.Seller] {
		if err := k.follow(on, resp.Seller); err != nil {
			log.With("seller", resp.Seller).Error(ctx, err, "the seller's subscriptions cannot be followed; trying again")
		} else {
			k.following[resp.Seller] = true
		}
	}
	for _, t := range resp.Tell {
		if err := k.tell(ctx, resp.Seller, t); err != nil {
			log.With("tenant", t.TenantID, "subscription", t.Subscription).Error(ctx, err, "a tenant could not be told of its subscription; trying again")
		}
	}
}

// Sentence is why an app is held, as whoever meets it reads it.
func Sentence(h appcatalogservice.Hold) string {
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
