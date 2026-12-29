package project

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/live"
)

// refold folds again, from their events, the values that were not folded
// with the projector's Format from the first event on: those an older
// release wrote, or a release before the values gained something. It runs
// before the projector goes on. A value it cannot fold again stays as it is
// and is tried at the next start.
func (p *Projections) refold(ctx context.Context, tenant uint64, pr live.Projector, kv jetstream.KeyValue) {
	if pr.Format == 0 || pr.KeyOf != nil || pr.Keep != nil {
		return
	}
	lister, err := kv.ListKeys(ctx)
	if err != nil {
		log.Error(ctx, err, "projector %s: cannot list its values", pr.ID)
		return
	}
	var keys []string
	for key := range lister.Keys() {
		keys = append(keys, key)
	}
	for _, key := range keys {
		if err := p.refoldKey(ctx, tenant, pr, kv, key); err != nil {
			log.Error(ctx, err, "projector %s: cannot fold %s again", pr.ID, key)
		}
	}
}

func (p *Projections) refoldKey(ctx context.Context, tenant uint64, pr live.Projector, kv jetstream.KeyValue, key string) error {
	typ, id, ok := strings.Cut(key, ".")
	if !ok {
		return nil
	}
	for {
		was, rev, err := getRev(ctx, kv, key)
		if err != nil {
			return log.Wrap(err)
		}
		if was.Value == nil || was.Format >= pr.Format {
			return nil
		}
		now := was
		now.Value, now.Format = nil, pr.Format
		var failed error
		err = p.History(ctx, tenant, live.Target{Area: pr.Area, Type: typ, ID: id}, func(e live.Event) bool {
			if e.Seq > was.Seq {
				return false // not folded yet: the projector's own to do
			}
			value, skip, err := pr.Apply(live.Fold{Key: key, State: now.Value, Event: e})
			if err != nil {
				failed = err
				return false
			}
			if !skip {
				now.Value = value
			}
			return true
		})
		if err = errors.Join(err, failed); err != nil {
			return err
		}
		if now.Value == nil {
			return log.Errorf("its events give nothing")
		}
		raw, _ := json.Marshal(now)
		if err = write(ctx, kv, key, raw, rev); !errors.Is(err, jetstream.ErrKeyExists) {
			return err // nil, or changed meanwhile by another process and tried again
		}
	}
}
