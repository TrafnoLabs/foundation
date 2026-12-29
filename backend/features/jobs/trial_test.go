package jobs_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
)

// most is how many of the runs overlapped.
func most(list []hit) int {
	n := 0
	for _, a := range list {
		n = max(n, len(slices.DeleteFunc(slices.Clone(list), func(b hit) bool { return b.Start.After(a.Start) || !b.End.After(a.Start) })))
	}
	return n
}

// A trial's jobs wait their turn and all run (forge 88k-5b), an assignment's
// turns with a limit of their own.
func TestTrialRunsFewAtOnce(t *testing.T) {
	trial.Set(map[uint64]trial.Limits{features.LocalTenantID: {Jobs: 3, Assignments: 1}})
	t.Cleanup(func() { trial.Set(nil) })
	f := setup(t, fast)
	f.publishGraph("work", action("work", map[string]any{"sleepMs": 150}))
	f.publishGraph(trial.TurnGraph, action("turn", map[string]any{"sleepMs": 150}))
	f.start("a", time.Second)
	for i := range 9 {
		f.enqueue(jobs.Request{ID: fmt.Sprintf("w%d", i), Graph: "work"})
	}
	if n := most(f.hits.wait(t, "work", 9, 15*time.Second)); n > 3 {
		t.Errorf("%d jobs at once", n)
	}
	for i := range 3 {
		f.enqueue(jobs.Request{ID: fmt.Sprintf("t%d", i), Graph: trial.TurnGraph})
	}
	if n := most(f.hits.wait(t, "turn", 3, 20*time.Second)); n > 1 {
		t.Errorf("%d turns at once", n)
	}
	trial.Set(nil) // it paid
	for i := range 6 {
		f.enqueue(jobs.Request{ID: fmt.Sprintf("p%d", i), Graph: trial.TurnGraph})
	}
	if n := most(f.hits.wait(t, "turn", 9, 10*time.Second)[3:]); n < 2 {
		t.Errorf("%d turns at once after paying", n)
	}
}
