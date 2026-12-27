package installs

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/live"
)

type watched struct {
	live.Store
	tenants atomic.Int32
}

func (w *watched) Watch(context.Context, uint64, string, string) (<-chan *live.Entry, error) {
	w.tenants.Add(1)
	c := make(chan *live.Entry, 1)
	c <- nil
	close(c)
	return c, nil
}

// A call for no tenant, such as reading the deployment's own settings, opens
// no watch: tenant 0 has no NATS account, so it failed at every such call.
func TestNoTenantInstallsNothing(t *testing.T) {
	store := &watched{}
	c := cacheOf(store)
	if got := c.installed(0); len(got) != 0 || store.tenants.Load() != 0 {
		t.Fatalf("installs of no tenant: %v, %d watches", got, store.tenants.Load())
	}
	if c.installed(1); store.tenants.Load() != 1 {
		t.Fatalf("a tenant's installs opened %d watches, want 1", store.tenants.Load())
	}
}
