// Package tenancy is what this process knows about tenants that were
// deleted (forge 88k-10, documentation/MultiTenant.md › Deleting a
// tenant). A tenant that was deleted is closed: nothing in it runs or can
// be read, though all of it is still there and can be brought back. Once its
// data is being removed it is gone: nothing may make a stream, bucket or
// connection for it again. Every process keeps the list current
// (features/identity/removal); one that never set it closes nothing.
package tenancy

import (
	"errors"
	"sync/atomic"
	"time"
)

// State is a tenant that is, or was, deleted.
type State struct {
	Tenant uint64
	// Closed says nothing in it runs or can be read.
	Closed bool
	// Gone says its data is being removed, or has been.
	Gone bool
	// OpenSince is when it was brought back; zero while it is closed.
	OpenSince time.Time
}

// ErrGone is what reaching the data of a tenant that is being removed gives.
var ErrGone = errors.New("this tenant was deleted")

var known atomic.Pointer[map[uint64]State]

// Set replaces what is known.
func Set(all []State) {
	m := make(map[uint64]State, len(all))
	for _, s := range all {
		m[s.Tenant] = s
	}
	known.Store(&m)
}

func of(tenant uint64) State {
	if m := known.Load(); m != nil {
		return (*m)[tenant]
	}
	return State{}
}

// Closed tells whether the tenant was deleted, whether or not its data is
// still there.
func Closed(tenant uint64) bool { s := of(tenant); return s.Closed || s.Gone }

// AnyClosed tells whether any tenant is closed.
func AnyClosed() bool {
	if m := known.Load(); m != nil {
		for _, s := range *m {
			if s.Closed || s.Gone {
				return true
			}
		}
	}
	return false
}

// Gone tells whether the tenant's data is being removed, or has been.
func Gone(tenant uint64) bool { return of(tenant).Gone }

// OpenSince is when the tenant was last brought back, zero if it never was:
// what was due before then is not made up for.
func OpenSince(tenant uint64) time.Time { return of(tenant).OpenSince }
