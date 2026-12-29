package files

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// entry is what is known of a file uploaded for a message, under
// f.<file id> in nexus_files_<tenant>.
type entry struct {
	records.FileRef
	Channel string    `json:"channel"`
	User    uint64    `json:"user,string"`
	Guest   bool      `json:"guest,omitempty"` // counted against the guests' allowance
	At      time.Time `json:"at"`
	// Message is the message the sweep found holding it
	Message string `json:"message,omitempty"`
	// Next is when the sweep looks at it again
	Next time.Time `json:"next"`
}

// counter is a guest's uploads (g.<user>), or all guests' (guests).
type counter struct {
	Bytes int64   `json:"bytes"`
	Times []int64 `json:"times,omitempty"` // the last hour's uploads, Unix seconds
}

// bucketOf is a tenant's bucket; without make, nil when no file was ever
// uploaded there.
func (d Deps) bucketOf(ctx context.Context, tenant uint64, create bool) (jetstream.KeyValue, error) {
	if d.JetStreamFor == nil {
		return nil, errors.New("files: no JetStream")
	}
	js, err := d.JetStreamFor(ctx, tenant)
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("nexus_files_%d", tenant)
	kv, err := js.KeyValue(ctx, name)
	if !errors.Is(err, jetstream.ErrBucketNotFound) {
		return kv, err
	}
	if !create {
		return nil, nil
	}
	return js.CreateOrUpdateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: name, Description: "Files uploaded for Nexus messages, and what guests have stored"}))
}

func fileKey(id string) string         { return "f." + id }
func guestKey(user uint64) string      { return "g." + strconv.FormatUint(user, 10) }
func (e entry) due(now time.Time) bool { return !e.Next.After(now) }

const allGuests = "guests"

// entryOf is a file's entry; false when it was not uploaded for a message.
func (d Deps) entryOf(ctx context.Context, tenant uint64, id string) (entry, bool, error) {
	kv, err := d.bucketOf(ctx, tenant, false)
	if err != nil || kv == nil {
		return entry{}, false, err
	}
	raw, err := kv.Get(ctx, fileKey(id))
	if errors.Is(err, jetstream.ErrKeyNotFound) || errors.Is(err, jetstream.ErrInvalidKey) {
		return entry{}, false, nil
	}
	if err != nil {
		return entry{}, false, err
	}
	var e entry
	return e, true, json.Unmarshal(raw.Value(), &e)
}

// change changes a counter by compare-and-set, so every process shares it;
// fn refuses with an error.
func change(ctx context.Context, kv jetstream.KeyValue, key string, fn func(*counter) error) error {
	for try := 0; ; try++ {
		var c counter
		var rev uint64
		e, err := kv.Get(ctx, key)
		switch {
		case errors.Is(err, jetstream.ErrKeyNotFound):
		case err != nil:
			return err
		default:
			rev = e.Revision()
			if err := json.Unmarshal(e.Value(), &c); err != nil {
				return err
			}
		}
		if err := fn(&c); err != nil {
			return err
		}
		raw, _ := json.Marshal(c)
		if rev == 0 {
			_, err = kv.Create(ctx, key, raw)
		} else {
			_, err = kv.Update(ctx, key, raw, rev)
		}
		if err == nil || try >= 20 || !lost(err) {
			return err
		}
	}
}

// lost tells a write that another process won.
func lost(err error) bool {
	var api *jetstream.APIError
	return errors.Is(err, jetstream.ErrKeyExists) || errors.As(err, &api) && api.ErrorCode == jetstream.JSErrCodeStreamWrongLastSequence
}

// reserve takes a guest's upload of size bytes out of their allowance and
// the tenant's guests' (question 25).
func reserve(ctx context.Context, kv jetstream.KeyValue, l Limits, user uint64, size int64, now time.Time) error {
	err := change(ctx, kv, guestKey(user), func(c *counter) error {
		hour := now.Add(-time.Hour).Unix()
		recent := c.Times[:0:0]
		for _, t := range c.Times {
			if t > hour {
				recent = append(recent, t)
			}
		}
		if len(recent) >= l.PerHour {
			wait := time.Minute
			if len(recent) > 0 {
				wait = time.Unix(recent[0], 0).Add(time.Hour).Sub(now)
			}
			return refusal{status: 429, code: "too_many_files", retry: wait, message: fmt.Sprintf("You have attached %d files in the last hour. Try again in %s.", len(recent), minutes(wait))}
		}
		if c.Bytes+size > l.PerGuest {
			return refusal{status: 413, code: "storage_full", message: fmt.Sprintf("Your files here would take more than %s. Delete messages with files you no longer need; their space comes back a week later.", sizeText(l.PerGuest))}
		}
		c.Times, c.Bytes = append(recent, now.Unix()), c.Bytes+size
		return nil
	})
	if err != nil {
		return err
	}
	err = change(ctx, kv, allGuests, func(c *counter) error {
		if c.Bytes+size > l.AllGuests {
			return refusal{status: 413, code: "storage_full", message: "There is no room left for guests' files here. Ask whoever runs the space."}
		}
		c.Bytes += size
		return nil
	})
	if err != nil {
		_ = change(ctx, kv, guestKey(user), func(c *counter) error { c.Bytes = max(0, c.Bytes-size); return nil })
	}
	return err
}

// release gives back what reserve took, but for the upload's place in the
// hour.
func release(ctx context.Context, kv jetstream.KeyValue, user uint64, size int64) error {
	less := func(c *counter) error { c.Bytes = max(0, c.Bytes-size); return nil }
	return errors.Join(change(ctx, kv, guestKey(user), less), change(ctx, kv, allGuests, less))
}

func minutes(d time.Duration) string {
	if n := int((d + time.Minute - 1) / time.Minute); n > 1 {
		return strconv.Itoa(n) + " minutes"
	}
	return "a minute"
}

func sizeText(n int64) string {
	if n >= 1<<30 {
		return strconv.FormatFloat(float64(n)/(1<<30), 'f', -1, 64) + " GB"
	}
	return strconv.FormatFloat(float64(n)/(1<<20), 'f', -1, 64) + " MB"
}
