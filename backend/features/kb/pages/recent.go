package pages

import (
	"sync"
	"time"
)

const (
	keepOpen    = 4 // files, which take some megabytes each
	keepOpenFor = 5 * time.Minute
)

// recent are the last few files that were opened.
type recent[T any] struct {
	mu   sync.Mutex
	held []held[T] // the latest last
}

type held[T any] struct {
	key  string // of the file as it was read
	file *T
	used time.Time
}

func (r *recent[T]) get(key string) *T {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drop()
	for i, h := range r.held {
		if h.key == key {
			h.used = time.Now()
			r.held = append(append(r.held[:i:i], r.held[i+1:]...), h)
			return h.file
		}
	}
	return nil
}

func (r *recent[T]) put(key string, file *T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.held = append(r.held, held[T]{key, file, time.Now()})
	r.drop()
	time.AfterFunc(keepOpenFor+time.Second, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.drop()
	})
}

// drop lets go of what was not looked at for a while.
func (r *recent[T]) drop() {
	for len(r.held) > 0 && (len(r.held) > keepOpen || time.Since(r.held[0].used) > keepOpenFor) {
		r.held[0] = held[T]{}
		r.held = r.held[1:]
	}
}
