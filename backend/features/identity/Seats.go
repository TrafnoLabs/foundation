package identity

import (
	"slices"
	"sync/atomic"

	"gorm.io/gorm"
)

// Seats (forge 79b-1, MultiTenant.md › Built in forge 79b-1): a tenant whose
// subscription is for a number of people has that many members and no more.
// Who may come in is decided by Admit, which every way in runs; what a
// subscription holds is the application catalog's to say (SetSeats). Nobody
// loses their place when it holds fewer than there are.

// GuestsPerSeat is how many guests a tenant with seats may have for each,
// those of its spaces apart, which have an allowance of their own.
const GuestsPerSeat = 5

// Seats are what a tenant's subscriptions hold for its members.
type Seats struct {
	Limited bool // false: as many as there are
	Total   int
	Paid    int // those of Total that are no free trial's
}

var seatsOf atomic.Pointer[func(tx *gorm.DB, tenant uint64) (Seats, error)]

// SetSeats sets what reads a tenant's seats, inside the transaction it is
// given; nil, as in a server that sells nothing, limits nobody.
func SetSeats(f func(tx *gorm.DB, tenant uint64) (Seats, error)) {
	if f == nil {
		seatsOf.Store(nil)
		return
	}
	seatsOf.Store(&f)
}

// SeatsOf are the tenant's seats, read inside tx.
func SeatsOf(tx *gorm.DB, tenant uint64) (Seats, error) {
	f := seatsOf.Load()
	if f == nil {
		return Seats{}, nil
	}
	return (*f)(tx, tenant)
}

// members are the tenant's members, whoever came in first, first.
func members(tx *gorm.DB, tenant uint64) (out []uint64, err error) {
	err = tx.Session(&gorm.Session{NewDB: true}).Model(&Membership{}).Where("tenant_id = ? AND kind = ?", tenant, KindMember).Order("id").Pluck("user_id", &out).Error
	return out, err
}

// Seated are the tenant's members in the order they came in, and how many
// of them, from the first, have a seat: all of them where nothing limits it.
func Seated(tx *gorm.DB, tenant uint64) (people []uint64, seated int, s Seats, err error) {
	if s, err = SeatsOf(tx, tenant); err != nil {
		return
	}
	if people, err = members(tx, tenant); err != nil {
		return
	}
	if seated = len(people); s.Limited {
		seated = min(seated, s.Total)
	}
	return
}

// HasPaidSeat tells whether a business pays for the user's seat in the
// tenant: they are a member, among the first its paid subscriptions have
// seats for. A tenant that pays for no seats, a free trial, a guest and a
// helper have none.
func HasPaidSeat(tx *gorm.DB, tenant, user uint64) (bool, error) {
	s, err := SeatsOf(tx, tenant)
	if err != nil || s.Paid == 0 || user == 0 {
		return false, err
	}
	people, err := members(tx, tenant)
	return slices.Contains(people[:min(len(people), s.Paid)], user), err
}

// seatFor refuses the user a place among the tenant's members when its seats
// are taken; tx holds its row (LockTenant), so of two at once for the last
// one, one is refused.
func seatFor(tx *gorm.DB, tenant, user uint64) error {
	s, err := SeatsOf(tx, tenant)
	if err != nil || !s.Limited {
		return err
	}
	people, err := members(tx, tenant)
	if err != nil || slices.Contains(people, user) || len(people) < s.Total {
		return err
	}
	switch s.Total {
	case 0:
		return Refuse("no_seat_left", "The subscription that pays for the people here has ended. Everybody who is in stays, and nobody new comes in until it is paid again")
	case 1:
		return Refuse("no_seat_left", "The one seat here is taken. Add a seat in Administration › Tenants first, or take somebody out")
	}
	return Refuse("no_seat_left", "All %d seats here are taken. Add a seat in Administration › Tenants first, or take somebody out", s.Total)
}
