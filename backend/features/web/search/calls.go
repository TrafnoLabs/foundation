package search

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
)

// Feature is the usage records' feature for searches.
const Feature = "web-search"

// CacheTTL is how long the tenant's bucket keeps a search's result at most;
// the settings' cacheMinutes say how old a result may be.
const CacheTTL = MaxCacheMinutes * time.Minute

// Store keeps searches' results per tenant, shared by every process, for
// CacheTTL.
type Store interface {
	Get(ctx context.Context, tenant uint64, key string) ([]byte, bool)
	Put(ctx context.Context, tenant uint64, key string, value []byte)
}

// KV is the Store over each tenant's JetStream: the bucket
// web_search_<tenant>.
func KV(js func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)) Store {
	return &kvStore{buckets: buckets{js: js, config: func(tenant uint64) jetstream.KeyValueConfig {
		return natsd.KV(jetstream.KeyValueConfig{Bucket: fmt.Sprintf("web_search_%d", tenant), History: 1, TTL: CacheTTL, MaxValueSize: 2 << 20,
			Description: "Web searches' results, kept a while so a retry or a second agent pays once (forge 67a)"})
	}}}
}

type kvStore struct{ buckets buckets }

func (s *kvStore) Get(ctx context.Context, tenant uint64, key string) ([]byte, bool) {
	kv, err := s.buckets.of(ctx, tenant)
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
	if kv, err := s.buckets.of(ctx, tenant); err == nil {
		_, _ = kv.Put(ctx, key, value)
	}
}

// Memory is a Store in this process, for tests; entries live ttl.
func Memory(ttl time.Duration) Store {
	return &memStore{ttl: ttl, values: map[string]memEntry{}}
}

type memEntry struct {
	value []byte
	at    time.Time
}

type memStore struct {
	ttl    time.Duration
	mu     sync.Mutex
	values map[string]memEntry
}

func (m *memStore) Get(_ context.Context, tenant uint64, key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.values[fmt.Sprint(tenant, "/", key)]
	if !ok || time.Since(e.at) > m.ttl {
		return nil, false
	}
	return e.value, true
}

func (m *memStore) Put(_ context.Context, tenant uint64, key string, value []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[fmt.Sprint(tenant, "/", key)] = memEntry{value, time.Now()}
}

// Meter records one search a provider answered (usage.Recorder.Charge in
// a server): its type as the model, the operation, the HTTP status and
// its cost. ctx carries the call's principal and Meta.
type Meter func(ctx context.Context, provider, op string, status int, start time.Time, costMicros int64, currency string)

// Deps are what searching needs: the connector bus, the tenant's cache,
// the usage meter, the settings, the day's budgets and the connection to
// use when neither the call nor the settings name one (the tenant's first
// web.search connection the caller may use).
type Deps struct {
	Connectors connectors.Deps
	Cache      Store
	Meter      Meter
	Default    func(args features.ServiceArgs) string
	Config     config.Reader // web.search and ai.policy; nil reads the defaults
	Budget     Budget        // nil counts nothing
	// Warn tells the tenant's Owners that 80% of the day's searches are
	// used, once a day (day is YYYYMMDD).
	Warn func(ctx context.Context, tenant uint64, day string, used, limit int)
}

// kept is a result as the cache holds it.
type kept struct {
	At      time.Time `json:"at"`
	Results Results   `json:"results"`
}

// key names a search in the cache: the connection, the operation and the
// normalized arguments.
func key(connection, op string, args any) string {
	b, _ := json.Marshal(args)
	h := sha256.Sum256([]byte(connection + "\x00" + op + "\x00" + string(b)))
	return op + "." + hex.EncodeToString(h[:16])
}

// Search searches through the connector bus as the call's principal on
// connection (Deps.Default when empty), from the tenant's cache when the
// same search ran lately. It is checked first: who asks, where, holding what
// (may), and the day's budgets, which an answer from the cache leaves alone.
func Search(args features.ServiceArgs, d Deps, connection string, a Args) (Results, *connectors.Error) {
	n, err := Normalize(a)
	if err != nil {
		return Results{}, asError(err)
	}
	return call(args, d, connection, "search", n)
}

// Similar finds pages like a page, as Search does.
func Similar(args features.ServiceArgs, d Deps, connection string, a SimilarArgs) (Results, *connectors.Error) {
	n, err := NormalizeSimilar(a)
	if err != nil {
		return Results{}, asError(err)
	}
	return call(args, d, connection, "similar", n)
}

func asError(err error) *connectors.Error {
	var ce *connectors.Error
	if errors.As(err, &ce) {
		return ce
	}
	return connectors.Errorf(connectors.CodeInvalid, "%v", err)
}

func call(args features.ServiceArgs, d Deps, connection, op string, in any) (Results, *connectors.Error) {
	set, err := d.settings(args)
	if err != nil {
		return Results{}, connectors.Errorf(connectors.CodeUnavailable, "the web search settings cannot be read")
	}
	if e := d.may(args, set); e != nil {
		return Results{}, e
	}
	if connection = d.connection(args, connection, set); connection == "" {
		return Results{}, refused("web search is off: the tenant has no web search connection")
	}
	if d.Connectors.Dispatcher == nil {
		return Results{}, connectors.Errorf(connectors.CodeUnavailable, "there is no connector bus here")
	}
	ctx, tenant := args.Context(), args.Principal.TenantID
	k := key(connection, op, in)
	keep := time.Duration(min(set.CacheMinutes, MaxCacheMinutes)) * time.Minute
	if d.Cache != nil && keep > 0 {
		if raw, ok := d.Cache.Get(ctx, tenant, k); ok {
			var c kept
			if json.Unmarshal(raw, &c) == nil && time.Since(c.At) < keep {
				c.Results.Cached = true
				return c.Results, nil
			}
		}
	}
	back, e := d.take(args, set, time.Now())
	if e != nil {
		return Results{}, e
	}
	raw, _ := json.Marshal(in)
	start := time.Now()
	res, e := d.Connectors.Dispatcher.Call(args, connectors.Call{Contract: ContractRef, Operation: op, Connection: connection, Args: raw})
	if e != nil {
		back()
		return Results{}, e
	}
	var r Results
	if err := json.Unmarshal(res, &r); err != nil {
		return Results{}, connectors.Errorf(connectors.CodeUnavailable, "the reply is not %s's result: %v", op, err)
	}
	if r.Results == nil {
		r.Results = []Result{}
	}
	if d.Meter != nil {
		p := ProfileOf(r.Provider)
		sa := args
		sa.Meta = sa.Meta.WithFeature(Feature)
		if r.CostMicros > 0 {
			p.CostMicros, p.Currency = r.CostMicros, r.Currency // what this search cost, as the provider says
		}
		d.Meter(sa.CallContext(), r.Provider, op, http.StatusOK, start, p.CostMicros, p.Currency)
	}
	if d.Cache != nil && keep > 0 {
		r.Cached = false
		if b, err := json.Marshal(kept{At: time.Now(), Results: r}); err == nil {
			d.Cache.Put(ctx, tenant, k, b)
		}
	}
	return r, nil
}
