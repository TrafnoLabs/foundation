package jobs_test

import (
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
)

// Nothing runs in a deleted tenant (forge 88k-10): its jobs wait and its
// schedules pass. Brought back, each job runs once and the times that passed
// are not made up for. Once its data is being removed nothing more is done
// for it.
func TestClosedTenant(t *testing.T) {
	defer tenancy.Set(nil)
	f := setup(t, fast)
	f.publishGraph("g-before", action("before", nil))
	f.publishGraph("g-while", action("while", nil))
	f.notes(map[string]map[string]any{"tick": node("event", livenodes.OnSchedule, map[string]any{"every": "1s"})})
	a := f.startWith(jobs.Options{Name: "a", AckWait: time.Second, Discover: 200 * time.Millisecond, HeldWait: 200 * time.Millisecond})
	f.enqueue(jobs.Request{ID: "before", Graph: "g-before"})
	f.hits.wait(t, "before", 1, 5*time.Second)
	f.hits.wait(t, "tick", 1, 5*time.Second)

	// Its time comes while the tenant is deleted
	f.enqueue(jobs.Request{ID: "while", Graph: "g-while", RunAt: time.Now().Add(1500 * time.Millisecond)})
	id := uint64(features.LocalTenantID)
	tenancy.Set([]tenancy.State{{Tenant: id, Closed: true}})
	time.Sleep(300 * time.Millisecond) // what had started ends
	ticks := len(f.hits.named("tick"))
	time.Sleep(4 * time.Second)
	if n := len(f.hits.named("while")); n != 0 || len(f.hits.named("tick")) != ticks {
		t.Fatalf("work ran in a deleted tenant: %d jobs, %d ticks", n, len(f.hits.named("tick"))-ticks)
	}

	tenancy.Set([]tenancy.State{{Tenant: id, OpenSince: time.Now()}})
	f.hits.wait(t, "while", 1, 5*time.Second)
	f.hits.wait(t, "tick", ticks+1, 5*time.Second)
	if n := len(f.hits.named("tick")) - ticks; n > 2 {
		t.Fatalf("%d of the times that passed were made up for", n)
	}
	time.Sleep(500 * time.Millisecond)
	if n := len(f.hits.named("while")); n != 1 {
		t.Fatalf("the waiting job ran %d times", n)
	}

	// Its data is being removed: no process serves it, and its projections
	// let go of it
	tenancy.Set([]tenancy.State{{Tenant: id, Closed: true, Gone: true}})
	a.p.Forget(id)
	if _, err := a.p.JetStreamFor(args().Context(), id); err == nil {
		t.Fatal("the tenant's streams can still be reached")
	}
	ticks = len(f.hits.named("tick"))
	time.Sleep(2500 * time.Millisecond)
	if n := len(f.hits.named("tick")); n != ticks {
		t.Fatalf("a removed tenant's schedule ran %d times", n-ticks)
	}
}
