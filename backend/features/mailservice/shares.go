package mailservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// The sending service lets the whole deployment send so much a minute and
// an hour. What was sent is counted by minute in one key, by
// compare-and-set, so that every process sees the same and none goes over.

// Shares is the bucket the counts are kept in.
var Shares = fmt.Sprintf("mailservice_shares_%d", uint64(features.RootTenantID))

const sharesKey = "sent"

// sent is the last hour: unix minute → who (a service's id, or own for the
// deployment's mail) → messages.
type sent map[string]map[string]int

const own = "own"

func (s sent) prune(now time.Time) {
	for k := range s {
		if m, _ := strconv.ParseInt(k, 10, 64); m <= now.Unix()/60-60 {
			delete(s, k)
		}
	}
}

// sum counts the last hour, who's alone unless empty, and this minute's.
func (s sent) sum(now time.Time, who string) (hour, minute int) {
	for k, by := range s {
		n := 0
		for w, c := range by {
			if who == "" || w == who {
				n += c
			}
		}
		hour += n
		if k == strconv.FormatInt(now.Unix()/60, 10) {
			minute += n
		}
	}
	return hour, minute
}

// frees is how long until who's count of the hour is below limit.
func (s sent) frees(now time.Time, who string, limit int) time.Duration {
	at := now.Unix() / 60
	for m := at - 59; m <= at; m++ {
		delete(s, strconv.FormatInt(m, 10))
		if hour, _ := s.sum(now, who); hour < limit {
			return time.Unix((m+60)*60, 0).Sub(now) + time.Second
		}
	}
	return time.Hour
}

// Busy is a message that must wait its turn.
type Busy struct {
	After time.Duration
	Why   string
}

func (b *Busy) Error() string { return b.Why }

func (d Deps) shares(ctx context.Context) (jetstream.KeyValue, error) {
	if d.JetStream == nil {
		return nil, errors.New("there is no JetStream to count mail in")
	}
	js, err := d.JetStream(ctx)
	if err != nil {
		return nil, err
	}
	kv, err := js.KeyValue(ctx, Shares)
	if err == nil {
		return kv, nil
	}
	kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: Shares, History: 1, Description: "How much mail Axiom's servers sent in the last hour, by minute and domain (forge 23k-3)"}))
	if errors.Is(err, jetstream.ErrBucketExists) {
		return js.KeyValue(ctx, Shares)
	}
	return kv, err
}

func (d Deps) counted(ctx context.Context, set func(sent) error) error {
	kv, err := d.shares(ctx)
	if err != nil {
		return err
	}
	for range 100 {
		s, rev := sent{}, uint64(0)
		e, err := kv.Get(ctx, sharesKey)
		switch {
		case err == nil:
			_ = json.Unmarshal(e.Value(), &s)
			rev = e.Revision()
		case !errors.Is(err, jetstream.ErrKeyNotFound):
			return err
		}
		s.prune(d.now())
		if err := set(s); err != nil {
			return err
		}
		raw, _ := json.Marshal(s)
		if rev == 0 {
			_, err = kv.Create(ctx, sharesKey, raw)
		} else {
			_, err = kv.Update(ctx, sharesKey, raw, rev)
		}
		var ae *jetstream.APIError
		if err == nil || !errors.Is(err, jetstream.ErrKeyExists) && !(errors.As(err, &ae) && ae.ErrorCode == jetstream.JSErrCodeStreamWrongLastSequence) && !strings.Contains(err.Error(), "wrong last sequence") {
			return err
		}
	}
	return &Busy{After: time.Second, Why: "many messages are being sent at once"}
}

// Take counts a message of a service to n people, each of whom the sending
// service counts and bills as one, or answers *Busy with when to ask
// again: its own hour is full, or the deployment's but for what is kept for
// the deployment's own mail. back takes it back, for one that did not go.
func Take(ctx context.Context, d Deps, s Service, n int) (back func(), err error) {
	return take(ctx, d, s, n, false)
}

// TakeLater is Take for a message that may wait, one of a letter to a group
// (forge 7r-4): it takes at most two thirds of an hour, so what people write
// meanwhile still goes.
func TakeLater(ctx context.Context, d Deps, s Service, n int) (back func(), err error) {
	return take(ctx, d, s, n, true)
}

// most is how many people one message may go to.
func most(st Settings, s Service) int {
	return min(s.HourlyLimit, max(1, st.Hourly-st.Reserve), max(1, st.PerMinute-st.PerMinute/5))
}

// mostLater is how many people one message that may wait goes to without
// needing an hour of its own (forge 7r-5).
func mostLater(st Settings, s Service) int {
	return min(most(st, s), max(1, s.HourlyLimit*2/3), max(1, (st.Hourly-st.Reserve)*2/3))
}

// Most is how many people one message of a service may go to, and one of a
// letter to a group.
func Most(ctx context.Context, d Deps, s Service) (one, later int) {
	st := d.settings(ctx)
	return most(st, s), mostLater(st, s)
}

func take(ctx context.Context, d Deps, s Service, n int, later bool) (back func(), err error) {
	st, at, n := d.settings(ctx), "", max(1, n)
	// share is what of a limit this message may fill; one that is larger than
	// the share by itself goes when nothing else did
	share := func(limit int) int {
		if later {
			return max(n, limit*2/3)
		}
		return limit
	}
	if s.HourlyLimit <= 0 {
		return nil, refuse("sending_off", "%s may send no messages: ask whoever runs this Axiom", s.Domain)
	}
	// One that never fits must not wait for ever
	if n > most(st, s) {
		return nil, refuse("too_many_recipients", "it goes to %d people, more than %s may write to at once: send it to fewer", n, s.Domain)
	}
	err = d.counted(ctx, func(c sent) error {
		now := d.now()
		if mine, _ := c.sum(now, s.ID); mine+n > share(s.HourlyLimit) {
			why := fmt.Sprintf("%s sent its %d messages of this hour; it goes on by itself", s.Domain, s.HourlyLimit)
			if later {
				why = fmt.Sprintf("%s may send %d messages an hour, and a letter leaves some of them for other mail; it goes on by itself", s.Domain, s.HourlyLimit)
			}
			return &Busy{After: c.frees(now, s.ID, share(s.HourlyLimit)-n+1), Why: why}
		}
		all, minute := c.sum(now, "")
		if minute+n > max(1, st.PerMinute-st.PerMinute/5) {
			return &Busy{After: now.Truncate(time.Minute).Add(time.Minute).Sub(now) + time.Second, Why: "Axiom's mail server is sending as fast as it may; it goes on by itself"}
		}
		if limit := share(max(1, st.Hourly-st.Reserve)); all+n > limit {
			return &Busy{After: c.frees(now, "", limit-n+1), Why: "Axiom's mail server sent what it may in this hour; it goes on by itself"}
		}
		at = c.add(now, s.ID, n)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return func() {
		_ = d.counted(context.WithoutCancel(ctx), func(c sent) error {
			if by := c[at]; by[s.ID] >= n {
				by[s.ID] -= n
			}
			return nil
		})
	}, nil
}

func (s sent) add(now time.Time, who string, n int) string {
	k := strconv.FormatInt(now.Unix()/60, 10)
	if s[k] == nil {
		s[k] = map[string]int{}
	}
	s[k][who] += n
	return k
}

// CountOwn counts a message of the deployment's own, which is never made
// to wait: a sign-in code goes out whatever tenants sent.
func CountOwn(ctx context.Context, d Deps) error {
	return d.counted(ctx, func(c sent) error { c.add(d.now(), own, 1); return nil })
}

// Sent is how many messages went out in the last hour: a service's, and
// everybody's.
func Sent(ctx context.Context, d Deps, service string) (mine, all int, err error) {
	kv, err := d.shares(ctx)
	if err != nil {
		return 0, 0, err
	}
	e, err := kv.Get(ctx, sharesKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	c := sent{}
	_ = json.Unmarshal(e.Value(), &c)
	c.prune(d.now())
	mine, _ = c.sum(d.now(), service)
	all, _ = c.sum(d.now(), "")
	return mine, all, nil
}
