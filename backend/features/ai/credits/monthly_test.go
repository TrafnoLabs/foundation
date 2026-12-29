package credits_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/usage"
)

const home, ana, ben, cal = 5, 50, 51, 52

// monthly gives Ana and Ben, but not Cal, 100 credits a month in tenant 5.
func (f *fixture) monthly() {
	f.At = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	f.d.Monthly = func(_ context.Context, tenant, user uint64) (int64, error) {
		if tenant == home && (user == ana || user == ben) {
			return 100, nil
		}
		return 0, nil
	}
}

func person(user, tenant uint64) features.ServiceArgs {
	a := member(tenant)
	a.Principal.UserID = user
	return a
}

func (f *fixture) as(args features.ServiceArgs, max int) error {
	_, err := f.chat.Complete(args.CallContext(), chatservice.ChatInput{Model: "m", MaxTokens: &max, Messages: []chatservice.Message{{Role: chatservice.RoleUser, Content: "Hello"}}})
	return err
}

func (f *fixture) mine(user uint64) (credits.View, float64) {
	f.Helper()
	v, err := credits.Look(person(user, home), f.d)
	if err != nil {
		f.Fatal(err)
	}
	if v.Mine == nil {
		return v, -1
	}
	return v, v.Mine.Left
}

// Each has their own, used before what was bought, and never the other's,
// the other tenant's or nobody's.
func TestTheMonthsCredits(t *testing.T) {
	f := newFixture(t)
	f.monthly()
	if err := f.as(person(ana, home), 10_000); err != nil {
		t.Fatal(err)
	}
	v, left := f.mine(ana)
	if left != 79.9 || v.Mine.Each != 100 || !v.Mine.Next.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) || v.Left != 0 || v.Month != 0 {
		t.Errorf("Ana has %+v of %+v", v.Mine, v)
	}
	if _, left := f.mine(ben); left != 100 {
		t.Errorf("Ben has %v", left)
	}
	if v, left := f.mine(cal); left != -1 {
		t.Errorf("Cal, nobody paid for, has %+v", v.Mine)
	}
	refused(t, f.as(person(cal, home), 100), "ai_credits_needed", "no AI credits")
	refused(t, f.as(person(ana, 6), 100), "ai_credits_needed", "no AI credits")
	service := features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(home)}
	refused(t, f.as(service, 100), "ai_credits_needed", "no AI credits")
	guest := person(ben, home)
	guest.Principal.Guest = true
	refused(t, f.as(guest, 100), "ai_credits_needed", "no AI credits")

	// An agent uses those of whom it works for
	if err := f.as(features.ServiceArgs{Ctx: context.Background(), Principal: features.AgentPrincipal(home, 900, ben)}, 10_000); err != nil {
		t.Fatal(err)
	}
	if _, left := f.mine(ben); left != 79.9 {
		t.Errorf("Ben has %v after his agent", left)
	}

	// What does not fit comes from what was bought, in the same call
	f.give(home, 50)
	for range 3 {
		if err := f.as(person(ana, home), 10_000); err != nil {
			t.Fatal(err)
		}
	}
	if v, left := f.mine(ana); left != 19.9 || v.Left != 50 {
		t.Fatalf("%v of the month and %v bought are left", left, v.Left)
	}
	if err := f.as(person(ana, home), 10_000); err != nil {
		t.Fatal(err)
	}
	if v, left := f.mine(ana); left != 0 || v.Left < 49 || v.Left >= 50 {
		t.Errorf("%v of the month and %v bought are left", left, v.Left)
	}
	if _, left := f.mine(ben); left != 79.9 {
		t.Errorf("Ben has %v", left)
	}
	if !f.d.InCredits(context.Background(), person(ben, home).Principal) {
		t.Error("Ben is not told amounts in credits")
	}
}

func TestTheMonthEnds(t *testing.T) {
	f := newFixture(t)
	f.monthly()
	m := credits.Meter{Deps: func() credits.Deps { return f.d }}
	call := usage.Call{Provider: "openai", Model: "m", Output: 1000, Least: 1000}
	f.At = time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	for range 5 {
		if err := f.as(person(ana, home), 9_800); err != nil {
			t.Fatal(err)
		}
	}
	err := f.as(person(ana, home), 9_000) // shorter
	for i := 0; err == nil && i < 9; i++ {
		err = f.as(person(ana, home), 9_000)
	}
	refused(t, err, "ai_credits_used_up", "You get 100 more on January 1.")
	h, err := m.Reserve(person(ben, home).CallContext(), call)
	if err != nil {
		t.Fatal(err)
	}
	f.At = f.At.Add(2 * time.Minute)
	for _, who := range []uint64{ana, ben} {
		if v, left := f.mine(who); left != 100 || !v.Mine.Next.Equal(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("%d has %+v in January", who, v.Mine)
		}
	}
	// Begun on the 31st, so it is December's
	h.Settle(aisettings.Tokens{Output: 1000})
	if _, left := f.mine(ben); left != 100 {
		t.Errorf("a call of December used January's: %v", left)
	}
	// What is left does not come along
	if err := f.as(person(ben, home), 5_000); err != nil {
		t.Fatal(err)
	}
	f.At = f.At.AddDate(0, 1, 0)
	if _, left := f.mine(ben); left != 100 {
		t.Errorf("Ben has %v in February", left)
	}
	if err := credits.Forget(context.Background(), f.Server.JS(), ben); err != nil {
		t.Fatal(err)
	}
}

// Two people at once, over their months and what the tenant bought, never
// use more than there is.
func TestTheMonthsLimitIsHard(t *testing.T) {
	f := newFixture(t)
	f.monthly()
	f.give(home, 60)
	f.model.wait = 3 * time.Millisecond
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			for range 12 {
				err := f.as(person(ana+uint64(i%2), home), 9000)
				if e, ok := errors.AsType[*providers.Error](err); err != nil && (!ok || !e.Busy && e.Reason != "ai_credits_used_up") {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	refused(t, f.as(person(ana, home), 9000), "ai_credits_used_up", "used up")
	refused(t, f.as(person(ben, home), 9000), "ai_credits_used_up", "used up")
	var price int64
	for _, r := range f.records() {
		price += r.PriceMicros
	}
	b, err := f.d.Balance(context.Background(), credits.Account{Credits: 60}, home)
	if err != nil || b.Held != 0 || b.Left < 0 {
		t.Errorf("%+v %v", b, err)
	}
	if price > 2_600_000 || price < 2_400_000 {
		t.Errorf("260 credits paid for %d", price)
	}
	for _, who := range []uint64{ana, ben} {
		if m, err := f.d.Month(context.Background(), person(who, home).Principal); err != nil || m.Held != 0 || m.Left > 60_000 {
			t.Errorf("%d: %+v %v", who, m, err)
		}
	}
}
