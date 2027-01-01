package natsd_test

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
)

// A key that is written over and over is there each time the keys are listed
func TestKeysWhileWritten(t *testing.T) {
	js, ctx := natsd.StartTest(t).JS(), context.Background()
	kv, err := js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: "busy", History: 1}))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		_, _ = kv.Put(ctx, "k"+strconv.Itoa(i), []byte("x"))
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_, _ = kv.Put(ctx, "k0", []byte("y"))
			}
		}
	}()
	defer func() { close(stop); <-done }()
	for range 2000 {
		keys, err := natsd.Keys(ctx, js, "busy")
		if err != nil || len(keys) != 20 || !slices.Contains(keys, "k0") {
			t.Fatalf("%d keys %v", len(keys), err)
		}
	}
	if keys, err := natsd.Keys(ctx, js, "none"); err != nil || len(keys) != 0 {
		t.Fatalf("no bucket: %v %v", keys, err)
	}
}
