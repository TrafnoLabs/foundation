// Package limits holds the limits on signing in (forge 88l-1,
// documentation/MultiTenant.md › Limits on signing in): how many wrong
// passwords an account and an address may give, counted in JetStream so
// that every process counts together. The guest pages' limits use its
// buckets too.
package limits

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/metrics"
	"github.com/nats-io/nats.go/jetstream"
)

// The buckets, in the services account: signing in belongs to no tenant.
const (
	ratesBucket    = "identity_signin_rates"
	familiarBucket = "identity_signin_familiar"
)

// FamiliarFor is how long an address stays familiar to an account after it
// was last signed in there.
const FamiliarFor = 30 * 24 * time.Hour

// patience is how long a sign-in waits for the counts.
const patience = 2 * time.Second

var log = logging.In("identity").Tags("limits")

var refused = metrics.Counter("axiom_signin_limited_total", "Passwords not looked at because too many wrong ones came before, by which count was full (type).", "type")

// Limiter counts wrong passwords. A nil Limiter counts nothing.
type Limiter struct {
	// JetStream is the services account's.
	JetStream func() jetstream.JetStream
	// Settings are the limits now; DefaultSettings when nil.
	Settings func(ctx context.Context) Settings
	// Now is the clock (time.Now when nil), for tests.
	Now func() time.Time
}

var installed atomic.Pointer[Limiter]

// Install makes l the server's limiter, which every place that checks a
// member's password asks.
func Install(l *Limiter) { installed.Store(l) }

// Installed is the server's limiter, nil when there is none.
func Installed() *Limiter { return installed.Load() }

// Attempt is a password about to be checked. It counts as wrong from the
// start, so many sent at once are counted before any is looked at; Right
// takes that back.
type Attempt struct {
	l                *Limiter
	account, visitor string
	rates            jetstream.KeyValue
	taken            []count
	own              string // the account's count at this address
	limited          bool
	RetryAfter       time.Duration
}

// count is one bucket an attempt counts in.
type count struct {
	name, id    string
	rate, burst float64
}

// Try counts an attempt at username's password by a visitor
// (rest.Visitor). Ask Refusal before looking at the password, and call
// Right when it was the right one. An account that does not exist is
// counted as one that does. When the counts cannot be read the attempt
// goes on, since a fault must not lock everybody out.
func (l *Limiter) Try(ctx context.Context, username, visitor string) *Attempt {
	a := &Attempt{l: l, account: hashed(strings.ToLower(strings.TrimSpace(username))), visitor: hashed(visitor)}
	if l == nil {
		return a
	}
	if err := a.count(ctx, visitor != ""); err != nil {
		log.Error(ctx, log.Wrap(err), "cannot count sign-in attempts; this one goes on uncounted")
	}
	return a
}

func (a *Attempt) count(ctx context.Context, addressed bool) error {
	// The visitor leaving must not leave the attempt uncounted
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), patience)
	defer cancel()
	set := a.l.settings(ctx)
	js := a.l.JetStream()
	if js == nil {
		return errors.New("limits: no JetStream yet")
	}
	rates, err := bucketOf(ctx, js, ratesBucket, "Wrong passwords counted against the sign-in limits (forge 88l-1)", 25*time.Hour)
	if err != nil {
		return err
	}
	a.rates = rates
	window := float64(set.Minutes) * 60
	a.own = "own." + a.account + "." + a.visitor
	counts := []count{{"account", a.own, float64(set.AccountTries) / window, float64(set.AccountTries)}}
	if addressed {
		counts = append(counts, count{"address", "address." + a.visitor, float64(set.AddressTries) / window, float64(set.AddressTries)})
	}
	familiar, err := a.l.familiar(ctx, js, a.account, a.visitor)
	if err != nil {
		return err
	}
	if !familiar {
		counts = append(counts, count{"elsewhere", "elsewhere." + a.account, float64(set.ElsewhereTries) / 3600, float64(set.ElsewhereTries)})
	}
	now := a.l.now()
	for _, c := range counts {
		ok, wait, err := Take(ctx, rates, c.id, c.rate, c.burst, now)
		if err != nil {
			return err
		}
		if !ok {
			a.limited, a.RetryAfter = true, max(wait, time.Second)
			refused.Add(1, c.name)
			// It was not looked at, so it counts nowhere
			return a.giveBack(ctx)
		}
		a.taken = append(a.taken, c)
	}
	return nil
}

func (a *Attempt) giveBack(ctx context.Context) error {
	var errs []error
	for _, c := range a.taken {
		errs = append(errs, give(ctx, a.rates, c.id, c.burst))
	}
	a.taken = nil
	return errors.Join(errs...)
}

// Refusal is the 429 too_many_attempts of an attempt over a limit, saying
// how long to wait; nil when the password may be looked at.
func (a *Attempt) Refusal(args features.ServiceArgs) *features.ServiceResponse {
	if !a.limited {
		return nil
	}
	return args.Fail(http.StatusTooManyRequests, log.Code("too_many_attempts").
		Public("Too many wrong passwords. Try again in "+wait(a.RetryAfter)+".").New("too many wrong passwords"))
}

// wait says d in words, never shorter than it is.
func wait(d time.Duration) string {
	m := int(math.Ceil(d.Minutes()))
	if m <= 1 {
		return "a minute"
	}
	if m < 60 {
		return fmt.Sprintf("%d minutes", m)
	}
	if h := int(math.Ceil(d.Hours())); h > 1 {
		return fmt.Sprintf("%d hours", h)
	}
	return "an hour"
}

// Right tells that the password was the right one: the account's wrong
// ones at this address are forgotten, this attempt counts nowhere, and the
// address is familiar to the account from now on.
func (a *Attempt) Right(ctx context.Context) {
	if a.l == nil {
		return
	}
	var errs []error
	if a.rates != nil {
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), patience)
		defer cancel()
		errs = append(errs, a.giveBack(c))
		if err := a.rates.Delete(c, a.own); err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
			errs = append(errs, err)
		}
	}
	errs = append(errs, a.l.meet(ctx, a.account, a.visitor))
	if err := errors.Join(errs...); err != nil {
		log.Error(ctx, log.Wrap(err), "cannot clear the sign-in attempts of somebody who signed in")
	}
}

// Seen keeps a visitor's address familiar to username, whose session was
// just renewed there: whoever stays signed in for months must not find
// their own address a stranger's.
func (l *Limiter) Seen(ctx context.Context, username, visitor string) {
	if l == nil || visitor == "" {
		return
	}
	if err := l.meet(ctx, hashed(strings.ToLower(strings.TrimSpace(username))), hashed(visitor)); err != nil {
		log.Error(ctx, log.Wrap(err), "cannot keep where somebody signs in")
	}
}

// familiar tells whether account was signed in from visitor in the last
// FamiliarFor.
func (l *Limiter) familiar(ctx context.Context, js jetstream.JetStream, account, visitor string) (bool, error) {
	kv, err := familiarKV(ctx, js)
	if err != nil {
		return false, err
	}
	at, err := seenAt(ctx, kv, account+"."+visitor)
	return err == nil && !at.IsZero() && l.now().Sub(at) < FamiliarFor, err
}

// meet writes that account is signed in from visitor, at most once a day.
func (l *Limiter) meet(ctx context.Context, account, visitor string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), patience)
	defer cancel()
	js := l.JetStream()
	if js == nil {
		return errors.New("limits: no JetStream yet")
	}
	kv, err := familiarKV(ctx, js)
	if err != nil {
		return err
	}
	id := account + "." + visitor
	at, err := seenAt(ctx, kv, id)
	if err != nil || l.now().Sub(at) < 24*time.Hour {
		return err
	}
	_, err = kv.Put(ctx, id, []byte(l.now().UTC().Format(time.RFC3339)))
	return err
}

func familiarKV(ctx context.Context, js jetstream.JetStream) (jetstream.KeyValue, error) {
	return bucketOf(ctx, js, familiarBucket, "Where each account was signed in lately, hashed, for the sign-in limits (forge 88l-1)", FamiliarFor)
}

// seenAt is when id was last written, zero for never.
func seenAt(ctx context.Context, kv jetstream.KeyValue, id string) (time.Time, error) {
	e, err := kv.Get(ctx, id)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	at, _ := time.Parse(time.RFC3339, string(e.Value()))
	return at, nil
}

// give puts one token back in a bucket. Lost to others five times over, it
// is let go: a count one too high does no harm.
func give(ctx context.Context, kv jetstream.KeyValue, id string, burst float64) error {
	for range 5 {
		e, err := kv.Get(ctx, id)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		var b bucket
		if json.Unmarshal(e.Value(), &b) != nil {
			return nil
		}
		b.Tokens = math.Min(burst, b.Tokens+1)
		raw, _ := json.Marshal(b)
		if _, err = kv.Update(ctx, id, raw, e.Revision()); err == nil {
			return nil
		}
		if !moved(err) {
			return err
		}
	}
	return nil
}

func (l *Limiter) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

func (l *Limiter) settings(ctx context.Context) Settings {
	if l.Settings == nil {
		return DefaultSettings
	}
	return l.Settings(ctx).withDefaults()
}

// hashed keeps names and addresses out of the counts' keys.
func hashed(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:16])
}

func bucketOf(ctx context.Context, js jetstream.JetStream, name, about string, ttl time.Duration) (jetstream.KeyValue, error) {
	kv, err := js.KeyValue(ctx, name)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: name, History: 1, TTL: ttl, Description: about}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, name)
		}
	}
	return kv, err
}
