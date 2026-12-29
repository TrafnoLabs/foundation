package selling_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/selling"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	appcatalogimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice/impl"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
)

const (
	seller = uint64(5)
	tenant = uint64(10)
	owner  = uint64(2)
)

// process is one server's share: its own projections, bus and keeper over
// the JetStream and application database all share.
type process struct {
	deps    data.Deps
	service appcatalogservice.Service
	keeper  *selling.Keeper
}

// withWords is a store where the tenant has the application words installed.
type withWords struct{ installs.Projections }

func (w withWords) Watch(ctx context.Context, in uint64, projector, key string) (<-chan *live.Entry, error) {
	if projector != installs.Projector {
		return w.Projections.Watch(ctx, in, projector, key)
	}
	out := make(chan *live.Entry, 2)
	if in == tenant {
		raw, err := json.Marshal(apps.Install{App: "words", Status: apps.InstallInstalled, Version: apps.Version{Version: 1}})
		if err != nil {
			return nil, err
		}
		out <- &live.Entry{Key: installs.TargetType + ".words", Value: live.Projected{Value: raw}}
	}
	out <- nil
	return out, nil
}

type fixture struct {
	t   *testing.T
	now atomic.Pointer[time.Time]
	ps  []*process
}

func setup(t *testing.T) *fixture {
	ctx := t.Context()
	f := &fixture{t: t}
	now := time.Now().UTC()
	f.now.Store(&now)
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(authz.Models(), catalog.Models())...); err != nil {
		t.Fatal(err)
	}
	srv := natsd.StartTest(t)
	records.SetPlacement(func(in uint64, entity string) string {
		if in == tenant && entity == "word" {
			return "words"
		}
		return ""
	})
	t.Cleanup(func() { records.SetPlacement(nil); authz.SetHolds(nil); authz.Install(nil) })
	for range 2 {
		p := &process{}
		reg := extensions.NewRegistry()
		authz.Contribute(reg)
		apps.ContributeAccess(reg)
		catalog.ContributeAccess(reg)
		records.ContributeAccess(reg)
		var entityDeps entities.Deps
		entities.Contribute(reg, func() entities.Deps { return entityDeps })
		data.Contribute(reg, func() data.Deps { return p.deps })
		authz.ResourceTypes.Register(reg, authz.ResourceType{Descriptor: extensions.Descriptor{ID: "novel"}, Parent: "tenant",
			Actions: []authz.Action{{Name: "write", Class: authz.ClassWrite, Seat: "words"}}})
		notifications.ContributeAccess(reg)
		notifications.Contribute(reg, func() notifications.Deps { return p.deps })
		catalog.Packages.Register(reg, catalog.Package{Descriptor: extensions.Descriptor{ID: "words"}, Title: "Words", Kind: catalog.KindApp})
		catalog.Packages.Register(reg, catalog.Package{Descriptor: extensions.Descriptor{ID: "write"}, Title: "Write", Kind: catalog.KindBundle, Requires: []string{"words"}})
		pol := authz.NewPolicy(gdb, reg)
		if len(f.ps) == 0 {
			authz.Install(pol)
			for _, g := range []authz.GrantArgs{{UserID: 1, RoleID: authz.RoleSuperAdmin, Resource: "app"}, {UserID: owner, RoleID: authz.RoleOwner, Resource: "tenant:10"}} {
				if _, err := pol.Grant(ctx, nil, g); err != nil {
					t.Fatal(err)
				}
			}
		}
		pr := project.New(srv.JS(), reg)
		t.Cleanup(pr.Close)
		p.deps = data.Deps{Projections: pr, Bus: bus.New(pr)}
		entityDeps = entities.Deps{Projections: pr, OnPublish: func(args features.ServiceArgs) error { return data.Follow(args, p.deps) }}
		p.service = appcatalogimpl.New(appcatalogimpl.WithDB(gdb), appcatalogimpl.WithDeps(func() appcatalogimpl.Deps {
			return appcatalogimpl.Deps{Projections: withWords{pr}, Registry: reg, Policy: pol, Now: func() time.Time { return *f.now.Load() },
				Tenant: func(_ context.Context, id uint64) (bool, error) { return id == seller || id == tenant, nil },
				Selling: func(ctx context.Context, of uint64) (appcatalogservice.Shop, error) {
					return selling.Shop(ctx, p.deps, of)
				}}
		}))
		f.ps = append(f.ps, p)
	}
	return f
}

func service(in uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(in)}
}

func person(id, in uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: in}}
}

func (f *fixture) send(as features.ServiceArgs, command, target string, args any) features.ServiceResponse {
	f.t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.ps[0].deps.Bus.Execute(bus.Request{ServiceArgs: as, ID: strconv.FormatUint(features.NewTSID(), 36), Type: command, Target: target, Args: raw}).Common
}

func (f *fixture) ok(r features.ServiceResponse) {
	f.t.Helper()
	if r.Code >= 300 {
		f.t.Fatalf("%d %s: %s", r.Code, r.ErrorCode, r.Message)
	}
}

// entity publishes a type with text fields, or of a field's own type.
func (f *fixture) entity(in uint64, id string, fields map[string]string) {
	f.t.Helper()
	fs := []any{}
	for name, kind := range fields {
		fs = append(fs, map[string]any{"id": name, "name": name, "type": kind})
	}
	f.ok(f.send(service(in), "entity.import", id, map[string]any{"entity": map[string]any{"id": id, "name": id, "fields": fs}}))
	res := f.ps[0].deps.Bus.Execute(bus.Request{ServiceArgs: service(in), ID: "publish-" + id, Type: "entity.publish", Target: id, Args: json.RawMessage(`{"rev":1}`)})
	f.ok(res.Common)
	for _, p := range f.ps {
		if _, err := p.deps.Projections.(*project.Projections).WaitFor(context.Background(), in, entities.PublishedProjector, "entity."+id, res.Seq, 5*time.Second); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) eventually(what string, ok func() bool) {
	f.t.Helper()
	for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			f.t.Fatalf("never: %s", what)
		}
	}
}

func (f *fixture) told() []string {
	f.t.Helper()
	res, err := data.Find(service(tenant), f.ps[1].deps, data.Query{Entity: notifications.Entity, Limit: 50})
	if err != nil {
		return nil // no notification was sent yet
	}
	out := []string{}
	for _, r := range res.Records {
		var title, to string
		_ = json.Unmarshal(r["title"], &title)
		_ = json.Unmarshal(r["recipient"], &to)
		out = append(out, to+": "+title)
	}
	return out
}

// The seller's Billing opens and stops what a tenant pays for, over two
// processes: each step is told once, to the owner, and a stopped
// application can be read but not changed, until it is paid again.
func TestKeeper(t *testing.T) {
	f := setup(t)
	f.entity(seller, "crmCompany", map[string]string{"name": "text"})
	f.entity(seller, "billingItem", map[string]string{"name": "text", "rate": "text", "interval": "text", "active": "bool"})
	f.entity(seller, "billingSubscription", map[string]string{"customer": "text", "item": "text", "status": "text", "currentPeriodEnd": "dateTime", "cancelAtPeriodEnd": "bool",
		"rate": "text", "interval": "text", "discount": "text", "discountName": "text", "discountPercent": "number", "discountUntil": "dateTime"})
	f.entity(seller, "billingSettings", map[string]string{"currency": "text"})
	f.entity(tenant, "word", map[string]string{"text": "text"})
	admin := person(1, seller)
	create := func(in uint64, entity, id string, values map[string]any) features.ServiceResponse {
		return f.send(service(in), "record.create", id, map[string]any{"entity": entity, "values": values})
	}
	f.ok(create(seller, "crmCompany", "c1", map[string]any{"name": "Dana's shop"}))
	f.ok(create(seller, "billingItem", "i1", map[string]any{"name": "Write", "rate": "12.00", "interval": "month", "active": true}))
	f.ok(create(seller, "billingItem", "i2", map[string]any{"name": "An hour", "rate": "90.00", "interval": "none"}))
	until := f.now.Load().Add(30 * 24 * time.Hour)
	// a subscription from before anything was sold here is taken in too
	f.ok(create(seller, "billingSettings", "business", map[string]any{"currency": "eur"}))
	f.ok(create(seller, "billingSubscription", "sub_1", map[string]any{"customer": "c1", "item": "i1", "status": "active", "currentPeriodEnd": until.Format(time.RFC3339),
		"rate": "12.00", "interval": "month", "discount": "d1", "discountName": "Launch", "discountPercent": 50, "discountUntil": until.Format(time.RFC3339)}))
	shop, err := selling.Shop(t.Context(), f.ps[0].deps, seller)
	if b := shop.Bills["sub_1"]; err != nil || shop.Currency != "eur" || shop.Manages || b.Rate != "12.00" || b.Interval != "month" || b.Discount != "d1" || b.DiscountOff != 50 || !b.DiscountUntil.Equal(until.Truncate(time.Second)) {
		t.Fatalf("the shop: %+v, %v", shop, err)
	}
	// the sign-up page adds prices up, so it needs the number (forge 88k-2)
	if it := shop.Items; len(it) != 1 || it[0].Item != "i1" || it[0].Rate != "12.00" || it[0].Ended {
		t.Fatalf("what is sold: %+v", it)
	}

	s := f.ps[0].service
	f.ok(s.SetSeller(appcatalogservice.SetSellerArgs{ServiceArgs: admin, TenantID: seller}).Common)
	f.ok(s.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: admin, Item: "i1", App: "write"}).Common)
	var ready atomic.Bool // as serve has it, which starts this before the records can be read
	records := func(d data.Deps) data.Deps {
		if !ready.Load() {
			return data.Deps{}
		}
		return d
	}
	for _, p := range f.ps {
		p.keeper = selling.Start(t.Context(), selling.Deps{Records: func() data.Deps { return records(p.deps) }, Service: func() appcatalogservice.Service { return p.service },
			Owners: func(ctx context.Context, in uint64) ([]uint64, error) {
				return selling.Owners(authz.Installed())(ctx, in)
			},
			Changed: func(context.Context) (<-chan struct{}, error) { return nil, nil }, Every: 100 * time.Millisecond})
	}
	ready.Store(true)
	f.eventually("the subscription is known", func() bool {
		r := s.Sales(appcatalogservice.SalesArgs{ServiceArgs: admin})
		return r.Common.Code < 300 && len(r.Subscriptions) == 1 && r.Subscriptions[0].Customer == "Dana's shop"
	})
	if r := s.Sales(appcatalogservice.SalesArgs{ServiceArgs: admin}); len(r.Items) != 1 || r.Items[0].Price != "12.00 a month" {
		t.Errorf("what can be sold: %+v", r.Items)
	}
	f.ok(s.JoinSubscription(appcatalogservice.JoinSubscriptionArgs{ServiceArgs: admin, Subscription: "sub_1", TenantID: tenant}).Common)
	f.ok(f.send(person(owner, tenant), "record.create", "w1", map[string]any{"entity": "word", "values": map[string]any{"text": "kept"}}))

	// Payment fails: everything goes on, and the owner is told
	f.ok(f.send(service(seller), "record.update", "sub_1", map[string]any{"entity": "billingSubscription", "set": map[string]any{"status": "pastDue"}}))
	f.eventually("the owner is told", func() bool { return len(f.told()) == 1 })
	f.ok(f.send(person(owner, tenant), "record.create", "w2", map[string]any{"entity": "word", "values": map[string]any{"text": "in grace"}}))

	// Whoever is named has a seat, in both processes (forge 88j-5)
	if f.ps[1].keeper.Seated(tenant, owner, "words") {
		t.Error("the owner has a seat before they are named")
	}
	f.ok(s.SetSeat(appcatalogservice.SetSeatArgs{ServiceArgs: person(owner, tenant), App: "words", TenantID: tenant, UserID: owner, Given: true}).Common)
	f.eventually("the owner has a seat", func() bool {
		return f.ps[0].keeper.Seated(tenant, owner, "words") && f.ps[1].keeper.Seated(tenant, owner, "words")
	})
	if f.ps[0].keeper.Seated(tenant, 3, "words") || f.ps[0].keeper.Seated(seller, owner, "words") {
		t.Error("others have the owner's seat")
	}

	// Two weeks later it is held, in both processes
	later := f.now.Load().Add(catalog.Grace + time.Hour)
	f.now.Store(&later)
	f.eventually("the application is held", func() bool {
		return f.ps[0].keeper.Why(tenant, "words") != "" && f.ps[1].keeper.Why(tenant, "words") != ""
	})
	for who, as := range map[string]features.ServiceArgs{"the owner": person(owner, tenant), "the app": {Ctx: context.Background(), Principal: features.AppPrincipal(tenant, "words")}} {
		if r := f.send(as, "record.update", "w1", map[string]any{"entity": "word", "set": map[string]any{"text": "changed"}}); r.Code != 403 {
			t.Errorf("%s changed a held application: %d", who, r.Code)
		} else if who != "the app" && (r.ErrorCode != authz.HeldCode || !strings.Contains(r.Message, "Write")) {
			t.Errorf("%s is told %s %q", who, r.ErrorCode, r.Message)
		}
	}
	if res, err := data.Find(person(owner, tenant), f.ps[0].deps, data.Query{Entity: "word", Limit: 10}); err != nil || len(res.Records) != 2 {
		t.Errorf("a held application cannot be read: %v %v", res, err)
	}
	f.eventually("the owner is told that it stopped", func() bool { return len(f.told()) >= 2 })
	time.Sleep(500 * time.Millisecond) // both processes have looked again
	told := f.told()
	if len(told) != 2 || !slices.ContainsFunc(told, func(s string) bool { return s == "2: Write can only be read and exported now" }) || slices.ContainsFunc(told, func(s string) bool { return !strings.HasPrefix(s, "2: ") }) {
		t.Errorf("told %q", told)
	}

	// Paid: it works again
	f.ok(f.send(service(seller), "record.update", "sub_1", map[string]any{"entity": "billingSubscription", "set": map[string]any{"status": "active", "currentPeriodEnd": later.Add(30 * 24 * time.Hour).Format(time.RFC3339)}}))
	f.eventually("the application works again", func() bool {
		return f.ps[0].keeper.Why(tenant, "words") == "" && f.ps[1].keeper.Why(tenant, "words") == ""
	})
	f.ok(f.send(person(owner, tenant), "record.update", "w1", map[string]any{"entity": "word", "set": map[string]any{"text": "changed"}}))
}
