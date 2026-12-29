package mailstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// CopyTo makes the account's mailbox in another tenant what it is in from
// (forge 7t-1): the same folders and messages with their UIDs and
// UIDVALIDITY, so that whoever reads it sees one mailbox. It may run again,
// and then changes only what differs; what from no longer has goes. It
// gives how many entries it wrote.
func (s *Store) CopyTo(ctx context.Context, from, to uint64, account string) (int, error) {
	src, err := s.Account(ctx, from, account)
	if err != nil {
		return 0, err
	}
	dst, err := s.Account(ctx, to, account)
	if err != nil {
		return 0, err
	}
	want, err := src.entries(ctx)
	if err != nil {
		return 0, err
	}
	have, err := dst.entries(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for k, v := range want {
		if bytes.Equal(v, have[k]) {
			continue
		}
		if strings.HasPrefix(k, "a."+account+".m.") {
			var m Message
			if err := json.Unmarshal(v, &m); err != nil {
				return n, err
			}
			if err := copyBlob(ctx, src.b, dst.b, m.Blob); err != nil {
				return n, err
			}
		}
		if _, err := dst.b.kv.Put(ctx, k, v); err != nil {
			return n, err
		}
		n++
	}
	for k := range have {
		if _, ok := want[k]; !ok {
			if err := dst.b.kv.Purge(ctx, k); err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

// entries are the account's keys as they are kept.
func (a *Account) entries(ctx context.Context) (map[string][]byte, error) {
	out := map[string][]byte{}
	w, err := a.b.kv.Watch(ctx, "a."+a.id+".>", jetstream.IgnoreDeletes())
	if err != nil {
		return nil, err
	}
	defer func() { _ = w.Stop() }()
	for {
		select {
		case e, ok := <-w.Updates():
			if !ok {
				return nil, errors.New("mailstore: the watch ended")
			}
			if e == nil {
				return out, nil
			}
			out[e.Key()] = e.Value()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// copyBlob gives dst a raw message src holds.
func copyBlob(ctx context.Context, src, dst *buckets, blob string) error {
	if err := dst.keep(ctx, blob); err != nil {
		return err
	}
	if _, err := dst.obj.GetInfo(ctx, blob); err == nil {
		return nil
	} else if !errors.Is(err, jetstream.ErrObjectNotFound) {
		return err
	}
	r, err := natsd.GetObject(ctx, src.obj, blob)
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = dst.obj.Put(ctx, jetstream.ObjectMeta{Name: blob}, r)
	return err
}
