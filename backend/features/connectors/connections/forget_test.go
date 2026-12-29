package connections_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/connectors/connectorstest"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// A person's own connections go with their account: ended at the service,
// their secrets forgotten and their events erased, those they had deleted
// themselves too. The tenant's, and somebody else's, stay.
func TestForget(t *testing.T) {
	f := setup(t)
	f.serve(connectorstest.Options("s", nil))
	f.online("test.secure")
	f.keep()
	mk := func(owner, name string) string {
		return f.create(map[string]any{"type": "test.secure", "name": name, "owner": owner, "settings": map[string]any{"user": name}, "secrets": map[string]any{"password": secret}}).ID
	}
	mine, old := mk("me", "ann's"), mk("me", "ann's old")
	shared := mk("tenant", "the shop's")
	f.ok("connection.delete", old, map[string]any{})
	for end := time.Now().Add(3 * time.Second); f.secrets.count() > 2 && time.Now().Before(end); { // the follower is there
		time.Sleep(10 * time.Millisecond)
	}
	var told []string
	for range 2 {
		if err := connections.Forget(t.Context(), f.deps, 1, 1, func(ids []string) error { told = append(told, ids...); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if len(told) != 2 {
		t.Errorf("told of %v, want %v", told, []string{mine, old})
	}
	if left, err := connections.Kept(t.Context(), f.deps, 1, 1); err != nil || len(left) != 0 {
		t.Errorf("left: %v %v", left, err)
	}
	if v, ok, _ := f.p.Get(t.Context(), 1, connections.Projector, connections.TargetType+"."+shared); !ok || v.Value == nil {
		t.Error("the tenant's connection went too")
	}
	if n := f.secrets.count(); n != 1 {
		t.Errorf("%d secrets are kept, want the tenant's", n)
	}
	stream, err := f.p.Stream(t.Context(), 1, live.AreaDefinitions)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := stream.Info(t.Context())
	for seq := info.State.FirstSeq; seq <= info.State.LastSeq; seq++ {
		if m, err := stream.GetMsg(t.Context(), seq); err == nil && bytes.Contains(m.Data, []byte("ann's")) {
			t.Errorf("event %d is still there: %.200s", seq, m.Data)
		}
	}
}
