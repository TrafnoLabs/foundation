package project

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/live"
)

// recentFor is how long a commit of this process is remembered for those
// who read next, and so the longest such a read waits for it.
const recentFor = 2 * time.Second

// recent are the last commits of this process by tenant, area and target:
// one that sends a command and then reads sees what it changed,
// though the projection folds it a moment later. A read is quicker than a
// fold since projections are followed once for everyone (forge 72f-2).
type recent struct {
	mu    sync.Mutex
	by    map[recentOf]map[string]commit
	swept time.Time
}

type recentOf struct {
	tenant uint64
	area   live.Area
}

type commit struct {
	typ string
	seq uint64
	at  time.Time
}

// Committed remembers that this process committed event seq on a target.
func (p *Projections) Committed(tenant uint64, t live.Target, seq uint64) {
	now, r := time.Now(), &p.recent
	r.mu.Lock()
	defer r.mu.Unlock()
	if now.Sub(r.swept) > recentFor {
		for of, commits := range r.by {
			for key, c := range commits {
				if now.Sub(c.at) > recentFor {
					delete(commits, key)
				}
			}
			if len(commits) == 0 {
				delete(r.by, of)
			}
		}
		r.swept = now
	}
	of := recentOf{tenant, t.Area}
	if r.by == nil {
		r.by = map[recentOf]map[string]commit{}
	}
	if r.by[of] == nil {
		r.by[of] = map[string]commit{}
	}
	r.by[of][t.Key()] = commit{typ: t.Type, seq: seq, at: now}
}

// last is the latest recent commit on a target whose key matches pattern.
func (r *recent) last(pr live.Projector, tenant uint64, pattern string) (key string, last commit) {
	now := time.Now()
	folds := func(c commit) bool {
		return now.Sub(c.at) <= recentFor && (len(pr.Types) == 0 || slices.Contains(pr.Types, c.typ))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	commits := r.by[recentOf{tenant, pr.Area}]
	if !strings.ContainsAny(pattern, "*>") {
		if c, ok := commits[pattern]; ok && folds(c) {
			return pattern, c
		}
		return "", commit{}
	}
	tokens := strings.Split(pattern, ".")
	for k, c := range commits {
		if c.seq > last.seq && folds(c) && matches(tokens, strings.Split(k, ".")) {
			key, last = k, c
		}
	}
	return key, last
}

// catchUp waits until the projection holds this process's recent commits
// on the keys matching pattern, as long as they are recent. A projector
// folds its events in order, so the latest of them is the one to wait for.
// l listens to those keys already. One that keys by something other than
// the target is not waited for.
func (p *Projections) catchUp(ctx context.Context, l *listener, kv jetstream.KeyValue, tenant uint64, projector, pattern string) {
	pr, err := p.resolve(ctx, tenant, projector)
	if err != nil || pr.KeyOf != nil {
		return
	}
	key, last := p.recent.last(pr, tenant, pattern)
	if key == "" {
		return
	}
	folded := p.foldedTo(tenant, pr.ID, 0) // before the read, as WaitFor
	if v, _, _, err := p.values.get(ctx, kv, key); err != nil || v.Seq >= last.seq || v.Seq == 0 && folded >= last.seq {
		return
	}
	ctx, cancel := context.WithDeadline(ctx, last.at.Add(recentFor))
	defer cancel()
	l.reached(ctx, key, last.seq)
}

// reached waits until a change of key at seq or later was heard, taking
// nothing from the queue.
func (l *listener) reached(ctx context.Context, key string, seq uint64) {
	for {
		l.mu.Lock()
		el := l.by[key]
		done := l.ended || el != nil && el.Value.(change).value.Seq >= seq
		l.mu.Unlock()
		if done {
			l.stir() // what is queued is still to be taken
			return
		}
		select {
		case <-ctx.Done():
			l.stir()
			return
		case <-l.wake:
		}
	}
}

// CatchUp waits until the projection holds this process's latest recent
// commit on the keys matching pattern, and gives its value; ok is false
// without one. It is for those who keep what they hear of a projection in
// memory, such as an index: they wait until they heard this too.
func (p *Projections) CatchUp(ctx context.Context, tenant uint64, projector, pattern string) (v live.Projected, ok bool) {
	pr, err := p.resolve(ctx, tenant, projector)
	if err != nil || pr.KeyOf != nil {
		return v, false
	}
	key, last := p.recent.last(pr, tenant, pattern)
	if key == "" {
		return v, false
	}
	v, err = p.WaitFor(ctx, tenant, projector, key, last.seq, time.Until(last.at.Add(recentFor)))
	return v, err == nil
}
