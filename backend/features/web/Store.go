package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// Store keeps what fetching shares across processes, per tenant: fetched
// pages and robots.txt for a day, and each host's next allowed request
// time, so several processes researching one site take turns.
type Store interface {
	// Get reads a cached value.
	Get(ctx context.Context, tenant uint64, key string) ([]byte, bool)
	// Put caches a value for the store's time to live.
	Put(ctx context.Context, tenant uint64, key string, value []byte)
	// Turn waits for host's turn and books the next one gap later.
	Turn(ctx context.Context, tenant uint64, host string, gap time.Duration) error
}

// Key names a cached value: its kind and a hash of what it is for.
func Key(kind, of string) string {
	h := sha256.Sum256([]byte(of))
	return kind + "." + hex.EncodeToString(h[:16])
}

// CacheTTL is how long a fetched page or robots.txt is kept.
const CacheTTL = 24 * time.Hour

// KV is the Store over each tenant's JetStream: the bucket web_<tenant>,
// whose entries live a day.
func KV(js func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)) Store {
	return &kvStore{js: js, buckets: map[uint64]jetstream.KeyValue{}}
}

type kvStore struct {
	js      func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	mu      sync.Mutex
	buckets map[uint64]jetstream.KeyValue
}

func (s *kvStore) bucket(ctx context.Context, tenant uint64) (jetstream.KeyValue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if kv, ok := s.buckets[tenant]; ok {
		return kv, nil
	}
	if s.js == nil {
		return nil, errors.New("no JetStream")
	}
	js, err := s.js(ctx, tenant)
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("web_%d", tenant)
	kv, err := js.KeyValue(ctx, name)
	if err != nil {
		kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: name, History: 1, TTL: CacheTTL, MaxValueSize: 4 << 20,
			Description: "Web pages and robots.txt fetched for research, and each host's next request time"}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, name)
		}
	}
	if err != nil {
		return nil, err
	}
	s.buckets[tenant] = kv
	return kv, nil
}

func (s *kvStore) Get(ctx context.Context, tenant uint64, key string) ([]byte, bool) {
	kv, err := s.bucket(ctx, tenant)
	if err != nil {
		return nil, false
	}
	e, err := kv.Get(ctx, key)
	if err != nil {
		return nil, false
	}
	return e.Value(), true
}

func (s *kvStore) Put(ctx context.Context, tenant uint64, key string, value []byte) {
	if kv, err := s.bucket(ctx, tenant); err == nil {
		_, _ = kv.Put(ctx, key, value)
	}
}

// Turn books host's next request by compare-and-set on its entry, the
// time it may start; a booking lost to another process is tried again.
func (s *kvStore) Turn(ctx context.Context, tenant uint64, host string, gap time.Duration) error {
	kv, err := s.bucket(ctx, tenant)
	if err != nil {
		return nil // no shared store: go without the turn rather than fail
	}
	key := Key("host", host)
	for tries := 0; tries < 50; tries++ {
		now := time.Now()
		start := now
		var rev uint64
		if e, err := kv.Get(ctx, key); err == nil {
			rev = e.Revision()
			if ns, err := strconv.ParseInt(string(e.Value()), 10, 64); err == nil && time.Unix(0, ns).After(start) {
				start = time.Unix(0, ns)
			}
		}
		next := []byte(strconv.FormatInt(start.Add(gap).UnixNano(), 10))
		if rev == 0 {
			_, err = kv.Create(ctx, key, next)
		} else {
			_, err = kv.Update(ctx, key, next, rev)
		}
		if err != nil {
			continue // another process booked first
		}
		if wait := time.Until(start); wait > 0 {
			if wait > 2*time.Minute {
				return errors.New("the site is busy with other reads; try again later")
			}
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}
	return errors.New("could not take a turn on the site")
}

// Memory is a Store in this process, for tests.
func Memory() Store { return &memStore{values: map[string][]byte{}, next: map[string]time.Time{}} }

type memStore struct {
	mu     sync.Mutex
	values map[string][]byte
	next   map[string]time.Time
}

func (m *memStore) Get(_ context.Context, tenant uint64, key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.values[fmt.Sprint(tenant, "/", key)]
	return v, ok
}

func (m *memStore) Put(_ context.Context, tenant uint64, key string, value []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[fmt.Sprint(tenant, "/", key)] = value
}

func (m *memStore) Turn(ctx context.Context, tenant uint64, host string, gap time.Duration) error {
	m.mu.Lock()
	k := fmt.Sprint(tenant, "/", host)
	start := time.Now()
	if n := m.next[k]; n.After(start) {
		start = n
	}
	m.next[k] = start.Add(gap)
	m.mu.Unlock()
	select {
	case <-time.After(time.Until(start)):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// cached is a fetched response as the store keeps it.
type cached struct {
	Response
}

func encode(r Response) []byte { b, _ := json.Marshal(cached{r}); return b }

func decode(b []byte) (Response, bool) {
	var c cached
	if json.Unmarshal(b, &c) != nil {
		return Response{}, false
	}
	return c.Response, true
}
