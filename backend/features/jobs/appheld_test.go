package jobs_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
)

// An app that is held (forge 88j-3: its subscription stopped) starts no
// trigger and runs no job, on every runner; once it is not, what happened
// meanwhile and the jobs that waited run once, and the times its schedule
// passed do not.
func TestAppHeld(t *testing.T) {
	f := setup(t, fast)
	f.publishGraph("g-other", action("other", nil))
	f.publishGraph("g-own", action("own", nil))
	f.notes(map[string]map[string]any{
		"noted": node("event", "records.onChanged", map[string]any{"entity": "note", "events": []string{"created"}}),
		"tick":  node("event", livenodes.OnSchedule, map[string]any{"every": "1s"}),
	})
	for _, n := range []string{"a", "b"} {
		f.startWith(jobs.Options{Name: n, AckWait: time.Second, Discover: 200 * time.Millisecond, HeldWait: 300 * time.Millisecond})
	}
	f.addNote("n1", "before")
	f.hits.wait(t, "noted", 1, 5*time.Second)
	f.hits.wait(t, "tick", 1, 5*time.Second)

	var held atomic.Bool
	held.Store(true)
	authz.SetHolds(func(tenant uint64, app string) string {
		if held.Load() && tenant == 1 && app == "notes" {
			return "Notes can be read and exported but not changed."
		}
		return ""
	})
	defer authz.SetHolds(nil)
	time.Sleep(600 * time.Millisecond) // every runner has seen it
	ticks := len(f.hits.named("tick"))
	f.addNote("n2", "meanwhile")
	f.enqueue(jobs.Request{ID: "own", Graph: "g-own", App: "notes"})
	f.enqueue(jobs.Request{ID: "other", Graph: "g-other"})
	f.hits.wait(t, "other", 1, 5*time.Second)
	time.Sleep(2500 * time.Millisecond)
	if n, o, k := len(f.hits.named("noted")), len(f.hits.named("own")), len(f.hits.named("tick")); n != 1 || o != 0 || k != ticks {
		t.Fatalf("while held: %d notes, %d own jobs, %d ticks more", n, o, k-ticks)
	}

	held.Store(false)
	f.hits.wait(t, "noted", 2, 5*time.Second)
	f.hits.wait(t, "own", 1, 5*time.Second)
	f.hits.wait(t, "tick", ticks+1, 5*time.Second)
	time.Sleep(700 * time.Millisecond)
	if n, o, k := len(f.hits.named("noted")), len(f.hits.named("own")), len(f.hits.named("tick")); n != 2 || o != 1 || k > ticks+3 {
		t.Errorf("after: %d notes, %d own jobs, %d ticks more", n, o, k-ticks)
	}
}
