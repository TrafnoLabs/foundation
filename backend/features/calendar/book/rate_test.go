package calendarbook

import (
	"context"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// The rate limit is a token bucket in KV: the burst passes, the next is
// refused with a wait, and time refills it.
func TestTake(t *testing.T) {
	srv := natsd.StartTest(t)
	ctx := context.Background()
	kv, err := srv.JS().CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "gtm_book_rate_test"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		if ok, _, err := Take(ctx, kv, "book.p.ip", 0.1, 3, now); err != nil || !ok {
			t.Fatalf("try %d within the burst: %v %v", i, ok, err)
		}
	}
	ok, wait, err := Take(ctx, kv, "book.p.ip", 0.1, 3, now)
	if err != nil || ok || wait <= 0 || wait > 10*time.Second {
		t.Fatalf("past the burst: %v %v %v", ok, wait, err)
	}
	if ok, _, _ := Take(ctx, kv, "book.p.other", 0.1, 3, now); !ok {
		t.Error("another visitor shares the bucket")
	}
	if ok, _, _ := Take(ctx, kv, "book.p.ip", 0.1, 3, now.Add(11*time.Second)); !ok {
		t.Error("not refilled after 11 seconds")
	}
}
