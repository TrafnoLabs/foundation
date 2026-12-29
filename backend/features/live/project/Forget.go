package project

import (
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
)

// Forget stops this process's projectors and followers of a tenant and
// lets go of its streams and buckets, before they are removed (forge
// 88k-10). Nothing makes them again: the tenant is tenancy.Gone.
func (p *Projections) Forget(tenant uint64) {
	prefix := strconv.FormatUint(tenant, 10) + "/"
	p.mu.Lock()
	for key, c := range p.running {
		if strings.HasPrefix(key, prefix) {
			c.Stop()
			delete(p.running, key)
		}
	}
	for name := range p.streams {
		if id, ok := natsd.TenantOfName(name); ok && id == tenant {
			delete(p.streams, name)
		}
	}
	for name := range p.buckets {
		if id, ok := natsd.TenantOfName(name); ok && id == tenant {
			delete(p.buckets, name)
		}
	}
	p.mu.Unlock()
	p.shared.mu.Lock()
	defer p.shared.mu.Unlock()
	for name, f := range p.shared.by {
		if id, ok := natsd.TenantOfName(name); ok && id == tenant {
			f.end()
			delete(p.shared.by, name)
		}
	}
}
