package shared

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// Bucket is where what each tenant sends is counted.
var Bucket = fmt.Sprintf("mailbulk_shared_%d", uint64(features.RootTenantID))

// A tenant is paused when, of what it sent in the last seven days, this
// much came back: Amazon looks at an account from 5% bounces and 0.1%
// complaints on, and the account is everybody's.
const (
	window        = 7 // days
	maxBounces    = 5 // percent
	leastBounces  = 5
	maxComplaints = 0.1 // percent
	leastComplain = 3
	keepDays      = 62
	keepSeen      = 300
)

const dayFormat = "2006-01-02"

// day is what a tenant sent on one day, in UTC. Judged is Sent as far as
// it is judged by, which starts again when a tenant is resumed.
type day struct {
	Sent       int64 `json:"sent"`
	Judged     int64 `json:"judged"`
	Bounced    int64 `json:"bounced,omitempty"`
	Complained int64 `json:"complained,omitempty"`
}

type counted struct {
	Days map[string]*day `json:"days"`
	// Seen are the last bounces and complaints counted, by id, since SNS
	// may tell of one twice.
	Seen []string `json:"seen,omitempty"`
}

func (c *counted) on(at time.Time) *day {
	k := at.Format(dayFormat)
	if c.Days == nil {
		c.Days = map[string]*day{}
	}
	if c.Days[k] == nil {
		c.Days[k] = &day{}
	}
	return c.Days[k]
}

func (c *counted) prune(now time.Time) {
	from := now.AddDate(0, 0, -keepDays).Format(dayFormat)
	for k := range c.Days {
		if k < from {
			delete(c.Days, k)
		}
	}
	if n := len(c.Seen) - keepSeen; n > 0 {
		c.Seen = slices.Clone(c.Seen[n:])
	}
}

// month is how many emails were sent in now's calendar month.
func (c counted) month(now time.Time) (n int64) {
	for k, v := range c.Days {
		if strings.HasPrefix(k, now.Format("2006-01-")) {
			n += v.Sent
		}
	}
	return n
}

// nextMonth is when a month's emails are to be had again.
func nextMonth(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
}

// Week is how a tenant's mail did in the last seven days.
type Week struct {
	Sent       int64 `json:"sent"`
	Bounced    int64 `json:"bounced"`
	Complained int64 `json:"complained"`
}

func (c counted) week(now time.Time) (w Week) {
	from := now.AddDate(0, 0, 1-window).Format(dayFormat)
	for k, v := range c.Days {
		if k >= from {
			w.Sent, w.Bounced, w.Complained = w.Sent+v.Judged, w.Bounced+v.Bounced, w.Complained+v.Complained
		}
	}
	return w
}

// bad says in words what is wrong with a week, empty when nothing is.
func (w Week) bad() string {
	over := func(n int64, percent float64) bool { return float64(n)*100 >= percent*float64(max(w.Sent, 1)) }
	switch {
	case w.Bounced >= leastBounces && over(w.Bounced, maxBounces):
		return fmt.Sprintf("too many addresses do not exist: %d of the last %d emails came back", w.Bounced, w.Sent)
	case w.Complained >= leastComplain && over(w.Complained, maxComplaints):
		return fmt.Sprintf("too many people marked it as spam: %d of the last %d emails", w.Complained, w.Sent)
	}
	return ""
}

func (d Deps) bucket(ctx context.Context) (jetstream.KeyValue, error) {
	js, err := d.JetStream(ctx)
	if err != nil {
		return nil, err
	}
	kv, err := js.KeyValue(ctx, Bucket)
	if err == nil {
		return kv, nil
	}
	kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: Bucket, History: 1, Description: "What each tenant sent through Axiom's bulk mail by day, and what came back (forge 62c-3)"}))
	if errors.Is(err, jetstream.ErrBucketExists) {
		return js.KeyValue(ctx, Bucket)
	}
	return kv, err
}

func (d Deps) look(ctx context.Context, tenant uint64) (counted, error) {
	kv, err := d.bucket(ctx)
	if err != nil {
		return counted{}, log.Wrap(err)
	}
	c, _, err := lookIn(ctx, kv, tenant)
	return c, log.Wrap(err)
}

func lookIn(ctx context.Context, kv jetstream.KeyValue, tenant uint64) (counted, uint64, error) {
	var c counted
	e, err := kv.Get(ctx, idOf(tenant))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return c, 0, nil
	}
	if err != nil {
		return c, 0, err
	}
	return c, e.Revision(), json.Unmarshal(e.Value(), &c)
}

// count changes what a tenant sent, by compare-and-set. set says whether
// it changed anything.
func (d Deps) count(ctx context.Context, tenant uint64, set func(*counted) bool) (counted, error) {
	kv, err := d.bucket(ctx)
	if err != nil {
		return counted{}, log.Wrap(err)
	}
	for range 100 {
		c, rev, err := lookIn(ctx, kv, tenant)
		if err != nil {
			return c, log.Wrap(err)
		}
		if !set(&c) {
			return c, nil
		}
		c.prune(d.now())
		raw, _ := json.Marshal(c)
		if rev == 0 {
			_, err = kv.Create(ctx, idOf(tenant), raw)
		} else {
			_, err = kv.Update(ctx, idOf(tenant), raw, rev)
		}
		var ae *jetstream.APIError
		if err == nil {
			return c, nil
		}
		if !errors.Is(err, jetstream.ErrKeyExists) && !(errors.As(err, &ae) && ae.ErrorCode == jetstream.JSErrCodeStreamWrongLastSequence) && !strings.Contains(err.Error(), "wrong last sequence") {
			return c, log.Wrap(err)
		}
	}
	return counted{}, connectors.Errorf(connectors.CodeUnavailable, "much is being sent at once: try again")
}

// take counts up to n emails against a tenant's month, before they are
// sent, so that what is sent at once never passes the limit; giveBack
// takes back what was not sent after all.
func (d Deps) take(ctx context.Context, tenant uint64, n int, limit int64) (granted int, at time.Time, err error) {
	at = d.now()
	_, err = d.count(ctx, tenant, func(c *counted) bool {
		granted = int(max(0, min(int64(n), limit-c.month(at))))
		if granted > 0 {
			t := c.on(at)
			t.Sent, t.Judged = t.Sent+int64(granted), t.Judged+int64(granted)
		}
		return granted > 0
	})
	return granted, at, err
}

func (d Deps) giveBack(ctx context.Context, tenant uint64, n int, at time.Time) error {
	if n <= 0 {
		return nil
	}
	_, err := d.count(ctx, tenant, func(c *counted) bool {
		t := c.on(at)
		t.Sent, t.Judged = max(0, t.Sent-int64(n)), max(0, t.Judged-int64(n))
		return true
	})
	return err
}

// cameBack counts a bounce or a complaint once, and pauses the tenant when
// it is one too many.
func (d Deps) cameBack(ctx context.Context, tenant uint64, id string, complaint bool) error {
	c, err := d.count(ctx, tenant, func(c *counted) bool {
		if slices.Contains(c.Seen, id) {
			return false
		}
		c.Seen = append(c.Seen, id)
		if t := c.on(d.now()); complaint {
			t.Complained++
		} else {
			t.Bounced++
		}
		return true
	})
	if err != nil {
		return err
	}
	if why := c.week(d.now()).bad(); why != "" {
		return d.pause(ctx, tenant, ByAxiom, why)
	}
	return nil
}

// pause stops a tenant's sending until it is resumed, and tells those who
// run the tenant and the deployment when it was not a person who did it.
func (d Deps) pause(ctx context.Context, tenant uint64, by, why string) error {
	did := false
	a, err := d.changeTenant(ctx, tenant, func(a *Account) bool {
		if did = !a.Paused; did {
			at := d.now()
			a.Paused, a.PausedBy, a.PausedWhy, a.PausedAt = true, by, why, &at
		}
		return did
	})
	if err != nil || !did || by != ByAxiom && by != ByAmazon {
		return err
	}
	log.With("bulkTenant", tenant).Warn(ctx, "bulk mail of tenant %d is paused: %s", tenant, why)
	if d.Tell != nil {
		key := "bulkMail:" + text(tenant) + ":" + a.PausedAt.Format(time.RFC3339)
		d.Tell(ctx, tenant, "Your marketing email is paused", "Nothing more is sent, because "+why+". What was not sent yet is kept. Ask whoever runs this Axiom to look at it with you.", key)
		d.Tell(ctx, features.RootTenantID, a.TenantName+"'s bulk mail is paused", "Because "+why+". Look at it in Administration, Tenants, "+a.TenantName+", Bulk mail, and resume it when it is put right.", key+":root")
	}
	return nil
}
