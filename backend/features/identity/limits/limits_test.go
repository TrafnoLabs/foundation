package limits

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// clock is a test's time, shared by its processes.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// processes are two processes' limiters over one JetStream.
func processes(t *testing.T) (*clock, [2]*Limiter) {
	t.Helper()
	srv := natsd.StartTest(t)
	c := &clock{time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)}
	mk := func() *Limiter {
		return &Limiter{JetStream: func() jetstream.JetStream { return srv.JS() }, Now: c.now}
	}
	return c, [2]*Limiter{mk(), mk()}
}

var ctx = context.Background()

// wrong gives n wrong passwords, in turn at each process, and returns how
// many were let through.
func wrong(ls [2]*Limiter, n int, name, visitor func(i int) string) int {
	through := 0
	for i := range n {
		if !ls[i%2].Try(ctx, name(i), visitor(i)).limited {
			through++
		}
	}
	return through
}

func same(s string) func(int) string { return func(int) string { return s } }
func each(f string) func(int) string { return func(i int) string { return fmt.Sprintf(f, i) } }

func TestAccountAtOneAddress(t *testing.T) {
	c, ls := processes(t)
	if n := wrong(ls, 15, same("dana"), same("1.2.3.4")); n != 10 {
		t.Fatalf("%d wrong passwords were let through, not 10", n)
	}
	a := ls[1].Try(ctx, " DANA ", "1.2.3.4")
	f := a.Refusal(features.BackgroundArgs(ctx))
	if f == nil || f.Code != http.StatusTooManyRequests || f.ErrorCode != "too_many_attempts" || !strings.Contains(f.Message, "2 minutes") {
		t.Fatalf("the refusal is %+v", f)
	}
	if ls[0].Try(ctx, "lee", "1.2.3.4").limited || ls[0].Try(ctx, "dana", "5.6.7.8").limited {
		t.Fatal("another account, or another address, was held back too")
	}
	c.t = c.t.Add(a.RetryAfter)
	a = ls[0].Try(ctx, "dana", "1.2.3.4")
	if a.limited {
		t.Fatal("still held back after the wait it named")
	}
	a.Right(ctx)
	if n := wrong(ls, 12, same("dana"), same("1.2.3.4")); n != 10 {
		t.Fatalf("%d were let through after the right password, not 10 again", n)
	}
}

func TestOneAddressManyAccounts(t *testing.T) {
	_, ls := processes(t)
	if n := wrong(ls, 70, each("name%d"), same("1.2.3.4")); n != 50 {
		t.Fatalf("%d were let through, not 50", n)
	}
	if ls[0].Try(ctx, "lee", "5.6.7.8").limited {
		t.Fatal("another address was held back")
	}
}

// The right password gives back only what its own attempt took, so an
// account of one's own does not clear the count of an address.
func TestOwnAccountDoesNotClearAnAddress(t *testing.T) {
	_, ls := processes(t)
	through := 0
	for i := range 70 {
		if !ls[0].Try(ctx, fmt.Sprint("name", i), "1.2.3.4").limited {
			through++
		}
		if a := ls[1].Try(ctx, "mallory", "1.2.3.4"); !a.limited {
			a.Right(ctx)
		}
	}
	if through != 50 {
		t.Fatalf("%d were let through, not 50", through)
	}
}

func TestStrangersDoNotLockTheOwnerOut(t *testing.T) {
	c, ls := processes(t)
	ls[0].Try(ctx, "dana", "9.9.9.9").Right(ctx)
	if n := wrong(ls, 300, same("dana"), each("10.0.0.%d")); n != 100 {
		t.Fatalf("%d were let through from strange addresses, not 100", n)
	}
	if !ls[0].Try(ctx, "dana", "8.8.8.8").limited {
		t.Fatal("a new address was let through")
	}
	a := ls[1].Try(ctx, "dana", "9.9.9.9")
	if a.limited {
		t.Fatal("the owner was held back at their own address")
	}
	a.Right(ctx)
	if !ls[0].Try(ctx, "dana", "8.8.8.8").limited {
		t.Fatal("the owner signing in let the strangers go on")
	}

	// Renewing a session keeps the address familiar; 30 days without does not
	c.t = c.t.Add(29 * 24 * time.Hour)
	ls[0].Seen(ctx, "dana", "9.9.9.9")
	c.t = c.t.Add(29 * 24 * time.Hour)
	wrong(ls, 120, same("dana"), each("10.0.0.%d"))
	if ls[0].Try(ctx, "dana", "9.9.9.9").limited {
		t.Fatal("an address whose session was renewed was forgotten")
	}
	c.t = c.t.Add(2 * 24 * time.Hour)
	wrong(ls, 120, same("dana"), each("10.0.0.%d"))
	if !ls[0].Try(ctx, "dana", "9.9.9.9").limited {
		t.Fatal("an address was familiar after 30 days")
	}
}

// Attempts sent at once are counted before any password is looked at.
func TestAtOnce(t *testing.T) {
	_, ls := processes(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	through := 0
	for i := range 40 {
		wg.Go(func() {
			if !ls[i%2].Try(ctx, "dana", "1.2.3.4").limited {
				mu.Lock()
				through++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if through == 0 || through > 10 {
		t.Fatalf("%d sent at once were let through, not up to 10", through)
	}
}

func TestSettings(t *testing.T) {
	_, ls := processes(t)
	for _, l := range ls {
		l.Settings = func(context.Context) Settings { return Settings{AccountTries: 3} }
	}
	if n := wrong(ls, 10, same("dana"), same("1.2.3.4")); n != 3 {
		t.Fatalf("%d were let through, not 3", n)
	}
}

// failing is a JetStream that does not answer.
type failing struct{ jetstream.JetStream }

func (failing) KeyValue(context.Context, string) (jetstream.KeyValue, error) {
	return nil, errors.New("no answer")
}

func TestFaultLetsPeopleIn(t *testing.T) {
	for _, l := range []*Limiter{nil, {JetStream: func() jetstream.JetStream { return nil }}, {JetStream: func() jetstream.JetStream { return failing{} }}} {
		a := l.Try(ctx, "dana", "1.2.3.4")
		if a.Refusal(features.BackgroundArgs(ctx)) != nil {
			t.Fatal("a fault held somebody back")
		}
		a.Right(ctx)
		l.Seen(ctx, "dana", "1.2.3.4")
	}
}

func TestWait(t *testing.T) {
	for d, want := range map[time.Duration]string{time.Second: "a minute", 61 * time.Second: "2 minutes", 59 * time.Minute: "59 minutes", time.Hour: "an hour", 90 * time.Minute: "2 hours"} {
		if got := wait(d); got != want {
			t.Errorf("wait(%s) = %q, not %q", d, got, want)
		}
	}
}
