package project

import (
	"container/list"
	"context"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/live"
)

// Every open page follows dozens of queries, and each followed changes with
// a NATS consumer of its own: at seventy people the server refused more, and
// pages stopped opening (forge 72f-2). So a process follows each projection
// once, and passes its changes on to whoever listens here.

// linger is how long a projection nobody listens to is still followed: a
// command waits for its own change a moment, again and again.
const linger = time.Minute

// shared are the projections followed for listeners, by bucket.
type shared struct {
	mu sync.Mutex
	by map[string]*follower
}

// follower follows one bucket for its listeners.
type follower struct {
	mu        sync.Mutex
	watch     jetstream.KeyWatcher
	listeners map[*listener]struct{}
	ended     bool
}

// listener gets the changes to the keys matching its pattern, in order.
// What it has not taken yet is kept once per key, the last: a slow one
// holds nobody up, and skips only what was replaced meanwhile, as a KV
// watch does.
type listener struct {
	of      *follower
	pattern []string

	mu    sync.Mutex
	queue list.List // of change
	by    map[string]*list.Element
	wake  chan struct{}
	ended bool
}

type change struct {
	key   string
	rev   uint64
	value live.Projected
}

// listen starts listening to the keys matching pattern: every change
// written after it returns is heard.
func (p *Projections) listen(kv jetstream.KeyValue, pattern string) (*listener, error) {
	l := &listener{pattern: strings.Split(pattern, "."), by: map[string]*list.Element{}, wake: make(chan struct{}, 1)}
	for {
		p.shared.mu.Lock()
		f := p.shared.by[kv.Bucket()]
		if f == nil {
			f = &follower{listeners: map[*listener]struct{}{}}
			if p.shared.by == nil {
				p.shared.by = map[string]*follower{}
			}
			p.shared.by[kv.Bucket()] = f
		}
		p.shared.mu.Unlock()

		f.mu.Lock()
		if f.ended {
			f.mu.Unlock()
			p.forget(kv.Bucket(), f)
			continue
		}
		if f.watch == nil {
			w, err := kv.WatchAll(p.ctx, jetstream.UpdatesOnly())
			if err != nil {
				f.ended = true
				f.mu.Unlock()
				p.forget(kv.Bucket(), f)
				return nil, log.Wrap(err)
			}
			f.watch = w
			go p.pass(kv.Bucket(), f)
		}
		l.of = f
		f.listeners[l] = struct{}{}
		f.mu.Unlock()
		return l, nil
	}
}

func (p *Projections) forget(bucket string, f *follower) {
	p.shared.mu.Lock()
	defer p.shared.mu.Unlock()
	if p.shared.by[bucket] == f {
		delete(p.shared.by, bucket)
	}
}

// pass gives a bucket's changes to its follower's listeners until the
// projections close or nobody has listened for a while.
func (p *Projections) pass(bucket string, f *follower) {
	defer p.forget(bucket, f)
	defer f.end()
	alone := time.NewTicker(linger)
	defer alone.Stop()
	quiet := false // nobody listened a tick ago either
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-alone.C:
			f.mu.Lock()
			none := len(f.listeners) == 0
			f.ended = none && quiet
			quiet = none
			ended := f.ended
			f.mu.Unlock()
			if ended {
				return
			}
		case entry, ok := <-f.watch.Updates():
			if !ok {
				return
			}
			if entry != nil {
				f.change(entry)
			}
		}
	}
}

func (f *follower) change(entry jetstream.KeyValueEntry) {
	key := strings.Split(entry.Key(), ".")
	f.mu.Lock()
	defer f.mu.Unlock()
	var c *change // decoded once, and only when somebody listens
	for l := range f.listeners {
		if !matches(l.pattern, key) {
			continue
		}
		if c == nil {
			v, err := decode(entry)
			if err != nil {
				return
			}
			c = &change{key: entry.Key(), rev: entry.Revision(), value: v}
			if len(entry.Value()) >= largeValue {
				c.value = v.Memoized()
			}
		}
		l.hear(*c)
	}
}

// end tells the listeners there is no more to hear.
func (f *follower) end() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ended = true
	_ = f.watch.Stop()
	for l := range f.listeners {
		l.mu.Lock()
		l.ended = true
		l.mu.Unlock()
		l.stir()
	}
}

// matches tells whether a key's tokens match a KV key filter's: * is any
// one of them, > one or more at the end.
func matches(pattern, key []string) bool {
	for i, t := range pattern {
		switch {
		case t == ">":
			return len(key) > i
		case i >= len(key) || t != "*" && t != key[i]:
			return false
		}
	}
	return len(key) == len(pattern)
}

func (l *listener) hear(c change) {
	l.mu.Lock()
	if old := l.by[c.key]; old != nil {
		l.queue.Remove(old) // at the end, so positions only grow
	}
	l.by[c.key] = l.queue.PushBack(c)
	l.mu.Unlock()
	l.stir()
}

func (l *listener) stir() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// next is the next change, waiting for one; ok is false once ctx or the
// following ends.
func (l *listener) next(ctx context.Context) (c change, ok bool) {
	for {
		if ctx.Err() != nil {
			return change{}, false
		}
		l.mu.Lock()
		if el := l.queue.Front(); el != nil {
			c = l.queue.Remove(el).(change)
			delete(l.by, c.key)
			l.mu.Unlock()
			return c, true
		}
		ended := l.ended
		l.mu.Unlock()
		if ended {
			return change{}, false
		}
		select {
		case <-ctx.Done():
		case <-l.wake:
		}
	}
}

// over tells whether the following ended, so that nothing more is heard.
func (l *listener) over() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.ended
}

func (l *listener) leave() {
	l.of.mu.Lock()
	defer l.of.mu.Unlock()
	delete(l.of.listeners, l)
}

// watch sends the keys matching pattern as they are and nil once, unless
// only updates are asked for, then each change, until ctx ends.
func (p *Projections) watch(ctx context.Context, tenant uint64, projector, pattern string, updates, hideBranches bool) (<-chan *live.Entry, error) {
	kv, err := p.Bucket(ctx, tenant, projector)
	if err != nil {
		return nil, err
	}
	l, err := p.listen(kv, pattern)
	if err != nil {
		return nil, err
	}
	p.catchUp(ctx, l, kv, tenant, projector, pattern)
	// The keys as they are now: one is read, several come from a watch
	// that ends with the last of them
	var now []change
	var listing jetstream.KeyWatcher
	if !updates {
		if !strings.ContainsAny(pattern, "*>") {
			v, rev, ok, err := p.values.get(ctx, kv, pattern)
			if err != nil {
				l.leave()
				return nil, log.Wrap(err)
			}
			if ok {
				now = append(now, change{key: pattern, rev: rev, value: v})
			}
		}
		if now == nil { // also for a key deleted, which the watch tells
			if listing, err = kv.Watch(ctx, pattern); err != nil {
				l.leave()
				return nil, log.Wrap(err)
			}
		}
	}
	out := make(chan *live.Entry, 64)
	go func() {
		defer close(out)
		defer l.leave()
		send := func(e *live.Entry) bool {
			if e != nil && hideBranches {
				if _, id, _ := strings.Cut(e.Key, "."); live.IsBranchID(id) {
					return true
				}
			}
			select {
			case out <- e:
				return true
			case <-ctx.Done():
				return false
			}
		}
		// What was sent as it is now is heard again when it was written
		// after the listening began; last is the newest sent
		sent, last := map[string]uint64{}, uint64(0)
		first := func(c change) bool {
			sent[c.key], last = c.rev, max(last, c.rev)
			return send(&live.Entry{Key: c.key, Value: c.value, Deleted: c.value.Value == nil, Initial: true})
		}
		for _, c := range now {
			if !first(c) {
				return
			}
		}
		if listing != nil && !p.listed(ctx, listing, first) {
			return
		}
		if !updates && !send(nil) {
			return
		}
		for {
			c, ok := l.next(ctx)
			if !ok {
				return
			}
			if c.rev <= last && c.rev <= sent[c.key] {
				continue
			}
			if c.rev > last {
				sent = nil // changes come in order: nothing older follows
			}
			if !send(&live.Entry{Key: c.key, Value: c.value, Deleted: c.value.Value == nil}) {
				return
			}
		}
	}()
	return out, nil
}

// listed gives each key a watch starts with to fn, and stops the watch.
func (p *Projections) listed(ctx context.Context, w jetstream.KeyWatcher, fn func(change) bool) bool {
	defer func() { _ = w.Stop() }()
	for {
		select {
		case <-ctx.Done():
			return false
		case entry, ok := <-w.Updates():
			if !ok {
				return false
			}
			if entry == nil {
				return true
			}
			var err error
			v, ok := p.values.held(entry)
			if !ok {
				v, err = decode(entry)
			}
			if err == nil && !fn(change{key: entry.Key(), rev: entry.Revision(), value: v}) {
				return false
			}
		}
	}
}
