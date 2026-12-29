package trial_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"github.com/samber/oops"
)

func TestRoom(t *testing.T) {
	ctx := context.Background()
	t.Cleanup(func() { trial.Set(nil); trial.SetStored(nil) })
	asked, stored, broken := 0, int64(1<<30-100), error(nil)
	trial.SetStored(func(context.Context, uint64) (int64, error) { asked++; return stored, broken })
	if err := trial.Room(ctx, 5, 1<<40); err != nil || asked != 0 || trial.In(5) {
		t.Fatalf("a tenant in no trial: %v, measured %d times", err, asked)
	}
	trial.Set(map[uint64]trial.Limits{5: {StorageMB: 1024, Jobs: 5}, 6: {}})
	if err := trial.Room(ctx, 6, 1<<40); err != nil {
		t.Fatalf("0 is no limit: %v", err)
	}
	for i, want := range []bool{true, true, false, false} {
		err := trial.Room(ctx, 5, 50)
		if (err == nil) != want {
			t.Fatalf("%d: %v", i, err)
		}
		if err == nil {
			continue
		}
		o, _ := oops.AsOops(err)
		if !trial.Refused(err) || o.Code() != "trial_storage" || !strings.Contains(o.Public(), "1 GB") || !strings.Contains(o.Public(), "Start now") {
			t.Fatalf("refused with %v %q", o.Code(), o.Public())
		}
	}
	if asked != 1 {
		t.Errorf("measured %d times", asked)
	}
	trial.SetStored(func(context.Context, uint64) (int64, error) { return 0, errors.New("down") })
	if err := trial.Room(ctx, 5, 1); err != nil {
		t.Errorf("what cannot be measured stops nobody: %v", err)
	}
	if trial.JobsOf(5, 8) != 5 || trial.JobsOf(5, 2) != 2 || trial.JobsOf(7, 8) != 8 || trial.JobsOf(6, 8) != 8 {
		t.Error("jobs")
	}
	trial.Set(nil)
	if err := trial.Room(ctx, 5, 1<<40); err != nil {
		t.Errorf("once it paid: %v", err)
	}
}
