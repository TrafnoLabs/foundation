package appcataloghandlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/rest/appcatalogdto"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// tenantOf is the tenant a query names, the caller's own by default.
func tenantOf(p features.Principal, params json.RawMessage) uint64 {
	var a struct {
		Tenant string `json:"tenant"`
	}
	_ = json.Unmarshal(params, &a)
	if id, err := strconv.ParseUint(a.Tenant, 10, 64); err == nil {
		return id
	}
	return p.TenantID
}

// ContributeLive registers the catalog's queries: the lists, sent again
// whenever an offer or one of the tenant's installs changes. changes
// signals a change to offers in any process until ctx ends.
func ContributeLive(reg *extensions.Registry, service func() appcatalogservice.Service, changes func(ctx context.Context) (<-chan struct{}, error)) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "apps.tenant", Source: "apps"}, Title: "A tenant's applications",
		Description: "The applications of a tenant you administer, installed or not, by name: {apps: [{app, name, description, icon, kind (app, demo, bundle, library or tenant), state (installed, available, notOffered), offered, offeredAll, offeredWith (the bundle offered that holds it), contains (a bundle's apps), included (comes with the server or other apps), installs (what installing it would install too), neededBy (installed apps that need it), update, version, grants, byHand (offered by a person, whatever is paid for), personal (included in the Personal plan, which is paid for in this personal tenant), paid (the subscription that includes it, or did: {with, standing (paid, grace: stopped and working for some days yet, stopped: for reading only), until, ends (not paid again after until)}), seats (for an application only its named users may use, such as App Builder: {limit (how many people the subscriptions include, 0 for as many as there are), users: [{userId, covered (false for one more than they include)}]})}]}.",
		Params:      json.RawMessage(`{"type":"object","properties":{"tenant":{"type":"string","description":"The tenant's id; your own when left out"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"tenant":"1"}`)},
		Action:      "app.install",
		Resource: func(p features.Principal, params json.RawMessage) string {
			return authz.Resource("tenant", tenantOf(p, params))
		},
		Model: live.ModelMay,
		Run: func(f live.Feed) error {
			tenant := tenantOf(f.Args().Principal, f.Params())
			moved, err := f.Store().Watch(f.Context(), tenant, installs.Projector, installs.TargetType+".*")
			if err != nil {
				return err
			}
			return again(f, changes, moved, func() (any, features.ServiceResponse) {
				resp := service().List(appcatalogservice.ListArgs{ServiceArgs: f.Args(), TenantID: tenant})
				return map[string]any{"apps": appcatalogdto.ItemsFrom(resp.Apps)}, resp.Common
			})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "apps.offers", Source: "apps"}, Title: "Application offers",
		Description: "Every application of the deployment and the tenants it is offered to, for a Super Administrator: {apps: [{app, name, description, icon, kind, audience (none, all or selected), tenants (ids, when selected), paying (ids of the tenants that have it by a subscription), named (it, or an app it holds, is only for the people a tenant names)}]}.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Action:      "appCatalog.offer",
		Resource:    func(features.Principal, json.RawMessage) string { return authz.OnApp },
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			return again(f, changes, nil, func() (any, features.ServiceResponse) {
				resp := service().Offers(appcatalogservice.OffersArgs{ServiceArgs: f.Args()})
				return map[string]any{"apps": appcatalogdto.OffersFrom(resp.Apps)}, resp.Common
			})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "apps.sales", Source: "apps"}, Title: "Applications sold by subscription",
		Description: "The tenant whose Billing sells the deployment's applications, what each of its subscription items pays for, and its subscriptions with the tenants they are for, for a Super Administrator: {seller (a tenant's id, or empty), problem, items: [{item, name, price, app, seats (the people it includes, 0 for as many as there are), extra (it only adds people to another subscription), members (its people are the tenant's members, each taking a seat), interval, rate, ended (no longer sold), plan (each person's own plan, charged beside a bundle), signUp (on the public sign-up page), trial (can be tried there first), preset (the kind of tenant its workspace is made as)}], subscriptions: [{subscription, customer, customerId, item, itemId, app, tenantId (empty until joined), status, paid: {with, standing, until, ends}, quantity, extra (its quantity is that many people more), people (it includes, 0 for as many as there are), rate, interval, monthly (cents it brings a month now), discount, discountName, discountOff (percent), discountUntil (empty with a discount: kept while subscribed), nextDiscount (one that has not begun), next (the name of what it changes to when its period ends)}], discounts: [{id, name, percent, lasts (months, untilEnd: over for everyone at until, or forever: kept by whoever has it), months, items (none for every monthly one), offered (to new subscribers), from, until, active}], named: [{tenantId, app, name, named (people), limit}], currency, manages (its Billing can change subscriptions and give discounts)}.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Action:      "appCatalog.offer",
		Resource:    func(features.Principal, json.RawMessage) string { return authz.OnApp },
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			return again(f, changes, nil, func() (any, features.ServiceResponse) {
				resp := service().Sales(appcatalogservice.SalesArgs{ServiceArgs: f.Args()})
				return appcatalogdto.SalesFrom(resp), resp.Common
			})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "apps.seats", Source: "apps"}, Title: "A tenant's seats",
		Description: "The seats a tenant's subscriptions hold for its members and what one more costs, for a tenant you administer: {limited (false: it takes as many people as it likes), seats, can (one more can be added), why (it cannot), unpaid (the subscription to pay first), item, link (one more is a subscription of its own), rate, interval (month or year), currency, discountOff (percent), discountUntil, trial (nothing is paid until it ends)}.",
		Params:      json.RawMessage(`{"type":"object","properties":{"tenant":{"type":"string","description":"The tenant's id; your own when left out"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"tenant":"1"}`)},
		Action:      "app.install",
		Resource: func(p features.Principal, params json.RawMessage) string {
			return authz.Resource("tenant", tenantOf(p, params))
		},
		Model: live.ModelMay,
		Run: func(f live.Feed) error {
			tenant := tenantOf(f.Args().Principal, f.Params())
			return again(f, changes, nil, func() (any, features.ServiceResponse) {
				resp := service().SeatPrice(appcatalogservice.SeatPriceArgs{ServiceArgs: f.Args(), TenantID: tenant})
				return appcatalogdto.SeatPriceResponseFrom(resp), resp.Common
			})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "apps.standing", Source: "apps"}, Title: "How a tenant's subscriptions stand",
		Description: "The subscriptions of your tenant that are not paid, and the applications they alone include: {stopped: [{subscription, paid: {with, standing (grace: the applications work as before until until; stopped: they can be read and exported only), until}, apps (ids)}], mayPay (whether you may ask for a link to pay), trial (its free trial, left out when it is in none: {until, ends (canceled: nothing is charged then), stops (what of it is canceled while the rest goes on), charges: [{name, amount, interval}] with their total and currency (for who may pay), limits (until the first payment: {members, guests, invites (a day), storageMB, assignments and jobs (at once)}, 0 for no limit; left out when it has none)}), left (the ids of its applications that can be read and exported only, since it changed to a bundle without them), and for who may pay: has: [{subscription, name, item, app, bundle (false for what is charged beside one), amount, interval, quantity, until (when it is billed next, or ends), ends, trial, unpaid, next: {name, amount, interval} (what it changes to then), change and end (whether it can be changed or ended now)}] in currency}. stopped is empty while everything is paid or was given.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Action:      "app.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			return again(f, changes, nil, func() (any, features.ServiceResponse) {
				resp := service().Standing(appcatalogservice.StandingArgs{ServiceArgs: f.Args(), TenantID: f.Args().Principal.TenantID})
				return appcatalogdto.StandingFrom(resp), resp.Common
			})
		},
	})
}

// every is how often a list is read again without a change, since a
// subscription's standing moves with the clock alone.
const every = time.Minute

// again sends read's result, then again after every change, and when the
// clock alone made it different.
func again(f live.Feed, changes func(ctx context.Context) (<-chan struct{}, error), installs <-chan *live.Entry, read func() (any, features.ServiceResponse)) error {
	var offers <-chan struct{}
	if changes != nil {
		ch, err := changes(f.Context())
		if err != nil {
			return err
		}
		offers = ch
	}
	// the installs as they are come first, up to the nil
	for installs != nil {
		if e, ok := <-installs; !ok || e == nil {
			break
		}
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	pos := live.Position{}
	var sent []byte
	ticked := false
	for {
		data, common := read()
		if common.Code >= 300 {
			return errors.New(common.Message)
		}
		if now, _ := json.Marshal(data); !ticked || !bytes.Equal(now, sent) {
			f.Snapshot(data, pos)
			sent = now
		}
		ticked = false
		select {
		case <-f.Context().Done():
			return nil
		case <-tick.C:
			ticked = true
		case _, ok := <-offers:
			if !ok {
				return nil
			}
		case e, ok := <-installs:
			if !ok {
				return nil
			}
			if e != nil {
				pos = live.Position{e.Value.Stream: e.Value.Seq}
			}
		}
	}
}
