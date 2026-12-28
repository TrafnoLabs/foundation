package project

import (
	"container/list"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/live"
)

// Values this large are kept, up to this many bytes of them as stored; what
// they are decoded to takes a few times that.
const (
	largeValue = 2 << 10
	keepValues = 32 << 20
)

// values keeps the large projected values read last, decoded: an installed
// app is read by every command and query of it, and decoding hundreds of
// kilobytes each time was most of what a click cost (forge 72f-2). The
// store is asked each time and a kept value given only while it is still at
// the revision asked for, so no reader sees an older one.
type values struct {
	mu     sync.Mutex
	by     map[string]*list.Element
	recent list.List // of *kept, the last read first
	size   int
	closed bool
}

type kept struct {
	key     string
	rev     uint64
	created time.Time // a bucket made again counts from 1 again
	size    int
	value   live.Projected
}

// get reads a key's value and its revision; ok is false when it has none.
func (s *values) get(ctx context.Context, kv jetstream.KeyValue, key string) (v live.Projected, rev uint64, ok bool, err error) {
	entry, err := kv.Get(ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return v, 0, false, nil
	}
	if err != nil {
		return v, 0, false, err
	}
	size := len(entry.Value())
	if size < largeValue {
		v, err = decode(entry)
		return v, entry.Revision(), err == nil && v.Value != nil, err
	}
	at := entry.Bucket() + "/" + key
	if v, ok := s.held(entry); ok {
		return v, entry.Revision(), true, nil
	}
	if v, err = decode(entry); err != nil || v.Value == nil {
		return v, entry.Revision(), false, err
	}
	v = v.Memoized()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return v, entry.Revision(), true, nil
	}
	if el := s.by[at]; el != nil {
		s.drop(el)
	}
	if s.by == nil {
		s.by = map[string]*list.Element{}
	}
	s.by[at] = s.recent.PushFront(&kept{key: at, rev: entry.Revision(), created: entry.Created(), size: size, value: v})
	s.size += size
	for s.size > keepValues && s.recent.Len() > 1 {
		s.drop(s.recent.Back())
	}
	return v, entry.Revision(), true, nil
}

// held is the kept value of an entry somebody has in hand, while it is kept
// at the entry's own revision. Listing a bucket asks for it, and keeps
// nothing itself: a long list would push out what is read all the time.
func (s *values) held(entry jetstream.KeyValueEntry) (live.Projected, bool) {
	if len(entry.Value()) < largeValue {
		return live.Projected{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	el := s.by[entry.Bucket()+"/"+entry.Key()]
	if el == nil {
		return live.Projected{}, false
	}
	k := el.Value.(*kept)
	if k.rev != entry.Revision() || !k.created.Equal(entry.Created()) {
		return live.Projected{}, false
	}
	s.recent.MoveToFront(el)
	return k.value, true
}

func (s *values) drop(el *list.Element) {
	k := s.recent.Remove(el).(*kept)
	delete(s.by, k.key)
	s.size -= k.size
}

// close lets the kept values go: what still holds closed projections must
// not hold these too.
func (s *values) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.by, s.size, s.closed = nil, 0, true
	s.recent.Init()
}
