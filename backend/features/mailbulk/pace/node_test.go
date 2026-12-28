package pace_test

import (
	"context"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/pace"
	"github.com/nats-io/nats.go/jetstream"
)

// A connection held to a month gets no more than is left of it, and is told
// when the next one starts; another connection is held to nothing.
func TestMonthLeft(t *testing.T) {
	srv := natsd.StartTest(t)
	left, more := 30, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	reg := extensions.NewRegistry()
	reg.Declare(cognition.Nodes)
	pace.Contribute(reg, func() pace.JetStreamFor {
		return func(context.Context, uint64) (jetstream.JetStream, error) { return srv.JS(), nil }
	}, func(_ context.Context, _ uint64, connection string) (int, time.Time, bool, error) {
		return left, more, connection == "axiom", nil
	})
	node := cognition.Nodes.All(reg)[0]
	take := func(connection string) (float64, string) {
		t.Helper()
		x := &cognition.Exec{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(1)}}
		out, _, err := node.Run(x, cognition.Values{"connection": connection, "count": float64(50)})
		if err != nil {
			t.Fatal(err)
		}
		return out["granted"].(float64), out["resumeAt"].(string)
	}
	if n, _ := take("axiom"); n != 30 {
		t.Errorf("granted %v of the 30 left", n)
	}
	left = 0
	if n, at := take("axiom"); n != 0 || at != "2027-01-01T00:00:00Z" {
		t.Errorf("granted %v until %q with nothing left", n, at)
	}
	if n, _ := take("own"); n != 50 {
		t.Errorf("a provider of one's own granted %v", n)
	}
}
