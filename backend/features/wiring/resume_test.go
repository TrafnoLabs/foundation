package wiring

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/project"
)

// What an upgrade changes after a restart is handled though nobody opens
// what reads it, in every tenant and the global one; what never ran in a
// tenant is not started there; and a tenant that fails is tried again
// (forge 099-178).
func TestChangesAfterARestartAreHandled(t *testing.T) {
	kept := resumeAgain
	resumeAgain = 50 * time.Millisecond
	t.Cleanup(func() { resumeAgain = kept })

	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, apps.Models()...); err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry()
	manifests.Contribute(reg, func() manifests.Deps { return manifests.Deps{} })
	js, ctx := natsd.StartTest(t).JS(), t.Context()
	commit := func(tenant uint64, event string, data any) {
		t.Helper()
		target := live.Target{Area: live.AreaDefinitions, Type: manifests.TargetType, ID: "shop"}
		d, _ := json.Marshal(data)
		raw, _ := json.Marshal(live.Event{Type: event, TenantID: tenant, Target: target, Data: d})
		if _, err := js.Publish(ctx, target.Subject(tenant, event), raw); err != nil {
			t.Fatal(err)
		}
	}
	const unused = 7
	ran := []uint64{foundation.LocalTenantID, foundation.GlobalTenantID}
	follow := func(p *project.Projections) func(foundation.ServiceArgs) error {
		return func(args foundation.ServiceArgs) error {
			return manifests.Follow(args, manifests.Deps{Projections: p, DB: gdb})
		}
	}
	// waiting is how many events a consumer has not handled, -1 without one
	waiting := func(tenant uint64, consumer string) int {
		c, err := js.Consumer(ctx, live.StreamName(tenant, live.AreaDefinitions), consumer)
		if err != nil {
			return -1
		}
		i := c.CachedInfo()
		return int(i.NumPending) + i.NumAckPending
	}
	follower, projector := project.FollowerName(db.Named(manifests.Follower, gdb)), "prj_apps_app"
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
	}

	before := project.New(js, reg)
	t.Cleanup(before.Close)
	for _, id := range append(ran, unused) {
		if _, err := before.Stream(ctx, id, live.AreaDefinitions); err != nil {
			t.Fatal(err)
		}
		commit(id, manifests.EventCreated, map[string]any{"manifest": map[string]any{"id": "shop", "name": "Shop"}})
	}
	for _, id := range ran {
		if err := follow(before)(foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(id)}); err != nil {
			t.Fatal(err)
		}
		if err := before.Settle(ctx, id, manifests.DraftProjector); err != nil {
			t.Fatal(err)
		}
		until("the app was not copied", func() bool { return waiting(id, follower) == 0 })
	}
	before.Close()
	time.Sleep(100 * time.Millisecond) // its consumers have stopped

	after := project.New(js, reg)
	t.Cleanup(after.Close)
	for _, id := range ran { // the upgrade
		commit(id, manifests.EventInfoSet, map[string]any{"name": "Storefront"})
	}
	if n := waiting(foundation.LocalTenantID, follower); n != 1 {
		t.Fatalf("%d events wait before the followers resume, want 1", n)
	}
	failures := 2
	fails := func(foundation.ServiceArgs) error {
		if failures--; failures >= 0 {
			return errors.New("not now")
		}
		return nil
	}
	Resume(ctx, after, func() ([]uint64, error) { return []uint64{foundation.LocalTenantID, unused}, nil }, follow(after), fails)
	if failures >= 0 {
		t.Error("a tenant that failed was not tried again")
	}
	for _, id := range ran {
		for _, c := range []string{follower, projector} {
			until(c+" still has events waiting", func() bool { return waiting(id, c) == 0 })
		}
		var row apps.AppRow
		if err := gdb.Where("tenant_id = ? AND app_id = ?", id, "shop").First(&row).Error; err != nil || row.Name != "Storefront" {
			t.Errorf("tenant %d's copy is named %q (%v)", id, row.Name, err)
		}
	}
	for _, c := range []string{follower, projector} {
		if waiting(unused, c) >= 0 {
			t.Errorf("%s was made in a tenant where it never ran", c)
		}
	}
}
