// Package hold keeps a restored deployment from acting on old work (forge
// 23d-7d, documentation/ControlPlane.md › Work held after a restore): a
// backup's jobs, schedules and event sources are those of hours ago, and
// running them as usual would send mail and publish posts a second time.
// A server started with --hold-work lets people sign in and look, but runs
// no job, trigger or event source and calls no outside service to change
// anything, until an administrator releases the work.
package hold

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/nats-io/nats.go/jetstream"
)

var log = logging.In("hold")

const (
	// Bucket keeps the hold, in the services account, so that every
	// process holds and is released together.
	Bucket = "work_hold"
	key    = "hold"
)

// State is the hold as kept.
type State struct {
	// Since is when the restored backup was taken, which also names the
	// hold: a server restarted with the same --hold-work after a release
	// is not held again.
	Since      time.Time `json:"since"`
	HeldAt     time.Time `json:"heldAt"`
	ReleasedAt time.Time `json:"releasedAt,omitzero"`
	ReleasedBy string    `json:"releasedBy,omitempty"`
}

// Held tells whether work is held.
func (s State) Held() bool { return !s.HeldAt.IsZero() && s.ReleasedAt.IsZero() }

// Hold is a process's view of it. A nil Hold holds nothing.
type Hold struct {
	js    jetstream.JetStream
	mu    sync.Mutex
	state State
	free  chan struct{} // closed once released
}

// Open reads the hold, after making one for the backup taken at since
// ("" makes none; RFC 3339). prepare runs before a new hold is kept, to
// stop what goes by JetStream's state alone; it may run again when the
// process stops in between.
func Open(ctx context.Context, js jetstream.JetStream, since string, prepare func(context.Context) error) (*Hold, error) {
	h := &Hold{js: js, free: make(chan struct{})}
	kv, err := js.KeyValue(ctx, Bucket)
	missing := errors.Is(err, jetstream.ErrBucketNotFound)
	if err != nil && !missing {
		return nil, log.Wrap(err)
	}
	if missing && since == "" {
		close(h.free)
		return h, nil
	}
	if missing {
		kv, err = js.CreateOrUpdateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: Bucket, History: 1, Description: "Whether a restored deployment's work is held"}))
		if err != nil {
			return nil, log.Wrap(err)
		}
	}
	var at time.Time
	if since != "" {
		if at, err = time.Parse(time.RFC3339, since); err != nil {
			return nil, log.Code("bad_hold").Errorf("--hold-work is the time the restored backup was taken, such as 2026-12-22T14:17:00Z, not %q", since)
		}
	}
	for try := 0; ; try++ {
		st, rev, err := read(ctx, kv)
		if err != nil {
			return nil, err
		}
		if since == "" || (st.Since.Equal(at) && !st.HeldAt.IsZero()) {
			h.state = st
			break
		}
		if prepare != nil {
			if err := prepare(ctx); err != nil {
				return nil, err
			}
		}
		st = State{Since: at.UTC(), HeldAt: time.Now().UTC()}
		if err := write(ctx, kv, st, rev); err != nil {
			if try < 5 {
				continue // another process made it
			}
			return nil, err
		}
		h.state = st
		break
	}
	if !h.state.Held() {
		close(h.free)
		return h, nil
	}
	log.Warn(ctx, "work is held: this server was restored from the backup of %s; no job, trigger or event source runs until an administrator releases it", h.state.Since.Format(time.RFC3339))
	go h.follow(ctx)
	return h, nil
}

func read(ctx context.Context, kv jetstream.KeyValue) (State, uint64, error) {
	var st State
	e, err := kv.Get(ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return st, 0, nil
	}
	if err != nil {
		return st, 0, log.Wrap(err)
	}
	return st, e.Revision(), log.Wrap(json.Unmarshal(e.Value(), &st))
}

func write(ctx context.Context, kv jetstream.KeyValue, st State, rev uint64) error {
	raw, _ := json.Marshal(st)
	var err error
	if rev == 0 {
		_, err = kv.Create(ctx, key, raw)
	} else {
		_, err = kv.Update(ctx, key, raw, rev)
	}
	return log.Wrap(err)
}

// follow waits for the release, which any process may make.
func (h *Hold) follow(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.free:
			return
		case <-t.C:
		}
		kv, err := h.js.KeyValue(ctx, Bucket)
		if err != nil {
			continue
		}
		if st, _, err := read(ctx, kv); err == nil && !st.HeldAt.IsZero() && !st.Held() {
			h.released(st)
			return
		}
	}
}

func (h *Hold) released(st State) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state.Held() {
		h.state = st
		close(h.free)
	}
}

// State is the hold now.
func (h *Hold) State() State {
	if h == nil {
		return State{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state
}

// Held tells whether work is held.
func (h *Hold) Held() bool { return h.State().Held() }

// Wait returns once work may run: true, or false when ctx ended first.
func (h *Hold) Wait(ctx context.Context) bool {
	if h == nil {
		return ctx.Err() == nil
	}
	select {
	case <-h.free:
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

// Release lets work run, in every process. Released twice, the first
// release stands.
func (h *Hold) Release(ctx context.Context, by string) error {
	if !h.Held() {
		return nil
	}
	kv, err := h.js.KeyValue(ctx, Bucket)
	if err != nil {
		return log.Wrap(err)
	}
	for try := 0; ; try++ {
		st, rev, err := read(ctx, kv)
		if err != nil {
			return err
		}
		if st.Held() {
			st.ReleasedAt, st.ReleasedBy = time.Now().UTC(), by
			if err := write(ctx, kv, st, rev); err != nil {
				if try < 5 {
					continue
				}
				return err
			}
		}
		h.released(st)
		log.Info(ctx, "work is released")
		return nil
	}
}
