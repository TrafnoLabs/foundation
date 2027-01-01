package project

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// DropProjector removes a projector no one resolves any more (an app
// projector's superseded generation, forge 26d-1): its consumer on the
// area's stream, its bucket, and this process's handle on both. Gone
// already is not an error, so every process may drop it; another process
// still consuming sees its consumer end.
func (p *Projections) DropProjector(ctx context.Context, tenant uint64, area live.Area, id string) error {
	name := live.Bucket(tenant, id)
	key := fmt.Sprintf("%d/%s", tenant, id)
	p.mu.Lock()
	if c := p.running[key]; c != nil {
		c.Stop()
		delete(p.running, key)
	}
	delete(p.buckets, name)
	p.mu.Unlock()
	p.upTo.Delete(key) // built anew, it begins with nothing
	stream, err := p.Stream(ctx, tenant, area)
	if err != nil {
		return err
	}
	if err := stream.DeleteConsumer(ctx, "prj_"+strings.ReplaceAll(id, ".", "_")); err != nil && !errors.Is(err, jetstream.ErrConsumerNotFound) {
		return log.Wrapf(err, "cannot remove the consumer of projector %s", id)
	}
	js, err := p.JetStreamFor(ctx, tenant)
	if err != nil {
		return err
	}
	if err := js.DeleteKeyValue(ctx, name); err != nil && !errors.Is(err, jetstream.ErrBucketNotFound) && !errors.Is(err, jetstream.ErrStreamNotFound) {
		return log.Wrapf(err, "cannot remove the projection %s", name)
	}
	return nil
}

func resolvedBucket(tenant uint64) string { return fmt.Sprintf("resolved_projectors_%d", tenant) }

// resolvedKV keeps the projector ids a resolver gave, by family
// (app.<appId>), in the tenant's resolved_projectors_<tenant>, keys in
// dots so one family never matches another's.
func (p *Projections) resolvedKV(ctx context.Context, tenant uint64) (jetstream.KeyValue, error) {
	js, err := p.JetStreamFor(ctx, tenant)
	if err != nil {
		return nil, err
	}
	cfg := natsd.KV(jetstream.KeyValueConfig{Bucket: resolvedBucket(tenant), History: 1,
		Description: "Projector ids a resolver gave, such as app projectors' generations"})
	return made(func() (jetstream.KeyValue, error) { return js.CreateOrUpdateKeyValue(ctx, cfg) })
}

// NoteResolved writes down a projector id a resolver gave under its
// family (forge 26d-1: app.<appId>), once per process, so DropResolved
// can find it when it is superseded.
func (p *Projections) NoteResolved(ctx context.Context, tenant uint64, family, id string) {
	mark := fmt.Sprintf("%d/%s", tenant, id)
	if _, done := p.noted.Load(mark); done || !strings.HasPrefix(id, family+".") {
		return
	}
	kv, err := p.resolvedKV(ctx, tenant)
	if err == nil {
		_, err = kv.Create(ctx, id, []byte{1})
	}
	if err != nil && !errors.Is(err, jetstream.ErrKeyExists) {
		log.Warn(ctx, "cannot note the projector %s: %v", id, err)
		return
	}
	p.noted.Store(mark, true)
}

// DropResolved drops every projector noted under family but those kept
// (DropProjector), then forgets it.
func (p *Projections) DropResolved(ctx context.Context, tenant uint64, area live.Area, family string, keep map[string]bool) error {
	kv, err := p.resolvedKV(ctx, tenant)
	if err != nil {
		return err
	}
	keys, err := kv.ListKeysFiltered(ctx, family+".>")
	if err != nil {
		return err
	}
	for id := range keys.Keys() {
		if keep[id] {
			continue
		}
		if err := p.DropProjector(ctx, tenant, area, id); err != nil {
			return err
		}
		if err := kv.Purge(ctx, id); err != nil {
			return err
		}
		p.noted.Delete(fmt.Sprintf("%d/%s", tenant, id))
	}
	return nil
}
