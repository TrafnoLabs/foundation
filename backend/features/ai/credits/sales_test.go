package credits_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/ai/credits"
)

// What was paid is given once, however often and in however many processes
// it is heard, and money that goes back takes what is left with it.
func TestFollowingASale(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	s := credits.Sale{ID: "1", Tenant: 5, Buyer: "Ada", Credits: 1000, Paid: "10.00"}
	follow := func() {
		t.Helper()
		if err := f.d.Follow(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() { follow() })
	}
	wg.Wait()
	if v := f.look(5); v.Given != 1000 || len(v.Grants) != 1 || v.Free {
		t.Fatalf("%+v", v)
	}
	// 600 used: of a refund of half, 400 are left to take back
	for range 3 {
		if err := f.ask(5, "m", 100_000); err != nil {
			t.Fatal(err)
		}
	}
	left := f.look(5).Left
	if left < 390 || left > 400 {
		t.Fatalf("%v left", left)
	}
	s.Refunds = []credits.Refund{{ID: "re_1", Credits: 500}}
	follow()
	follow()
	v := f.look(5)
	if v.Left >= 1 || v.Left < 0 || len(v.Grants) != 2 {
		t.Fatalf("%+v", v)
	}
	// Bought again, the old refund takes nothing more; a second one of it
	// takes nothing either and is not shown
	s2 := credits.Sale{ID: "2", Tenant: 5, Credits: 2000, Paid: "20.00"}
	if err := f.d.Follow(ctx, s2); err != nil {
		t.Fatal(err)
	}
	follow()
	if v := f.look(5); int(v.Left) != 2000 || len(v.Grants) != 3 {
		t.Fatalf("%+v", v)
	}
	// The refund failed after all: what it took comes back, once
	s.Refunds[0].Back = true
	follow()
	follow()
	if v := f.look(5); int(v.Left) != int(left)+2000 {
		t.Fatalf("%+v, %v before", v, left)
	}
	// A dispute lost after a refund takes the rest
	s2.Refunds, s2.Lost = []credits.Refund{{ID: "re_2", Credits: 500}}, "dp_1"
	for range 2 {
		if err := f.d.Follow(ctx, s2); err != nil {
			t.Fatal(err)
		}
	}
	if v := f.look(5); int(v.Left) != int(left) {
		t.Fatalf("%+v", v)
	}
	// Refunded before it was heard to be paid, with nothing used
	if err := f.d.Follow(ctx, credits.Sale{ID: "3", Tenant: 6, Credits: 1000, Refunds: []credits.Refund{{ID: "re_3", Credits: 1000}}}); err != nil {
		t.Fatal(err)
	}
	if v := f.look(6); v.Left != 0 {
		t.Fatalf("%+v", v)
	}
	// None left: nothing is shown of it
	if err := f.d.Follow(ctx, credits.Sale{ID: "3", Tenant: 6, Credits: 1000, Refunds: []credits.Refund{{ID: "re_3", Credits: 1000}, {ID: "re_4", Credits: 5}}}); err != nil {
		t.Fatal(err)
	}
	if v := f.look(6); len(v.Grants) != 2 {
		t.Fatalf("%+v", v)
	}
	if err := f.d.Follow(ctx, credits.Sale{ID: "4", Tenant: 99, Credits: 10}); !credits.NoTenant(err) {
		t.Errorf("a tenant that is not there: %v", err)
	}
}

func TestLevels(t *testing.T) {
	f := newFixture(t)
	level := func(tenant uint64) credits.Level {
		t.Helper()
		l, err := f.d.LevelOf(context.Background(), tenant)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := level(1); l.Low || l.Out {
		t.Errorf("no limit: %+v", l)
	}
	if l := level(5); l.Low || l.Out {
		t.Errorf("never given any: %+v", l)
	}
	f.give(5, 100)
	if l := level(5); l.Low || l.Out {
		t.Errorf("%+v", l)
	}
	for range 4 { // 80 credits and a little
		if err := f.ask(5, "m", 10_000); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.ask(5, "m", 200); err != nil {
		t.Fatal(err)
	}
	if l := level(5); !l.Low || l.Out || l.Left < 19 {
		t.Errorf("a fifth left: %+v", l)
	}
	var err error
	for range 20 {
		if err = f.ask(5, "m", 10_000); err != nil {
			break
		}
	}
	refused(t, err, "ai_credits_used_up", "Ask whoever")
	if l := level(5); !l.Out || l.Low {
		t.Errorf("none left: %+v", l)
	}
	f.d.Sold = func(context.Context) bool { return true }
	refused(t, f.ask(5, "m", 40_000), "ai_credits_used_up", "An owner of your tenant can buy more")
	was := level(5).Last
	f.give(5, 50)
	if l := level(5); l.Low || l.Last == was || strings.TrimSpace(l.Last) == "" {
		t.Errorf("given more: %+v", l)
	}
}
