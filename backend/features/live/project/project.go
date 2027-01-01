// Package project keeps the live core's streams and projections: one event
// stream per tenant and area, made when first used, and one KV bucket per
// tenant and projector, kept current by a durable consumer
// (documentation/Live.md › Projections). It is the live.Store queries read.
package project

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/metrics"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

var log = live.Log.Tags("project")

// Duplicates is how long the streams drop a command resent with the same id.
const Duplicates = 10 * time.Minute

// Projections is the live core's streams and projection buckets.
type Projections struct {
	js       jetstream.JetStream
	acc      natsd.Accounts // each tenant's account (forge 20a-3); nil: js for every tenant
	reg      *extensions.Registry
	mu       sync.Mutex
	streams  map[string]jetstream.Stream
	making   sync.Map // stream name → *sync.Mutex, one maker per name (forge 20a-1)
	buckets  map[string]jetstream.KeyValue
	running  map[string]jetstream.ConsumeContext
	noted    sync.Map // resolved projectors written down (NoteResolved)
	settled  sync.Map // "<tenant>/<resolved id>" a read waited for once (SettleOnce)
	upTo     sync.Map // "<tenant>/<resolved id>" → *atomic.Uint64, how far Settle last saw it folded
	ctx      context.Context
	cancel   context.CancelFunc
	stopping bool
	resolver Resolver
	values   values // the large values read last
	shared   shared // the projections followed for those who watch them
	recent   recent // what this process committed a moment ago
}

// Resolver finds a projector the registry does not hold, per tenant: an
// installed app's (forge 26d-1), whose id (app.<appId>.<name>) stands for
// the projector of its current generation. ok is false when there is none.
type Resolver func(ctx context.Context, tenant uint64, id string) (pr live.Projector, ok bool, err error)

// SetResolver sets the resolver of projectors outside the registry; call
// it before the first use.
func (p *Projections) SetResolver(r Resolver) { p.resolver = r }

// resolve is the projector an id names in a tenant: the registry's, else
// the resolver's.
func (p *Projections) resolve(ctx context.Context, tenant uint64, id string) (live.Projector, error) {
	if pr, ok := p.Projector(id); ok {
		return pr, nil
	}
	if p.resolver != nil {
		pr, ok, err := p.resolver(ctx, tenant, id)
		if err != nil {
			return live.Projector{}, err
		}
		if ok {
			return pr, nil
		}
	}
	return live.Projector{}, log.Code("projection_unknown").Errorf("no projector %q", id)
}

var _ live.Store = (*Projections)(nil)

func New(js jetstream.JetStream, reg *extensions.Registry) *Projections {
	ctx, cancel := context.WithCancel(context.Background())
	return &Projections{js: js, reg: reg, streams: map[string]jetstream.Stream{}, buckets: map[string]jetstream.KeyValue{},
		running: map[string]jetstream.ConsumeContext{}, ctx: ctx, cancel: cancel}
}

// JetStream is the shared connection: the application account, where
// what is not one tenant's lives (connectors' state, forge 20a-3). A
// tenant's own streams and buckets are reached through JetStreamFor.
func (p *Projections) JetStream() jetstream.JetStream { return p.js }

// SetAccounts gives each tenant its own NATS account (forge 20a-3); call
// it before the first use.
func (p *Projections) SetAccounts(a natsd.Accounts) { p.acc = a }

// JetStreamFor is the JetStream holding the tenant's streams and buckets.
func (p *Projections) JetStreamFor(ctx context.Context, tenant uint64) (jetstream.JetStream, error) {
	return natsd.For(ctx, p.acc, p.js, tenant)
}

// ConnFor is the NATS connection of tenant's account, for core NATS
// subjects such as ephemeral signals (forge 26d-1).
func (p *Projections) ConnFor(ctx context.Context, tenant uint64) (*nats.Conn, error) {
	js, err := p.JetStreamFor(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return js.Conn(), nil
}

// Registry is the registry the projectors come from.
func (p *Projections) Registry() *extensions.Registry { return p.reg }

// Close stops every projector.
func (p *Projections) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopping = true
	for _, c := range p.running {
		c.Stop()
	}
	p.cancel()
	p.values.close()
}

// Stream makes sure the tenant's area stream exists. Events are kept
// forever (001-ServerUI question 6), and a command's several events are
// published as one atomic batch (forge 03h).
func (p *Projections) Stream(ctx context.Context, tenant uint64, area live.Area) (jetstream.Stream, error) {
	name := live.StreamName(tenant, area)
	p.mu.Lock()
	s := p.streams[name]
	p.mu.Unlock()
	if s != nil {
		return s, nil
	}
	if !live.ValidToken(string(area)) {
		return nil, log.Errorf("%q is not a valid area", area)
	}
	// One goroutine makes a stream while the others wait for it: on a
	// cluster every CreateOrUpdate is a round of the meta group, and a
	// hundred at once time out (forge 20a-1)
	m, _ := p.making.LoadOrStore(name, &sync.Mutex{})
	m.(*sync.Mutex).Lock()
	defer m.(*sync.Mutex).Unlock()
	p.mu.Lock()
	s = p.streams[name]
	p.mu.Unlock()
	if s != nil {
		return s, nil
	}
	js, err := p.JetStreamFor(ctx, tenant)
	if err != nil {
		return nil, err
	}
	s, err = made(func() (jetstream.Stream, error) {
		cfg := natsd.Stream(jetstream.StreamConfig{
			Name: name, Description: "Every change in the area " + string(area), Subjects: []string{live.StreamSubjects(tenant, area)}, Storage: jetstream.FileStorage,
			Retention: jetstream.LimitsPolicy, MaxAge: area.Kept(), Duplicates: Duplicates, AllowDirect: true, AllowAtomicPublish: true,
		})
		// an existing stream keeps its replicas: raising them is
		// `cli nats replicas`'s, never a side effect of first use
		if old, err := js.Stream(ctx, name); err == nil {
			cfg.Replicas, cfg.Placement = old.CachedInfo().Config.Replicas, old.CachedInfo().Config.Placement
		}
		return js.CreateOrUpdateStream(ctx, cfg)
	})
	if err != nil {
		return nil, log.Wrapf(err, "cannot make the event stream %s", name)
	}
	p.mu.Lock()
	p.streams[name] = s
	p.mu.Unlock()
	return s, nil
}

// made makes a stream or bucket, trying again when another process (or
// goroutine) made it at the same moment: CreateOrUpdate then fails with
// "stream name already in use", and the next try updates the one it made
// (forge 16a, two processes reading a person's workspaces at once).
func made[T any](make func() (T, error)) (T, error) {
	var v T
	var err error
	for range 5 {
		if v, err = make(); err == nil || !errors.Is(err, jetstream.ErrStreamNameAlreadyInUse) {
			return v, err
		}
		time.Sleep(20 * time.Millisecond)
	}
	return v, err
}

// Projector finds a projector by id.
func (p *Projections) Projector(id string) (live.Projector, bool) {
	for _, pr := range live.Projectors.All(p.reg) {
		if pr.ID == id {
			return pr, true
		}
	}
	return live.Projector{}, false
}

// Bucket makes sure the tenant's projection exists and its projector runs.
func (p *Projections) Bucket(ctx context.Context, tenant uint64, projector string) (jetstream.KeyValue, error) {
	name := live.Bucket(tenant, projector)
	p.mu.Lock()
	kv := p.buckets[name]
	p.mu.Unlock()
	if kv != nil {
		return kv, nil
	}
	pr, err := p.resolve(ctx, tenant, projector)
	if err != nil {
		return nil, err
	}
	if pr.ID != projector {
		// A resolved projector's bucket is its generation's
		name = live.Bucket(tenant, pr.ID)
		p.mu.Lock()
		kv = p.buckets[name]
		p.mu.Unlock()
		if kv != nil {
			return kv, nil
		}
	}
	stream, err := p.Stream(ctx, tenant, pr.Area)
	if err != nil {
		return nil, err
	}
	js, err := p.JetStreamFor(ctx, tenant)
	if err != nil {
		return nil, err
	}
	kv, err = made(func() (jetstream.KeyValue, error) {
		return js.CreateOrUpdateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: name, Description: pr.Title, History: 1, Storage: jetstream.FileStorage}))
	})
	if err != nil {
		return nil, log.Wrapf(err, "cannot make the projection %s", name)
	}
	if err := p.allowAtomic(ctx, js, "KV_"+name); err != nil {
		return nil, err
	}
	p.refold(ctx, tenant, pr, kv)
	if err := p.run(ctx, tenant, pr, stream, kv); err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.buckets[name] = kv
	p.mu.Unlock()
	return kv, nil
}

// allowAtomic lets a bucket's stream take atomic batches, so a batch of
// events is written to a projection all at once.
func (p *Projections) allowAtomic(ctx context.Context, js jetstream.JetStream, stream string) error {
	s, err := js.Stream(ctx, stream)
	if err != nil {
		return log.Wrapf(err, "cannot read the stream %s", stream)
	}
	cfg := s.CachedInfo().Config
	if cfg.AllowAtomicPublish {
		return nil
	}
	cfg.AllowAtomicPublish = true
	if _, err := js.UpdateStream(ctx, cfg); err != nil {
		return log.Wrapf(err, "cannot allow atomic batches on %s", stream)
	}
	return nil
}

// consumerName is a projector's durable consumer.
func consumerName(id string) string { return "prj_" + strings.ReplaceAll(id, ".", "_") }

// run starts the projector's durable consumer on the stream. MaxAckPending
// 1 keeps events strictly in order.
func (p *Projections) run(ctx context.Context, tenant uint64, pr live.Projector, stream jetstream.Stream, kv jetstream.KeyValue) error {
	key := fmt.Sprintf("%d/%s", tenant, pr.ID)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running[key] != nil || p.stopping {
		return nil
	}
	filters := []string{live.StreamSubjects(tenant, pr.Area)}
	if len(pr.Types) > 0 {
		filters = filters[:0]
		for _, t := range pr.Types {
			filters = append(filters, fmt.Sprintf("evt.%d.%s.%s.>", tenant, pr.Area, t))
		}
	}
	cons, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable: consumerName(pr.ID), Description: "Keeps the projection " + cmp.Or(pr.Title, pr.ID) + ".", FilterSubjects: filters,
		AckPolicy: jetstream.AckExplicitPolicy, DeliverPolicy: jetstream.DeliverAllPolicy, MaxAckPending: 1, AckWait: 30 * time.Second,
	})
	if err != nil {
		return log.Wrapf(err, "cannot make the consumer of projector %s", pr.ID)
	}
	since := time.Now()
	cc, err := cons.Consume(func(msg jetstream.Msg) {
		start := time.Now()
		_, step := followed(p.ctx, msg, since, metrics.KindFold, pr.ID)
		p.fold(pr, kv, msg)
		step.End("ok")
		measureFold(pr.ID, msg, start, since)
	})
	if err != nil {
		return log.Wrapf(err, "cannot start projector %s", pr.ID)
	}
	p.running[key] = cc
	return nil
}

// Follow runs fn on each event of the tenant's area whose subject matches
// one of subjects, in order, as the durable consumer fol_<name>, which
// about describes in a sentence for whoever watches it (forge 72b-1): work an
// event causes outside the projections, such as copying it into SQLite.
// fn must be idempotent; an error retries the event a second later. Like
// a projector, a follower starts the first time it is asked for in a
// tenant, and catches up from where it stopped.
func (p *Projections) Follow(ctx context.Context, tenant uint64, area live.Area, name, about string, subjects []string, fn func(live.Event) error) error {
	return p.follow(ctx, tenant, area, name, about, subjects, jetstream.DeliverAllPolicy, fn)
}

// FollowNew is Follow for a follower that only needs the events committed
// after it is first made, such as the jobs' outbox follower (forge 07a),
// which is made before the first commit that needs it: made, it starts at
// the stream's end rather than reading the whole history; afterwards it
// catches up from where it stopped like any follower.
func (p *Projections) FollowNew(ctx context.Context, tenant uint64, area live.Area, name, about string, subjects []string, fn func(live.Event) error) error {
	return p.follow(ctx, tenant, area, name, about, subjects, jetstream.DeliverNewPolicy, fn)
}

// Following reports whether a follower is made in the tenant's area
// stream, by any process: whether this process should follow it too.
func (p *Projections) Following(ctx context.Context, tenant uint64, area live.Area, name string) bool {
	stream, err := p.Stream(ctx, tenant, area)
	if err != nil {
		return false
	}
	_, err = stream.Consumer(ctx, FollowerName(name))
	return err == nil
}

// FollowerName is a follower's durable consumer.
func FollowerName(name string) string { return "fol_" + strings.ReplaceAll(name, ".", "_") }

func (p *Projections) follow(ctx context.Context, tenant uint64, area live.Area, name, about string, subjects []string, deliver jetstream.DeliverPolicy, fn func(live.Event) error) error {
	key := fmt.Sprintf("%d/follow/%s", tenant, name)
	p.mu.Lock()
	started := p.running[key] != nil
	p.mu.Unlock()
	if started {
		return nil
	}
	if resuming(ctx) {
		if ran, err := p.hasConsumer(ctx, tenant, area, FollowerName(name)); err != nil || !ran {
			return log.Wrapf(err, "cannot look for follower %s", name)
		}
	}
	stream, err := p.Stream(ctx, tenant, area)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running[key] != nil || p.stopping {
		return nil
	}
	cfg := jetstream.ConsumerConfig{
		Durable: FollowerName(name), Description: about, FilterSubjects: subjects,
		AckPolicy: jetstream.AckExplicitPolicy, DeliverPolicy: deliver, MaxAckPending: 1, AckWait: 30 * time.Second,
	}
	var cons jetstream.Consumer
	if deliver != jetstream.DeliverAllPolicy {
		// Made once; a deliver policy cannot change, so a made one is kept
		if cons, err = stream.Consumer(ctx, cfg.Durable); err != nil {
			cons, err = stream.CreateConsumer(ctx, cfg)
			if errors.Is(err, jetstream.ErrConsumerExists) {
				cons, err = stream.Consumer(ctx, cfg.Durable)
			}
		} else if old := cons.CachedInfo().Config; old.Description != about {
			old.Description = about
			if c, err := stream.UpdateConsumer(ctx, old); err == nil {
				cons = c
			}
		}
	} else {
		cons, err = stream.CreateOrUpdateConsumer(ctx, cfg)
	}
	if err != nil {
		return log.Wrapf(err, "cannot make the consumer of follower %s", name)
	}
	since := time.Now()
	cc, err := cons.Consume(func(msg jetstream.Msg) {
		meta, err := msg.Metadata()
		var e live.Event
		if err == nil {
			err = json.Unmarshal(msg.Data(), &e)
		}
		if err != nil {
			log.Error(p.ctx, err, "follower %s cannot read an event; skipped", name)
			_ = msg.Term()
			return
		}
		e.Stream, e.Seq = meta.Stream, meta.Sequence.Stream
		// Long work (rebuilding an index) is not redelivered while it runs
		done := make(chan struct{})
		go func() {
			t := time.NewTicker(10 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-done:
					return
				case <-t.C:
					_ = msg.InProgress()
				}
			}
		}()
		began := time.Now()
		ctx, step := followed(p.ctx, msg, since, metrics.KindFollower, followerLabel(name))
		if e.Trace = logging.TraceFrom(ctx); step != nil {
			e.Step = metrics.StepOf(ctx)
		}
		err = fn(e)
		close(done)
		step.End(measureFollow(name, tenant, began, err))
		if err != nil {
			log.With("subject", msg.Subject()).Error(p.ctx, err, "follower %s failed on event %d; retrying", name, e.Seq)
			_ = msg.NakWithDelay(time.Second)
			return
		}
		_ = msg.Ack()
	})
	if err != nil {
		return log.Wrapf(err, "cannot start follower %s", name)
	}
	p.running[key] = cc
	return nil
}

// History reads a target's events in order, from the first, passing each
// to fn until it returns false or the events committed so far are read:
// what a command reads when it needs an earlier state of its target (an
// app published at the rev its publisher saw).
func (p *Projections) History(ctx context.Context, tenant uint64, t live.Target, fn func(live.Event) bool) error {
	stream, err := p.Stream(ctx, tenant, t.Area)
	if err != nil {
		return err
	}
	last, err := stream.GetLastMsgForSubject(ctx, t.Subjects(tenant))
	if errors.Is(err, jetstream.ErrMsgNotFound) {
		return nil
	}
	if err != nil {
		return log.Wrapf(err, "cannot read the history of %s", t.Key())
	}
	// Message by message rather than with a consumer: histories are short,
	// and reading an application's parts would leave a consumer of each
	// behind for minutes, which NATS refuses past some thousands
	for seq := uint64(1); ; seq++ {
		msg, err := next(ctx, stream, seq, t.Subjects(tenant))
		if err != nil {
			return log.Wrapf(err, "cannot read the history of %s", t.Key())
		}
		seq = msg.Sequence
		var e live.Event
		if err := json.Unmarshal(msg.Data, &e); err != nil {
			return log.Wrapf(err, "cannot read an event of %s", t.Key())
		}
		e.Stream, e.Seq = live.StreamName(tenant, t.Area), seq
		if !fn(e) || seq >= last.Sequence {
			return nil
		}
	}
}

// next is the first message on a subject from a sequence on. One that is
// known to be there may be missing on a replica that is behind for a moment.
func next(ctx context.Context, stream jetstream.Stream, seq uint64, subject string) (*jetstream.RawStreamMsg, error) {
	for tries := 0; ; tries++ {
		msg, err := stream.GetMsg(ctx, seq, jetstream.WithGetMsgSubject(subject))
		if !errors.Is(err, jetstream.ErrMsgNotFound) || tries == 50 {
			return msg, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (p *Projections) fold(pr live.Projector, kv jetstream.KeyValue, msg jetstream.Msg) {
	ctx := p.ctx
	meta, err := msg.Metadata()
	if err != nil {
		log.Error(ctx, err, "projector %s: no metadata", pr.ID)
		_ = msg.Term()
		return
	}
	var e live.Event
	if err := json.Unmarshal(msg.Data(), &e); err != nil {
		log.Error(ctx, err, "projector %s: cannot read event %d", pr.ID, meta.Sequence.Stream)
		_ = msg.Term()
		return
	}
	e.Stream, e.Seq = meta.Stream, meta.Sequence.Stream
	events := []live.Event{e}
	if e.Batch != nil && e.Batch.Index < e.Batch.Count && p.folded(ctx, pr, kv, e) {
		// A later event of a batch its first event already folded: the
		// batch was written whole, so there is nothing to read again (reading
		// the rest of the batch for each of its events is quadratic: a
		// 500-row record.upsert took minutes, forge 40d)
		_ = msg.Ack()
		return
	}
	if e.Batch != nil && e.Batch.Index < e.Batch.Count {
		// The rest of the batch is folded now and written with this event,
		// so no read of the projection sees half a batch. Its later events
		// are then skipped as already folded.
		if events, err = p.batchFrom(ctx, pr, e); err != nil {
			log.Error(ctx, err, "projector %s: cannot read the batch of event %d", pr.ID, e.Seq)
			_ = msg.NakWithDelay(time.Second)
			return
		}
	}
	// Each key's old value and revision, and its new value, in the order
	// the events first touched them
	type change struct {
		key      string
		old, new live.Projected
		rev      uint64
	}
	var changes []*change
	byKey := map[string]*change{}
	for _, e := range events {
		if e.Type == live.EventBranched && !pr.Branchable {
			continue // a branch's copy is a branchable projection's alone (forge 19a)
		}
		key := e.Target.Key()
		if pr.KeyOf != nil {
			if key = pr.KeyOf(e); key == "" {
				continue
			}
		}
		c := byKey[key]
		if c == nil {
			old, rev, err := getRev(ctx, kv, key)
			if err != nil {
				log.Error(ctx, err, "projector %s: cannot read %s", pr.ID, key)
				_ = msg.NakWithDelay(time.Second)
				return
			}
			if old.Seq >= e.Seq { // already folded: projectors are idempotent
				continue
			}
			c = &change{key: key, old: old, new: old, rev: rev}
			byKey[key] = c
			changes = append(changes, c)
		}
		value, skip, err := pr.Apply(live.Fold{Key: key, State: c.new.Value, Event: e})
		if skip {
			continue
		}
		if err != nil {
			log.With("subject", msg.Subject()).Error(ctx, err, "projector %s cannot fold event %d; skipped", pr.ID, e.Seq)
			_ = msg.Term()
			return
		}
		// A deleted key keeps its sequence, so a redelivered event is not
		// folded again
		format := pr.Format
		if c.new.Value != nil {
			format = min(format, c.new.Format) // what an older release folded first
		}
		c.new = live.Projected{Stream: e.Stream, Seq: e.Seq, Value: value, Format: format}
	}
	writes := make([]kvWrite, len(changes))
	for i, c := range changes {
		if pr.Keep != nil {
			kept, err := pr.Keep(live.Keep{Ctx: ctx, Tenant: e.TenantID, Key: c.key, Value: c.new.Value, Kept: c.old.Kept})
			if err != nil {
				log.With("subject", msg.Subject()).Error(ctx, err, "projector %s cannot keep the keys of %s; retrying", pr.ID, c.key)
				_ = msg.NakWithDelay(time.Second)
				return
			}
			c.new.Kept = kept
		}
		raw, _ := json.Marshal(c.new)
		writes[i] = kvWrite{key: c.key, raw: raw, rev: c.rev}
	}
	// The writes expect the revisions read, so a value changed meanwhile
	// (by Rekeep) is folded again from the new one.
	switch {
	case len(writes) == 1:
		err = write(ctx, kv, writes[0].key, writes[0].raw, writes[0].rev)
	case len(writes) > 1:
		var js jetstream.JetStream
		if js, err = p.JetStreamFor(ctx, e.TenantID); err == nil {
			if err = writeBatch(ctx, js.Conn(), kv.Bucket(), writes); errors.Is(err, jetstream.ErrKeyExists) && overPurged(ctx, js, kv.Bucket(), writes) {
				err = writeBatch(ctx, js.Conn(), kv.Bucket(), writes)
			}
		}
	}
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyExists) {
			_ = msg.Nak()
			return
		}
		log.Error(ctx, err, "projector %s: cannot write %d values", pr.ID, len(writes))
		_ = msg.NakWithDelay(time.Second)
		return
	}
	_ = msg.Ack()
}

// folded tells whether e's own key already holds e or a later event, as it
// does once the batch e belongs to was folded from an earlier event.
func (p *Projections) folded(ctx context.Context, pr live.Projector, kv jetstream.KeyValue, e live.Event) bool {
	if e.Type == live.EventBranched && !pr.Branchable {
		return false
	}
	if len(pr.Types) > 0 && !slices.Contains(pr.Types, e.Target.Type) {
		return false
	}
	key := e.Target.Key()
	if pr.KeyOf != nil {
		if key = pr.KeyOf(e); key == "" {
			return false
		}
	}
	old, _, err := getRev(ctx, kv, key)
	return err == nil && old.Seq >= e.Seq
}

// batchFrom is e and the events after it in its batch that the projector
// folds, read from the stream: a batch is stored in one run.
func (p *Projections) batchFrom(ctx context.Context, pr live.Projector, e live.Event) ([]live.Event, error) {
	stream, err := p.Stream(ctx, e.TenantID, pr.Area)
	if err != nil {
		return nil, err
	}
	_, last := e.Batch.Range(e.Seq)
	events := []live.Event{e}
	for seq := e.Seq + 1; seq <= last; seq++ {
		m, err := stream.GetMsg(ctx, seq)
		if errors.Is(err, jetstream.ErrMsgNotFound) {
			continue // erased for good (EraseDeleted, forge 83b-1)
		}
		if err != nil {
			return nil, log.Wrap(err)
		}
		_, t, _, ok := live.TargetOf(m.Subject)
		if !ok || (len(pr.Types) > 0 && !slices.Contains(pr.Types, t.Type)) {
			continue
		}
		var next live.Event
		if err := json.Unmarshal(m.Data, &next); err != nil {
			return nil, log.Wrapf(err, "cannot read event %d", seq)
		}
		next.Stream, next.Seq = e.Stream, seq
		events = append(events, next)
	}
	return events, nil
}

// write puts a value that was at revision rev (0: there was none).
func write(ctx context.Context, kv jetstream.KeyValue, key string, raw []byte, rev uint64) error {
	var err error
	if rev == 0 {
		_, err = kv.Create(ctx, key, raw)
	} else {
		_, err = kv.Update(ctx, key, raw, rev)
	}
	return err
}

func get(ctx context.Context, kv jetstream.KeyValue, key string) (live.Projected, bool, error) {
	v, _, err := getRev(ctx, kv, key)
	return v, err == nil && v.Value != nil, err
}

// getRev is a key's value and its revision, 0 when it has none.
func getRev(ctx context.Context, kv jetstream.KeyValue, key string) (live.Projected, uint64, error) {
	entry, err := kv.Get(ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return live.Projected{}, 0, nil
	}
	if err != nil {
		return live.Projected{}, 0, err
	}
	v, err := decode(entry)
	return v, entry.Revision(), err
}

// Rekeep runs fn as a projector's Keep again for one key, outside a fold,
// when what a value keeps has changed (an index was added): fn gets the
// value and the keys kept for it, and returns the keys to keep instead.
// They are stored unless the value changed meanwhile, when fn runs again.
// A key without a value is left alone.
func (p *Projections) Rekeep(ctx context.Context, tenant uint64, projector, key string, fn func(value json.RawMessage, kept []string) ([]string, error)) error {
	kv, err := p.Bucket(ctx, tenant, projector)
	if err != nil {
		return err
	}
	for {
		v, rev, err := getRev(ctx, kv, key)
		if err != nil {
			return log.Wrap(err)
		}
		if v.Value == nil {
			return nil
		}
		kept, err := fn(v.Value, v.Kept)
		if err != nil {
			return err
		}
		v.Kept = kept
		raw, _ := json.Marshal(v)
		err = write(ctx, kv, key, raw, rev)
		if !errors.Is(err, jetstream.ErrKeyExists) {
			return err
		}
	}
}

// Side is a bucket kept beside the projections, PRJ_<tenant>_<name> (dots
// as '_'), made on first use: where a projector's Keep keeps its keys.
func (p *Projections) Side(ctx context.Context, tenant uint64, name string) (jetstream.KeyValue, error) {
	bucket := live.Bucket(tenant, name)
	p.mu.Lock()
	kv := p.buckets[bucket]
	p.mu.Unlock()
	if kv != nil {
		return kv, nil
	}
	js, err := p.JetStreamFor(ctx, tenant)
	if err != nil {
		return nil, err
	}
	kv, err = js.CreateOrUpdateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucket, Description: "Kept beside a projection: " + name, History: 1, Storage: jetstream.FileStorage}))
	if err != nil {
		return nil, log.Wrapf(err, "cannot make the bucket %s", bucket)
	}
	p.mu.Lock()
	p.buckets[bucket] = kv
	p.mu.Unlock()
	return kv, nil
}

// Settle waits until the projector has folded every event its stream
// held when Settle was called, or ctx ends.
func (p *Projections) Settle(ctx context.Context, tenant uint64, projector string) error {
	pr, err := p.resolve(ctx, tenant, projector)
	if err != nil {
		return err
	}
	if _, err := p.Bucket(ctx, tenant, projector); err != nil {
		return err
	}
	stream, err := p.Stream(ctx, tenant, pr.Area)
	if err != nil {
		return err
	}
	info, err := stream.Info(ctx)
	if err != nil {
		return log.Wrap(err)
	}
	last := info.State.LastSeq
	cons, err := stream.Consumer(ctx, consumerName(pr.ID))
	if err != nil {
		return log.Wrap(err)
	}
	idle := false
	for {
		ci, err := cons.Info(ctx)
		if err != nil {
			return log.Wrap(err)
		}
		if ci.AckFloor.Stream >= last {
			p.foldedTo(tenant, pr.ID, last)
			return nil
		}
		// Nothing pending below the last event: the rest is not this
		// projector's. A consumer counts an event as pending a moment after
		// the stream holds it, so it must say so twice.
		wait := 20 * time.Millisecond
		if now := ci.NumPending == 0 && ci.NumAckPending == 0; now && idle {
			p.foldedTo(tenant, pr.ID, last)
			return nil
		} else if idle = now; now {
			wait = 5 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// hasFolded asks once, without waiting, whether a projector has folded its
// stream up to seq. As in Settle, one with nothing pending must say so
// twice: idle is what the last asking said.
func (p *Projections) hasFolded(ctx context.Context, tenant uint64, projector string, seq uint64, idle bool) (there, nowIdle bool) {
	pr, err := p.resolve(ctx, tenant, projector)
	if err != nil {
		return false, false
	}
	stream, err := p.Stream(ctx, tenant, pr.Area)
	if err != nil {
		return false, false
	}
	cons, err := stream.Consumer(ctx, consumerName(pr.ID))
	if err != nil {
		return false, false
	}
	ci := cons.CachedInfo() // read a moment ago, by asking for the consumer
	nowIdle = ci.NumPending == 0 && ci.NumAckPending == 0
	if ci.AckFloor.Stream < seq && !(nowIdle && idle) {
		return false, nowIdle
	}
	p.foldedTo(tenant, pr.ID, seq)
	return true, nowIdle
}

// foldedTo notes that a projector has folded its stream up to seq, and
// gives the furthest noted.
func (p *Projections) foldedTo(tenant uint64, projector string, seq uint64) uint64 {
	v, _ := p.upTo.LoadOrStore(strconv.FormatUint(tenant, 10)+"/"+projector, new(atomic.Uint64))
	at := v.(*atomic.Uint64)
	for {
		was := at.Load()
		if was >= seq {
			return was
		}
		if at.CompareAndSwap(was, seq) {
			return seq
		}
	}
}

// Resume starts a projector that has run in the tenant before, in this
// process or an earlier one, so it goes on folding without waiting to be
// read; it reports whether there was one. One that never ran is left for
// its first read. For a projection that nothing reads as its events come,
// such as the operation log (forge 099-060).
func (p *Projections) Resume(ctx context.Context, tenant uint64, projector string) (bool, error) {
	pr, err := p.resolve(ctx, tenant, projector)
	if err != nil {
		return false, err
	}
	ran, err := p.hasConsumer(ctx, tenant, pr.Area, consumerName(pr.ID))
	if err != nil {
		return false, log.Wrapf(err, "cannot look for projector %s", pr.ID)
	}
	if !ran {
		return false, nil
	}
	_, err = p.Bucket(ctx, tenant, projector)
	return err == nil, err
}

// Followed waits until a follower has taken every event of its own up to
// seq (forge 77g-6: what it writes elsewhere can be read then).
func (p *Projections) Followed(ctx context.Context, tenant uint64, area live.Area, name string, seq uint64) error {
	stream, err := p.Stream(ctx, tenant, area)
	if err != nil {
		return err
	}
	cons, err := stream.Consumer(ctx, FollowerName(name))
	if err != nil {
		return log.Wrap(err)
	}
	for wait := 5 * time.Millisecond; ; wait = min(wait*2, 100*time.Millisecond) {
		ci, err := cons.Info(ctx)
		if err != nil {
			return log.Wrap(err)
		}
		if ci.AckFloor.Stream >= seq {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// SettleOnce waits, the first time this process reads a projector's
// generation for a tenant, until it has folded what its stream held then,
// at most wait; later calls return at once. A projector no one had read
// yet starts folding on its first read, so that read would otherwise see
// a part of its stream (a channel's message count short by the messages
// not yet folded, forge 26d-4). Failing to settle is not an error: the
// read goes ahead, and a query still runs again as the value changes.
func (p *Projections) SettleOnce(ctx context.Context, tenant uint64, projector string, wait time.Duration) {
	pr, err := p.resolve(ctx, tenant, projector)
	if err != nil {
		return
	}
	key := strconv.FormatUint(tenant, 10) + "/" + pr.ID
	if _, done := p.settled.Load(key); done {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	if p.Settle(ctx, tenant, projector) == nil {
		p.settled.Store(key, true)
	}
}

// Folded is how far the projector has folded its stream: every event at
// or below it is in the projection. A read that starts after it reflects
// at least that position.
func (p *Projections) Folded(ctx context.Context, tenant uint64, projector string) (live.Position, error) {
	pr, err := p.resolve(ctx, tenant, projector)
	if err != nil {
		return nil, err
	}
	if _, err := p.Bucket(ctx, tenant, projector); err != nil {
		return nil, err
	}
	stream, err := p.Stream(ctx, tenant, pr.Area)
	if err != nil {
		return nil, err
	}
	cons, err := stream.Consumer(ctx, consumerName(pr.ID))
	if err != nil {
		return nil, log.Wrap(err)
	}
	ci, err := cons.Info(ctx)
	if err != nil {
		return nil, log.Wrap(err)
	}
	return live.Position{live.StreamName(tenant, pr.Area): ci.AckFloor.Stream}, nil
}

// Last is the sequence of the last event an area's stream holds in a
// tenant: what a reading begun now, once settled, has seen.
func (p *Projections) Last(ctx context.Context, tenant uint64, area live.Area) (uint64, error) {
	stream, err := p.Stream(ctx, tenant, area)
	if err != nil {
		return 0, err
	}
	info, err := stream.Info(ctx)
	if err != nil {
		return 0, log.Wrap(err)
	}
	return info.State.LastSeq, nil
}

// Context ends when the projections close: the lifetime of work that
// follows them, such as an index held in memory.
func (p *Projections) Context() context.Context { return p.ctx }

func decode(entry jetstream.KeyValueEntry) (live.Projected, error) {
	var v live.Projected
	if entry.Operation() != jetstream.KeyValuePut {
		return v, nil
	}
	err := json.Unmarshal(entry.Value(), &v)
	if string(v.Value) == "null" {
		v.Value = nil
	}
	return v, err
}

// Get reads one projected value; ok is false when the key has none. Its
// Stream is named either way.
func (p *Projections) Get(ctx context.Context, tenant uint64, projector, key string) (live.Projected, bool, error) {
	v, ok, err := p.get(ctx, tenant, projector, key)
	if err != nil {
		return v, ok, err
	}
	// What this process committed a moment ago may not be folded yet
	if pr, err := p.resolve(ctx, tenant, projector); err == nil && pr.KeyOf == nil {
		if _, last := p.recent.last(pr, tenant, key); v.Seq < last.seq {
			if v, err = p.WaitFor(ctx, tenant, projector, key, last.seq, time.Until(last.at.Add(recentFor))); err != nil {
				return v, false, err
			}
			return v, v.Value != nil, nil
		}
	}
	return v, ok, nil
}

// get is Get of what is folded now.
func (p *Projections) get(ctx context.Context, tenant uint64, projector, key string) (live.Projected, bool, error) {
	kv, err := p.Bucket(ctx, tenant, projector)
	if err != nil {
		return live.Projected{}, false, err
	}
	v, _, ok, err := p.values.get(ctx, kv, key)
	if err != nil {
		return v, false, log.Wrap(err)
	}
	if v.Stream == "" {
		if pr, err := p.resolve(ctx, tenant, projector); err == nil {
			v.Stream = live.StreamName(tenant, pr.Area)
		}
	}
	return v, ok, nil
}

// erasedAfter is how long WaitFor waits for a target that is not there
// before it asks whether it was erased.
const erasedAfter = 100 * time.Millisecond

// WaitFor waits until the projected value reflects seq, or timeout, and
// returns it as it is then.
func (p *Projections) WaitFor(ctx context.Context, tenant uint64, projector, key string, seq uint64, timeout time.Duration) (live.Projected, error) {
	folded := uint64(0) // read before the value: what the projection held then
	if pr, err := p.resolve(ctx, tenant, projector); err == nil {
		folded = p.foldedTo(tenant, pr.ID, 0)
	}
	v, _, err := p.get(ctx, tenant, projector, key)
	if err != nil || v.Seq >= seq || v.Seq == 0 && folded >= seq {
		return v, err // the last: erased since (EraseDeleted), with nothing to wait for
	}
	kv, _ := p.Bucket(ctx, tenant, projector)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	l, err := p.listen(kv, key)
	if err != nil {
		return v, err
	}
	defer l.leave()
	// The value may have changed before the listening began
	if v, _, err = p.get(ctx, tenant, projector, key); err != nil || v.Seq >= seq {
		return v, err
	}
	waiting := time.Now()
	defer func() { metrics.Note(ctx, metrics.KindWait, "projection "+projector, waiting, "ok") }()
	pause, idle := erasedAfter, false
	for {
		until, stop := ctx, func() {}
		if v.Seq == 0 {
			until, stop = context.WithTimeout(ctx, pause)
		}
		c, ok := l.next(until)
		stop()
		if !ok && until != ctx && ctx.Err() == nil && !l.over() {
			// A target erased since (EraseDeleted) never reaches seq: with
			// nothing there although its events were folded, there is
			// nothing to wait for. It only asks how far the folding is, and
			// never waits for it here: what is behind seq in the stream is
			// not this read's to wait for (Settle would, forge 099-107)
			var there bool
			if there, idle = p.hasFolded(ctx, tenant, projector, seq, idle); there {
				if now, _, err := p.get(ctx, tenant, projector, key); err != nil || now.Seq == 0 || now.Seq >= seq {
					return now, err
				}
			}
			pause = min(2*pause, time.Second)
			continue
		}
		if !ok {
			return v, nil
		}
		if c.value.Seq < v.Seq {
			continue
		}
		c.value.Stream = v.Stream
		if v = c.value; v.Seq >= seq {
			return v, nil
		}
	}
}

// Watch sends the keys matching pattern as they are, nil once, then each
// change, until ctx ends (live.Store).
//
// A branchable projection's drafts on branches (forge 19a) are left out
// unless the pattern names one: a listing is main's. WatchDrafts sends
// them too.
func (p *Projections) Watch(ctx context.Context, tenant uint64, projector, pattern string) (<-chan *live.Entry, error) {
	return p.watch(ctx, tenant, projector, pattern, false, p.hidesBranches(projector, pattern))
}

// WatchDrafts is Watch with every branch's drafts.
func (p *Projections) WatchDrafts(ctx context.Context, tenant uint64, projector, pattern string) (<-chan *live.Entry, error) {
	return p.watch(ctx, tenant, projector, pattern, false, false)
}

// hidesBranches reports whether a watch leaves branch drafts out.
func (p *Projections) hidesBranches(projector, pattern string) bool {
	pr, ok := p.Projector(projector)
	if !ok || !pr.Branchable {
		return false
	}
	_, id, _ := strings.Cut(pattern, ".")
	return !live.IsBranchID(id)
}

// Updates sends each change to the keys matching pattern from now on, but
// not the keys as they are, until ctx ends: for a query that reads its
// snapshot another way, such as from an index.
func (p *Projections) Updates(ctx context.Context, tenant uint64, projector, pattern string) (<-chan *live.Entry, error) {
	return p.watch(ctx, tenant, projector, pattern, true, p.hidesBranches(projector, pattern))
}
