package connections_test

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connectorstest"
)

// A change to a connection's settings or secrets is what the very next
// call works with, though a session was open; a call after no change, or
// after a new name alone, keeps the session (forge 099-101).
func TestAChangedConnectionTakesEffectAtOnce(t *testing.T) {
	f := setup(t)
	o := connectorstest.Options("revision", nil)
	var mu sync.Mutex
	var opened []string
	for i := range o.Impls {
		open := o.Impls[i].Open
		o.Impls[i].Open = func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
			var st connectorstest.Settings
			_ = json.Unmarshal(conn.Settings, &st)
			mu.Lock()
			opened = append(opened, st.User+"/"+st.Password)
			mu.Unlock()
			return open(ctx, conn)
		}
	}
	f.serve(o)
	f.online("test.secure")
	c := f.create(map[string]any{"type": "test.secure", "name": "Support", "settings": map[string]any{"user": "u"}, "secrets": map[string]any{"password": "one"}})
	check := func(what string, want ...string) {
		t.Helper()
		for range 2 {
			if _, e := f.call(args(), c.ID, "echo", `{"text":"x"}`); e != nil {
				t.Fatalf("%s: %v", what, e)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		if !slices.Equal(opened, want) {
			t.Fatalf("%s: sessions were opened with %v, not %v", what, opened, want)
		}
	}
	check("made", "u/one")
	f.connection(c.ID, f.ok("connection.update", c.ID, map[string]any{"settings": map[string]any{"user": "v"}}).Seq)
	check("other settings", "u/one", "v/one")
	f.connection(c.ID, f.ok("connection.update", c.ID, map[string]any{"secrets": map[string]any{"password": "two"}}).Seq)
	check("another secret", "u/one", "v/one", "v/two")
	f.connection(c.ID, f.ok("connection.rename", c.ID, map[string]any{"name": "Help desk"}).Seq)
	check("another name", "u/one", "v/one", "v/two")
	// A secret that is refused now, though the session opened before it worked
	f.connection(c.ID, f.ok("connection.update", c.ID, map[string]any{"secrets": map[string]any{"password": "wrong"}}).Seq)
	if _, e := f.call(args(), c.ID, "echo", `{"text":"x"}`); e == nil || e.Code != connectors.CodeAuth {
		t.Fatalf("a refused secret still works: %v", e)
	}
}
