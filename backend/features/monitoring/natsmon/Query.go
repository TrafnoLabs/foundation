package natsmon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/nats-io/nats.go/jetstream"
)

// QueryName is the live table of NATS's streams.
const QueryName = "monitoring.nats"

// QueryDeps are what the query reads.
type QueryDeps struct {
	// Control is the control account's JetStream, nil where this process
	// has no part in the control plane.
	Control jetstream.JetStream
	// Tenants gives the tenants' names.
	Tenants func(ctx context.Context) (map[uint64]string, error)
}

// Params choose streams.
type Params struct {
	Tenant string `json:"tenant"`
	Kind   string `json:"kind"`
	Search string `json:"search"`
	Behind bool   `json:"behind"`
	Limit  int    `json:"limit"`
}

// Total sums a kind of stream over the tenants chosen.
type Total struct {
	Kind      string  `json:"kind"`
	Streams   int     `json:"streams"`
	Messages  uint64  `json:"messages"`
	Bytes     uint64  `json:"bytes"`
	PerSecond float64 `json:"perSecond"`
	Behind    int     `json:"behind"` // streams somebody is behind on
}

// Result is the query's.
type Result struct {
	// At is when NATS was last read, null when nothing has read it for a
	// minute.
	At        *time.Time `json:"at"`
	Collector string     `json:"collector"`
	Servers   []Server   `json:"servers"`
	Totals    []Total    `json:"totals"`
	Streams   []Stream   `json:"streams"` // those behind first, then the busiest
	Count     int        `json:"count"`   // of streams chosen; more than Streams past the limit
}

const (
	defaultLimit = 200
	maxLimit     = 2000
)

// Contribute registers monitoring.nats.
func Contribute(reg *extensions.Registry, deps func() QueryDeps) {
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: QueryName, Source: "monitoring"},
		Title:       "NATS streams",
		Description: "What NATS carries, read every 15 seconds: {at (null when nothing reads it), collector, servers: [{name, memory, cpu, connections, inPerSecond, outPerSecond, slowConsumers, stored, storeLimit, …}], totals: [{kind, streams, messages, bytes, perSecond, behind}], streams: [{tenant, tenantName, kind (events, projections, jobs, connectors, activity, files, push, control, state), title, name, messages, bytes, perSecond, lastAt, readers, behind, consumers: [{kind (projector, follower, queue, trigger, consumer), title, about, pending, ackPending, redelivered, behind, oldestSeconds}]}], count}. Streams that somebody is behind on come first, then the busiest. Root tenant only.",
		Params: json.RawMessage(`{"type":"object","properties":{
  "tenant":{"type":"string","description":"One tenant's id; \"0\" for streams of no one tenant. Left out, every tenant's"},
  "kind":{"type":"string","description":"One kind of stream: events, projections, jobs, connectors, activity, files, push, control or state"},
  "search":{"type":"string","description":"Words in the name of a stream, tenant or consumer"},
  "behind":{"type":"boolean","description":"Only streams somebody is behind on"},
  "limit":{"type":"integer","description":"At most this many streams (200, at most 2000)"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{"behind":true}`), json.RawMessage(`{"tenant":"1","kind":"events"}`)},
		Action:   "infra.read", // on the principal's tenant, which the infra type pins to the root tenant
		Model:    live.ModelMay,
		Run:      func(f live.Feed) error { return run(f, deps()) },
	})
}

// table is the bucket read whole.
type table struct {
	at        time.Time
	collector string
	servers   []Server
	streams   []Stream
}

func (t *table) take(key string, value []byte) {
	if key == keyServers {
		var s serverTable
		if json.Unmarshal(value, &s) == nil {
			t.at, t.collector, t.servers = s.At, s.Collector, s.Servers
		}
	}
}

func readTable(ctx context.Context, kv jetstream.KeyValue) (*table, error) {
	keys, err := kv.Keys(ctx)
	if errors.Is(err, jetstream.ErrNoKeysFound) {
		return &table{}, nil
	}
	if err != nil {
		return nil, log.Wrap(err)
	}
	t := &table{}
	for _, k := range keys {
		e, err := kv.Get(ctx, k)
		if err != nil {
			continue
		}
		t.take(k, e.Value())
		if strings.HasPrefix(k, keyTenant) {
			var v tenantTable
			if json.Unmarshal(e.Value(), &v) == nil {
				t.streams = append(t.streams, v.Streams...)
			}
		}
	}
	return t, nil
}

// Read is the table once (forge 72f-1), for whoever has checked that the
// reader may see it.
func Read(ctx context.Context, d QueryDeps, p Params) (Result, error) {
	t := &table{}
	if d.Control != nil {
		kv, err := d.Control.KeyValue(ctx, Bucket)
		if err != nil && !errors.Is(err, jetstream.ErrBucketNotFound) {
			return Result{}, log.Wrap(err)
		}
		if err == nil {
			if t, err = readTable(ctx, kv); err != nil {
				return Result{}, err
			}
			if time.Since(t.at) >= TableTTL {
				t = &table{}
			}
		}
	}
	var names map[uint64]string
	if d.Tenants != nil {
		names, _ = d.Tenants(ctx)
	}
	return choose(t, p, names), nil
}

// choose is the result of the table for the parameters.
func choose(t *table, p Params, names map[uint64]string) Result {
	r := Result{Collector: t.collector, Servers: t.servers, Totals: []Total{}, Streams: []Stream{}}
	if r.Servers == nil {
		r.Servers = []Server{}
	}
	if !t.at.IsZero() {
		r.At = &t.at
	}
	words := strings.Fields(strings.ToLower(p.Search))
	totals := map[string]*Total{}
	for _, s := range t.streams {
		if p.Tenant != "" && strconv.FormatUint(s.Tenant, 10) != p.Tenant || p.Kind != "" && s.Kind != p.Kind || p.Behind && !s.Behind {
			continue
		}
		s.TenantName = names[s.Tenant]
		if len(words) > 0 && !s.matches(words) {
			continue
		}
		o := totals[s.Kind]
		if o == nil {
			o = &Total{Kind: s.Kind}
			totals[s.Kind] = o
		}
		o.Streams++
		o.Messages += s.Messages
		o.Bytes += s.Bytes
		o.PerSecond += s.PerSecond
		if s.Behind {
			o.Behind++
		}
		r.Streams = append(r.Streams, s)
	}
	for _, o := range totals {
		r.Totals = append(r.Totals, *o)
	}
	slices.SortFunc(r.Totals, func(a, b Total) int { return cmp.Compare(a.Kind, b.Kind) })
	slices.SortFunc(r.Streams, func(a, b Stream) int {
		if a.Behind != b.Behind {
			if a.Behind {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.oldest(), a.oldest()), cmp.Compare(b.PerSecond, a.PerSecond), b.LastAt.Compare(a.LastAt),
			cmp.Compare(a.Tenant, b.Tenant), cmp.Compare(a.Name, b.Name))
	})
	r.Count = len(r.Streams)
	limit := p.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	r.Streams = r.Streams[:min(len(r.Streams), limit, maxLimit)]
	return r
}

// oldest is the longest wait of anybody who is behind.
func (s Stream) oldest() float64 {
	o := 0.0
	for _, c := range s.Consumers {
		if c.reported() {
			o = max(o, c.OldestSeconds)
		}
	}
	return o
}

func (s Stream) matches(words []string) bool {
	all := strings.ToLower(s.Title + " " + s.Name + " " + s.TenantName)
	for _, c := range s.Consumers {
		all += " " + strings.ToLower(c.Title+" "+c.About)
	}
	for _, w := range words {
		if !strings.Contains(all, w) {
			return false
		}
	}
	return true
}

// run sends the table, and again after each reading.
func run(f live.Feed, d QueryDeps) error {
	var p Params
	_ = json.Unmarshal(f.Params(), &p)
	ctx := f.Context()
	started := false
	send := func(t *table) {
		var names map[uint64]string
		if d.Tenants != nil {
			names, _ = d.Tenants(ctx)
		}
		r := choose(t, p, names)
		if !started {
			started = true
			f.Snapshot(r, nil)
			return
		}
		raw, _ := json.Marshal(r)
		f.Change(live.Delta{Op: "replace", Value: raw}, nil)
	}
	if d.Control == nil {
		send(&table{})
		<-ctx.Done()
		return nil
	}
	for ctx.Err() == nil {
		if err := follow(ctx, d.Control, send); err != nil && ctx.Err() == nil {
			log.Warn(ctx, "following NATS's figures: %v", err)
			if !started {
				send(&table{})
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
	return nil
}

// follow sends the table after each of the collector's rounds, which writes
// the servers first and then the tenants, and an empty one when no round
// has come for a while. It returns when its watch ends.
func follow(ctx context.Context, js jetstream.JetStream, send func(*table)) error {
	kv, err := js.KeyValue(ctx, Bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		send(&table{}) // nobody has read them yet
		return nil
	}
	if err != nil {
		return log.Wrap(err)
	}
	w, err := kv.WatchAll(ctx)
	if err != nil {
		return log.Wrap(err)
	}
	defer func() { _ = w.Stop() }()
	head := &table{}
	tenants := map[string]tenantTable{}
	settle, stale := time.NewTimer(time.Hour), time.NewTimer(TableTTL)
	settle.Stop()
	defer settle.Stop()
	defer stale.Stop()
	now := func() {
		t := &table{}
		if time.Since(head.at) < TableTTL {
			*t = *head
			for _, v := range tenants {
				if time.Since(v.At) < TableTTL {
					t.streams = append(t.streams, v.Streams...)
				}
			}
		}
		send(t)
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-stale.C:
			now()
		case <-settle.C:
			now()
		case e, ok := <-w.Updates():
			if !ok {
				return nil
			}
			if e == nil { // what there was has been read
				settle.Stop()
				now()
				continue
			}
			if e.Operation() != jetstream.KeyValuePut {
				delete(tenants, e.Key())
				continue
			}
			head.take(e.Key(), e.Value())
			if strings.HasPrefix(e.Key(), keyTenant) {
				var v tenantTable
				if json.Unmarshal(e.Value(), &v) == nil {
					tenants[e.Key()] = v
				}
			}
			settle.Reset(200 * time.Millisecond)
			stale.Reset(TableTTL)
		}
	}
}
