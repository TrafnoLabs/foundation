package signup_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/signup"
)

// gone is a trial that ended unpaid, with what became of its workspace.
type gone struct {
	*ends
	over    bool
	refuses error
	deleted []time.Time
	mailOff bool
}

func newGone(t *testing.T) *gone {
	g := &gone{ends: newTrial(t), over: true}
	g.deps.Shop.Over = func(_ context.Context, tenant uint64, sub string) (bool, error) {
		if tenant != g.row.TenantID || sub != g.row.Subscription {
			t.Errorf("asked of %d %s", tenant, sub)
		}
		return g.over, nil
	}
	g.deps.Shop.Delete = func(_ context.Context, tenant uint64, at time.Time) error {
		if g.refuses != nil {
			return g.refuses
		}
		g.deleted = append(g.deleted, at)
		return nil
	}
	send := g.deps.Guest.Send
	g.deps.Guest.Send = func(ctx context.Context, m guest.Message) error {
		if g.mailOff {
			return errors.New("550 no such user: " + m.To)
		}
		return send(ctx, m)
	}
	g.pass(30 * theDay)
	g.stands("canceled", true, true)
	g.ends.look() // March 3
	if g.row.EndedAt == nil {
		t.Fatal("it did not end")
	}
	return g
}

func (g *gone) look() {
	g.Helper()
	if err := signup.Removals(context.Background(), g.deps); err != nil {
		g.Fatal(err)
	}
	g.row = g.server.row(g.row.Email)
}

// warnings are the mails that a workspace goes, by their ids.
func (g *gone) warnings() map[string]guest.Message {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := map[string]guest.Message{}
	for _, m := range g.mails {
		if strings.Contains(m.Subject, "is deleted on") {
			out[m.ID] = m
		}
	}
	return out
}

// A workspace whose trial ended unpaid is deleted after 60 days and two
// warnings to each who may pay, whichever process does it.
func TestRemoval(t *testing.T) {
	g := newGone(t)
	g.pass(29 * theDay)
	if g.look(); len(g.warnings()) != 0 {
		t.Fatal("warned too early")
	}
	g.pass(theDay + time.Hour)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() { _ = signup.Removals(context.Background(), g.deps) })
	}
	wg.Wait()
	g.look()
	first := g.warnings()
	if len(first) != 2 || g.row.Warned != 1 {
		t.Fatalf("warned %d: %+v", g.row.Warned, first)
	}
	for _, m := range first {
		if m.To == "cy@example.test" || m.Subject != "Your Axiom workspace is deleted on May 3, 2027" {
			t.Errorf("%s: %q", m.To, m.Subject)
		}
		for _, p := range []string{`"Ana's" ended on March 3, 2027`, "On May 3, 2027 the workspace is deleted", "https://axiom.test/workbench", "Take your things", "once more a week before"} {
			if !strings.Contains(m.Body, p) {
				t.Errorf("%q is not in\n%s", p, m.Body)
			}
		}
	}
	g.pass(22 * theDay)
	if g.look(); len(g.warnings()) != 2 {
		t.Error("the last warning is early")
	}
	g.pass(2 * theDay)
	g.look()
	g.look()
	if w := g.warnings(); len(w) != 4 || g.row.Warned != 2 {
		t.Fatalf("warned %d: %+v", g.row.Warned, w)
	}
	g.pass(6 * theDay)
	if g.look(); len(g.deleted) != 0 {
		t.Fatal("deleted before its day")
	}
	g.pass(theDay)
	if g.look(); len(g.deleted) != 1 || g.deleted[0].Before(g.row.EndedAt.Add(signup.KeepEnded)) || g.row.Warned != 0 || g.row.RemoveOn != nil {
		t.Fatalf("deleted %v, row %+v", g.deleted, g.row)
	}
	// brought back by an administrator it is warned of again before it goes
	if g.look(); len(g.deleted) != 1 || g.row.Warned != 1 || g.row.RemoveOn.Before(g.at.Add(30*theDay)) {
		t.Errorf("after it was brought back: %v, %v", g.deleted, g.row.RemoveOn)
	}
}

// Whatever opens it stops its removal, to the last day.
func TestRemovalStops(t *testing.T) {
	due := func(t *testing.T) *gone {
		g := newGone(t)
		g.pass(30*theDay + time.Hour)
		g.look()
		g.pass(23 * theDay)
		g.look()
		g.pass(7*theDay - 2*time.Hour)
		if g.look(); g.row.Warned != 2 || len(g.deleted) != 0 {
			t.Fatalf("%+v", g.row)
		}
		return g
	}
	for name, do := range map[string]func(g *gone){
		"paid": func(g *gone) {
			g.stands("active", false, false)
			if err := signup.Limit(context.Background(), g.deps); err != nil {
				t.Fatal(err)
			}
			g.ends.look()
		},
		"another subscription": func(g *gone) {
			g.gdb.Create(&catalog.Entitlement{SellerID: seller, Subscription: "sub_other", TenantID: g.row.TenantID, Status: "active", OpenedAt: &g.at})
		},
		"given an application": func(g *gone) { g.gdb.Create(&catalog.OfferTenant{AppID: "docs", TenantID: g.row.TenantID}) },
		"given all of it":      func(g *gone) { g.over = false },
	} {
		t.Run(name, func(t *testing.T) {
			g := due(t)
			do(g)
			g.pass(3 * theDay)
			g.look()
			if len(g.deleted) != 0 || g.row.Warned != 0 || g.row.RemoveOn != nil {
				t.Errorf("deleted %v, %+v", g.deleted, g.row)
			}
		})
	}
}

// A server that was off, or a mail server, gives nobody less time than the
// warnings say.
func TestRemovalWaits(t *testing.T) {
	g := newGone(t)
	g.mailOff = true
	g.pass(100 * theDay)
	g.look()
	if g.look(); g.row.Warned != 0 || len(g.deleted) != 0 || len(g.shop.alarms) == 0 || strings.Contains(strings.Join(g.shop.alarms, " "), "@") {
		t.Fatalf("nobody was reached: %+v, alarms %v", g.row, g.shop.alarms)
	}
	g.pass(40 * theDay)
	g.mailOff = false
	if g.look(); g.row.Warned != 1 || g.row.RemoveOn.Before(g.at.Add(30*theDay)) {
		t.Errorf("warned %d for %v at %v", g.row.Warned, g.row.RemoveOn, g.at)
	}
	g.pass(50 * theDay) // off past the day
	if g.look(); g.row.Warned != 2 || len(g.deleted) != 0 || g.row.RemoveOn.Before(g.at.Add(7*theDay)) {
		t.Errorf("the last warning: %d for %v at %v, deleted %v", g.row.Warned, g.row.RemoveOn, g.at, g.deleted)
	}
	g.refuses = errors.New("others are in it")
	g.pass(9 * theDay)
	n := len(g.shop.alarms)
	if g.look(); g.row.Warned != 2 || len(g.shop.alarms) != n+1 {
		t.Errorf("refused: %+v, alarms %v", g.row, g.shop.alarms)
	}
	g.refuses = nil
	if g.look(); len(g.deleted) != 1 {
		t.Error("not tried again")
	}
}

// A card that failed leaves a subscription that waits for money: it is
// canceled before the workspace goes, unless it was paid just now.
func TestRemovalCancels(t *testing.T) {
	g := newGone(t)
	if err := g.shop.sim.FailRenewal(stripeKey, g.row.Subscription); err != nil {
		t.Fatal(err)
	}
	g.stands("pastDue", false, false)
	var e catalog.Entitlement
	g.gdb.Where("subscription = ?", g.row.Subscription).First(&e)
	long := g.at.Add(-40 * theDay)
	g.gdb.Model(&e).Update("stopped_at", long)
	on := g.at.Add(-time.Hour)
	g.gdb.Model(&identity.SignUp{}).Where("id = ?", g.row.ID).Updates(map[string]any{"ended_at": g.at.Add(-61 * theDay), "remove_on": on, "warned": 2})
	g.shop.fail("subscription.cancel", errors.New("Stripe is away"))
	if g.look(); len(g.deleted) != 0 {
		t.Fatal("deleted while it may still be charged")
	}
	g.shop.fail("subscription.cancel", nil)
	if g.look(); len(g.deleted) != 1 {
		t.Fatal("not deleted")
	}
}
