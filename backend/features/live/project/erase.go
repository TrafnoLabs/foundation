package project

import (
	"context"
	"errors"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/live"
)

// EraseDeleted removes for good, from the tenant's stream, every event of
// the targets of a type that are deleted (forge 83b-1), and their keys in
// the projection: what a deletion leaves behind otherwise, since an area's
// events are kept forever. deleted is the event that deletes one. A target
// made again since is left alone. It waits until the projection holds what
// the stream did, so nothing is erased that was not folded, and may run
// again, or in several processes at once. It gives how many were erased.
//
// Followers of their own that a type's deletions matter to must have read
// them: a caller refuses types that have any (data.EraseDeleted).
func (p *Projections) EraseDeleted(ctx context.Context, tenant uint64, projector, typ, deleted string) (int, error) {
	pr, err := p.resolve(ctx, tenant, projector)
	if err != nil {
		return 0, err
	}
	kv, err := p.Bucket(ctx, tenant, projector)
	if err != nil {
		return 0, err
	}
	stream, err := p.Stream(ctx, tenant, pr.Area)
	if err != nil {
		return 0, err
	}
	if err := p.Settle(ctx, tenant, projector); err != nil {
		return 0, err
	}
	any := live.Target{Area: pr.Area, Type: typ, ID: "*"}
	info, err := stream.Info(ctx, jetstream.WithSubjectFilter(any.Subject(tenant, deleted)))
	if err != nil {
		return 0, log.Wrapf(err, "cannot list what was deleted")
	}
	n := 0
	for subject := range info.State.Subjects {
		_, t, _, ok := live.TargetOf(subject)
		if !ok {
			continue
		}
		v, rev, err := getRev(ctx, kv, t.Key())
		if err != nil {
			return n, log.Wrapf(err, "cannot read %s", t.Key())
		}
		if v.Value != nil {
			continue // made again
		}
		opts := []jetstream.StreamPurgeOpt{jetstream.WithPurgeSubject(t.Subjects(tenant))}
		if v.Seq > 0 {
			opts = append(opts, jetstream.WithPurgeSequence(v.Seq+1)) // nothing that came after
		}
		// The key first: with its events gone, one made again under this id
		// expects no event before it
		if rev > 0 {
			if err := kv.Purge(ctx, t.Key(), jetstream.LastRevision(rev)); err != nil {
				if errors.Is(err, jetstream.ErrKeyExists) {
					continue // changed meanwhile
				}
				return n, log.Wrapf(err, "cannot erase %s", t.Key())
			}
		}
		if err := stream.Purge(ctx, opts...); err != nil {
			return n, log.Wrapf(err, "cannot erase the events of %s", t.Key())
		}
		n++
	}
	return n, nil
}
