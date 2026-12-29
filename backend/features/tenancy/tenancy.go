// Package tenancy is what this process knows about tenants that were
// deleted (forge 88k-10, documentation/MultiTenant.md › Deleting a
// tenant) or suspended (forge 88k-5, › Suspending a tenant), which are
// closed alike. A tenant that was deleted is closed: nothing in it runs or can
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

// State is a tenant that is, or was, deleted or suspended.
type State struct {
	Tenant uint64
	// Closed says nothing in it runs or can be read.
	Closed bool
	// Suspended says it is closed only until somebody lifts it: its people
	// and all else stay as they are.
	Suspended bool
	// Gone says its data is being removed, or has been.
	Gone bool
	// OpenSince is when it was brought back or lifted; zero while it is
	// closed.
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
// still there, or is suspended.
func Closed(tenant uint64) bool { s := of(tenant); return s.Closed || s.Gone }

// Suspended tells whether the tenant is closed because it was suspended.
func Suspended(tenant uint64) bool { return of(tenant).Suspended }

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

// OpenSince is when the tenant was last brought back or lifted, zero if it never was:
// what was due before then is not made up for.
func OpenSince(tenant uint64) time.Time { return of(tenant).OpenSince }

// Person is somebody whose account is, or was, deleted (forge 88k-9): while
// it is closed nothing is done as them, their agents included, though all of
// it can be brought back; once Gone there is no way back.
type Person struct {
	User uint64
	Gone bool
}

var people atomic.Pointer[map[uint64]Person]

// SetPeople replaces what is known of people who deleted their account.
func SetPeople(all []Person) {
	m := make(map[uint64]Person, len(all))
	for _, p := range all {
		m[p.User] = p
	}
	people.Store(&m)
}

// PersonClosed tells whether any of users deleted their account, whether or
// not what was theirs is still there. 0 is nobody.
func PersonClosed(users ...uint64) bool {
	m := people.Load()
	if m == nil || len(*m) == 0 {
		return false
	}
	for _, u := range users {
		if _, ok := (*m)[u]; ok && u != 0 {
			return true
		}
	}
	return false
}

// PersonGone tells whether what was the user's is being removed, or has been.
func PersonGone(user uint64) bool {
	if m := people.Load(); m != nil {
		return (*m)[user].Gone
	}
	return false
}
