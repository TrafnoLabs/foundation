package impl

import (
	"context"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/metrics"
)

var waiting = metrics.Gauge("axiom_index_waiting", "Changed files waiting to be indexed for search.")

// maxTries is how often in a row a file is retried: over about an hour.
const maxTries = 6

// queue holds the files waiting to be indexed. touch debounces a file that is
// being edited; push queues it at once. Each file is pending at most once.
type queue struct {
	delay time.Duration
	again time.Duration // before the first retry; each later one waits twice as long

	mu      sync.Mutex
	timers  map[string]*time.Timer
	pending map[string]bool // file -> force
	tries   map[string]int  // file -> failures in a row
	order   []string
	wake    chan struct{}
}

func newQueue(delay time.Duration) *queue {
	return &queue{delay: delay, again: time.Minute, timers: map[string]*time.Timer{}, pending: map[string]bool{}, tries: map[string]int{}, wake: make(chan struct{}, 1)}
}

// touch queues file once it has been left alone for the queue's delay.
func (q *queue) touch(file string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.after(file, q.delay)
}

// retry queues file again after a failure that may pass, up to maxTries in
// a row; after that it waits for its next change or the next reindex.
func (q *queue) retry(file string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := q.tries[file]
	if n >= maxTries {
		delete(q.tries, file)
		return
	}
	q.tries[file] = n + 1
	q.after(file, q.again<<n)
}

// settled forgets file's failures.
func (q *queue) settled(file string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.tries, file)
}

// after queues file in d, replacing the wait it has; q.mu is held.
func (q *queue) after(file string, d time.Duration) {
	if t, ok := q.timers[file]; ok {
		t.Reset(d)
		return
	}
	q.timers[file] = time.AfterFunc(d, func() {
		q.mu.Lock()
		delete(q.timers, file)
		q.mu.Unlock()
		q.push(file, false)
	})
}

func (q *queue) push(file string, force bool) {
	q.mu.Lock()
	if f, ok := q.pending[file]; ok {
		q.pending[file] = f || force
	} else {
		q.pending[file] = force
		q.order = append(q.order, file)
		waiting.Add(1)
	}
	q.mu.Unlock()
	q.nudge()
}

// nudge has run look at the queue, and call idle when it is empty.
func (q *queue) nudge() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// len is how many files are queued.
func (q *queue) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.order)
}

func (q *queue) pop() (file string, force, ok bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.order) == 0 {
		return "", false, false
	}
	file = q.order[0]
	q.order = q.order[1:]
	force = q.pending[file]
	delete(q.pending, file)
	waiting.Add(-1)
	return file, force, true
}

// run calls fn for each queued file, one at a time, and idle each time none
// is left, until ctx ends.
func (q *queue) run(ctx context.Context, fn func(file string, force bool), idle func()) {
	for {
		for {
			file, force, ok := q.pop()
			if !ok {
				break
			}
			fn(file, force)
		}
		idle()
		select {
		case <-ctx.Done():
			return
		case <-q.wake:
		}
	}
}
