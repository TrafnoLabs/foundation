package reading

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sync"
	"time"
)

// maxTries is how often in a row a file is tried again, over about an hour.
const maxTries = 6

// queue holds the files waiting to be read. A file is in it once, and never
// read by two at a time: one written while it is read waits for that to end.
type queue struct {
	mu      sync.Mutex
	order   []string
	running map[string]bool
	tries   map[string]int
	wake    chan struct{}
}

func newQueue() *queue {
	return &queue{running: map[string]bool{}, tries: map[string]int{}, wake: make(chan struct{}, workers)}
}

func (q *queue) push(file string) {
	q.mu.Lock()
	if !slices.Contains(q.order, file) {
		q.order = append(q.order, file)
		waiting.Add(1)
	}
	q.mu.Unlock()
	q.nudge()
}

func (q *queue) nudge() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *queue) pop() (string, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, file := range q.order {
		if !q.running[file] {
			q.order = slices.Delete(q.order, i, i+1)
			q.running[file] = true
			waiting.Add(-1)
			return file, true
		}
	}
	return "", false
}

// retry puts file back after a while, twice as long each time; false once it
// was tried often enough.
func (q *queue) retry(file string, after time.Duration) bool {
	q.mu.Lock()
	n := q.tries[file]
	if n == maxTries {
		delete(q.tries, file)
	} else {
		q.tries[file] = n + 1
	}
	q.mu.Unlock()
	if n == maxTries {
		return false
	}
	time.AfterFunc(after<<n, func() { q.push(file) })
	return true
}

// settled forgets file's failures.
func (q *queue) settled(file string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.tries, file)
}

// run calls fn for the files as they come until ctx ends.
func (q *queue) run(ctx context.Context, fn func(file string)) {
	for ctx.Err() == nil {
		file, ok := q.pop()
		if !ok {
			select {
			case <-ctx.Done():
			case <-q.wake:
			}
			continue
		}
		func() {
			defer func() {
				q.mu.Lock()
				delete(q.running, file)
				q.mu.Unlock()
				q.nudge() // it may have been written meanwhile
			}()
			fn(file)
		}()
	}
}

func hash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}
