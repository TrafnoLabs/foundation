// Package maintenance is the deployment's notice of a planned pause (forge
// 23d-7b, documentation/ControlPlane.md › Maintenance notices): the host's
// axiomd announces it before a backup, a deploy or an upgrade, the control
// plane keeps it in the services account, and everyone with Axiom open,
// guests included, follows it with the maintenance.notice query.
package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/nats-io/nats.go/jetstream"
)

var log = logging.In("maintenance")

const (
	// Bucket keeps the one notice, in the services account.
	Bucket = "maintenance_notice"
	key    = "notice"
	// Query is the live query everyone reads it with.
	Query = "maintenance.notice"
	// Grace is how long after its expected end a notice nobody cleared
	// still counts: the work may take longer, but the machine that
	// announced it may also be gone.
	Grace = 5 * time.Minute
	// MaxAhead and MaxExpected bound what a daemon may announce.
	MaxAhead    = 24 * time.Hour
	MaxExpected = 2 * time.Hour
)

// Reasons are why a pause is planned.
var Reasons = []string{"backup", "deploy", "upgrade"}

// Notice is one planned pause of the whole deployment.
type Notice struct {
	ID              string    `json:"id"`
	Reason          string    `json:"reason"`
	StartsAt        time.Time `json:"startsAt"`
	ExpectedSeconds int       `json:"expectedSeconds"`
	Message         string    `json:"message,omitempty"`
}

// Until is when the notice stops counting by itself.
func (n Notice) Until() time.Time {
	return n.StartsAt.Add(time.Duration(n.ExpectedSeconds)*time.Second + Grace)
}

// Check refuses a notice that cannot be shown; now is when it was made.
func (n Notice) Check(now time.Time) error {
	known := false
	for _, r := range Reasons {
		known = known || r == n.Reason
	}
	switch {
	case n.ID == "":
		return log.Code("bad_notice").New("a notice needs an id")
	case !known:
		return log.Code("bad_notice").Errorf("the reason %q is not backup, deploy or upgrade", n.Reason)
	case n.StartsAt.IsZero() || n.StartsAt.Sub(now) > MaxAhead:
		return log.Code("bad_notice").New("a notice starts within a day")
	case n.ExpectedSeconds < 1 || n.ExpectedSeconds > int(MaxExpected/time.Second):
		return log.Code("bad_notice").New("a pause is expected to last from a second to two hours")
	case len(n.Message) > 300:
		return log.Code("bad_notice").New("a message has at most 300 characters")
	}
	return nil
}

// kept is the bucket's value: the last word said, a nil Notice once it was
// cleared, and when it was said, so an older one arriving late loses.
type kept struct {
	Notice *Notice   `json:"notice"`
	At     time.Time `json:"at"`
}

func open(ctx context.Context, js jetstream.JetStream) (jetstream.KeyValue, error) {
	if js == nil {
		return nil, errors.New("there is no JetStream")
	}
	kv, err := js.KeyValue(ctx, Bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: Bucket, History: 1, Description: "The planned pause everyone is told about (forge 23d-7b)"}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, Bucket)
		}
	}
	return kv, log.Wrap(err)
}

// Keep keeps the notice said at at, nil to clear it. Words may arrive
// twice, late or in several processes at once: the latest said stands.
func Keep(ctx context.Context, js jetstream.JetStream, n *Notice, at time.Time) error {
	kv, err := open(ctx, js)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(kept{Notice: n, At: at})
	for try := 0; try < 10; try++ {
		e, err := kv.Get(ctx, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			if _, err = kv.Create(ctx, key, raw); err == nil {
				return nil
			}
			if errors.Is(err, jetstream.ErrKeyExists) {
				continue
			}
			return log.Wrap(err)
		}
		if err != nil {
			return log.Wrap(err)
		}
		var k kept
		if json.Unmarshal(e.Value(), &k) == nil && !at.After(k.At) {
			return nil
		}
		if _, err = kv.Update(ctx, key, raw, e.Revision()); err == nil {
			return nil
		}
		var api *jetstream.APIError
		if !errors.As(err, &api) || api.ErrorCode != jetstream.JSErrCodeStreamWrongLastSequence {
			return log.Wrap(err)
		}
	}
	return log.Code("busy").New("the notice kept changing")
}

// Now is the notice that stands, nil without one.
func Now(ctx context.Context, js jetstream.JetStream, now time.Time) (*Notice, error) {
	kv, err := open(ctx, js)
	if err != nil {
		return nil, err
	}
	e, err := kv.Get(ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, log.Wrap(err)
	}
	var k kept
	if json.Unmarshal(e.Value(), &k) != nil || k.Notice == nil || !now.Before(k.Notice.Until()) {
		return nil, nil
	}
	return k.Notice, nil
}

// Result is the query's: the server's time, so that a browser whose clock
// is wrong still counts down right, and the notice, null without one.
type Result struct {
	Now    time.Time `json:"now"`
	Notice *Notice   `json:"notice"`
}

// Contribute registers maintenance.notice.
func Contribute(reg *extensions.Registry, js func() jetstream.JetStream) {
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: Query, Source: "maintenance"},
		Title:       "Maintenance notice",
		Description: "The planned pause of the whole deployment everyone is told about (forge 23d-7b): {now (the server's time), notice: {id, reason (backup, deploy, upgrade), startsAt, expectedSeconds, message} or null}. The same for every caller, guests included; null again when the pause is over or was called off.",
		Guests:      true,
		Tenantless:  true,
		Model:       live.ModelMay,
		Run:         func(f live.Feed) error { return follow(f, js()) },
	})
}

// follow sends the notice and each change, and null when it runs out. It
// opens the bucket again when a watch ends, since the pause itself may take
// NATS down.
func follow(f live.Feed, js jetstream.JetStream) error {
	ctx := f.Context()
	if js == nil {
		f.Snapshot(Result{Now: time.Now().UTC()}, nil)
		<-ctx.Done()
		return nil
	}
	started := false
	send := func(n *Notice) {
		r := Result{Now: time.Now().UTC(), Notice: n}
		if !started {
			started = true
			f.Snapshot(r, nil)
			return
		}
		raw, _ := json.Marshal(r)
		f.Change(live.Delta{Op: "replace", Value: raw}, nil)
	}
	for ctx.Err() == nil {
		if err := watch(ctx, js, send); err != nil && ctx.Err() == nil {
			log.Warn(ctx, "following the maintenance notice: %v", err)
			if !started {
				send(nil) // never a page that waits for a notice
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return nil
}

func watch(ctx context.Context, js jetstream.JetStream, send func(*Notice)) error {
	kv, err := open(ctx, js)
	if err != nil {
		return err
	}
	w, err := kv.Watch(ctx, key)
	if err != nil {
		return log.Wrap(err)
	}
	defer w.Stop()
	over := time.NewTimer(time.Hour)
	over.Stop()
	defer over.Stop()
	any := false
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-over.C:
			send(nil)
		case e, ok := <-w.Updates():
			if !ok {
				return nil
			}
			if e == nil { // what there was has been read
				if !any {
					send(nil)
				}
				continue
			}
			any = true
			var k kept
			if e.Operation() == jetstream.KeyValuePut {
				_ = json.Unmarshal(e.Value(), &k)
			}
			over.Stop()
			if k.Notice != nil {
				left := time.Until(k.Notice.Until())
				if left <= 0 {
					k.Notice = nil
				} else {
					over.Reset(left)
				}
			}
			send(k.Notice)
		}
	}
}
