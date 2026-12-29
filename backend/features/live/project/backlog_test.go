package project

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
)

// Something just made is read as soon as it is folded, however much more
// waits behind it in the stream (forge 099-107).
func TestReadBeforeTheRestIsFolded(t *testing.T) {
	js, ctx := natsd.StartTest(t).JS(), t.Context()
	reg := extensions.NewRegistry()
	live.Projectors.Register(reg, live.Projector{Descriptor: extensions.Descriptor{ID: "slow"}, Area: live.AreaRecords, Types: []string{"task"},
		Fold: func(live.Fold) (json.RawMessage, error) {
			time.Sleep(10 * time.Millisecond)
			return json.RawMessage(`{}`), nil
		}})
	p := New(js, reg)
	t.Cleanup(p.Close)
	if _, err := p.Stream(ctx, 1, live.AreaRecords); err != nil {
		t.Fatal(err)
	}
	make := func(id string) uint64 {
		t.Helper()
		target := live.Target{Area: live.AreaRecords, Type: "task", ID: id}
		raw, _ := json.Marshal(live.Event{Type: "created", Target: target, TenantID: 1})
		ack, err := js.Publish(ctx, target.Subject(1, "created"), raw)
		if err != nil {
			t.Fatal(err)
		}
		return ack.Sequence
	}
	for i := range 40 { // 0.4 s of folding first, longer than erasedAfter
		make(fmt.Sprintf("before%d", i))
	}
	seq := make("mine")
	for i := range 500 { // and 5 s after it
		make(fmt.Sprintf("after%d", i))
	}
	began := time.Now()
	v, err := p.WaitFor(ctx, 1, "slow", "task.mine", seq, 20*time.Second)
	if took := time.Since(began); err != nil || v.Seq != seq || took > 3*time.Second {
		t.Errorf("read at %d after %s (%v), want %d without waiting for the rest", v.Seq, took, err, seq)
	}
}
