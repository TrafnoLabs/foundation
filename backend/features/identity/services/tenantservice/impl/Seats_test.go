package impl

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
)

// A tenant whose subscription is for a number of people takes no more of
// them, nobody loses their place when it is for fewer, and who has a paid
// seat is worked out from both (forge 79b-1).
func TestSeats(t *testing.T) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, identity.Models()...); err != nil {
		t.Fatal(err)
	}
	for id := range uint64(12) {
		if err := gdb.Create(&identity.User{Model: db.Model{ID: id + 1}, Username: fmt.Sprintf("u%d", id+1), Email: fmt.Sprintf("u%d@example.com", id+1), PasswordHash: "x"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []any{
		&identity.Tenant{Model: db.Model{ID: 1}, Name: "Northwind"}, &identity.Tenant{Model: db.Model{ID: 4}, Name: "Elsewhere"},
		&identity.Membership{TenantID: 1, UserID: 1},
	} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	seats := identity.Seats{}
	set := func(s identity.Seats) { mu.Lock(); seats = s; mu.Unlock() }
	identity.SetSeats(func(_ *gorm.DB, tenant uint64) (identity.Seats, error) {
		mu.Lock()
		defer mu.Unlock()
		if tenant != 1 {
			return identity.Seats{}, nil
		}
		return seats, nil
	})
	t.Cleanup(func() { identity.SetSeats(nil) })
	s := newService(WithDB(gdb), WithMaxGuests(2))
	args := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 1, TenantID: 1}}
	add := func(tenant, user uint64) features.ServiceResponse {
		return s.AddMember(tenantservice.AddMemberArgs{ServiceArgs: args, TenantID: tenant, UserID: user}).Common
	}
	guest := func(user uint64) features.ServiceResponse {
		return s.AddGuest(tenantservice.AddGuestArgs{ServiceArgs: args, TenantID: 1, Email: fmt.Sprintf("u%d@example.com", user)}).Common
	}
	want := func(what string, r features.ServiceResponse, code string) {
		t.Helper()
		if r.ErrorCode != code || (code == "") != (r.Code < 300) {
			t.Errorf("%s: %d %s %q, not %q", what, r.Code, r.ErrorCode, r.Message, code)
		}
	}
	paid := func(user uint64, yes bool) {
		t.Helper()
		if ok, err := identity.HasPaidSeat(gdb, 1, user); err != nil || ok != yes {
			t.Errorf("a paid seat for %d: %v %v", user, ok, err)
		}
	}
	list := func() tenantservice.MembersResponse {
		return s.Members(tenantservice.MembersArgs{ServiceArgs: args, TenantID: 1})
	}

	// One that pays for no seats takes whom it is given
	want("no subscription", add(1, 2), "")
	paid(1, false)
	want("a guest", guest(9), "")

	// Two at once for the last of three seats
	set(identity.Seats{Limited: true, Total: 3, Paid: 3})
	var wg sync.WaitGroup
	at := make([]features.ServiceResponse, 2)
	for i := range at {
		wg.Go(func() { at[i] = add(1, uint64(3+i)) })
	}
	wg.Wait()
	if (at[0].Code < 300) == (at[1].Code < 300) || at[0].ErrorCode+at[1].ErrorCode != "no_seat_left" {
		t.Fatalf("two for the last seat: %+v", at)
	}
	in := uint64(3)
	if at[0].Code >= 300 {
		in = 4
	}
	paid(in, true)
	paid(7-in, false)
	want("one who is in", add(1, in), "")
	want("elsewhere", add(4, 7-in), "")

	// Guests take none, five for each seat; one made a member takes one
	for _, u := range []uint64{8, 10} {
		want("a guest", guest(u), "")
	}
	want("a guest with no seat left", add(1, 9), "no_seat_left")
	if m := list(); !m.Guests[9] || !m.Seats.Limited || m.Seats.Total != 3 || m.Taken != 3 || len(m.Unseated) != 0 {
		t.Errorf("after refusing the guest: %+v", m)
	}
	set(identity.Seats{Limited: true, Total: 4, Paid: 4})
	want("the guest with a seat", add(1, 9), "")
	if m := list(); m.Guests[9] || m.Taken != 4 {
		t.Errorf("the guest is a member: %+v", m)
	}

	// Fewer than there are: nobody goes, nobody comes, and the ones who came
	// in first have them; the guest came in last, whenever they were a guest
	set(identity.Seats{Limited: true, Total: 3, Paid: 2})
	paid(2, true)
	paid(in, false)
	if m := list(); m.Taken != 4 || len(m.Unseated) != 1 || !m.Unseated[9] {
		t.Errorf("with one seat too few: %+v", m.Unseated)
	}
	want("one more", add(1, 7-in), "no_seat_left")
	paid(10, false)

	// Stopped: nobody has one, everybody stays
	set(identity.Seats{Limited: true})
	paid(1, false)
	want("after it ended", add(1, 7-in), "no_seat_left")
	want("a guest after it ended", guest(11), "too_many_guests")
	if m := list(); m.Taken != 4 {
		t.Errorf("people left: %+v", m)
	}
}
