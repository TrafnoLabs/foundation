package project

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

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
	return p.EraseDeletedIf(ctx, tenant, projector, typ, deleted, nil)
}

// EraseDeletedIf is EraseDeleted for the targets whose last deletion pick
// takes (forge 7t-2); nil takes each.
func (p *Projections) EraseDeletedIf(ctx context.Context, tenant uint64, projector, typ, deleted string, pick func(live.Event) (bool, error)) (int, error) {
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
		if pick != nil {
			e, ok, err := lastOf(ctx, stream, subject)
			if err != nil {
				return n, err
			}
			if !ok {
				continue // erased meanwhile
			}
			if ok, err = pick(e); err != nil {
				return n, err
			} else if !ok {
				continue
			}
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

// lastOf is the last event on a subject; ok is false when there is none.
func lastOf(ctx context.Context, stream jetstream.Stream, subject string) (live.Event, bool, error) {
	var e live.Event
	m, err := stream.GetLastMsgForSubject(ctx, subject)
	if errors.Is(err, jetstream.ErrMsgNotFound) {
		return e, false, nil
	}
	if err != nil {
		return e, false, log.Wrapf(err, "cannot read what was deleted")
	}
	if err := json.Unmarshal(m.Data, &e); err != nil {
		return e, false, log.Wrapf(err, "cannot read event %d", m.Sequence)
	}
	e.Seq = m.Sequence
	return e, true, nil
}

// EraseTarget removes for good every event of one target and its key in
// the projection, whatever its state: only for a target nothing will ever
// change again, such as a job that ended (forge 7t-2).
func (p *Projections) EraseTarget(ctx context.Context, tenant uint64, projector string, t live.Target) error {
	kv, err := p.Bucket(ctx, tenant, projector)
	if err != nil {
		return err
	}
	stream, err := p.Stream(ctx, tenant, t.Area)
	if err != nil {
		return err
	}
	if err := stream.Purge(ctx, jetstream.WithPurgeSubject(t.Subjects(tenant))); err != nil {
		return log.Wrapf(err, "cannot erase the events of %s", t.Key())
	}
	if err := kv.Purge(ctx, t.Key()); err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
		return log.Wrapf(err, "cannot erase %s", t.Key())
	}
	return nil
}

// Lagging names the durable consumers of an area's stream that have not
// yet read every event of a type's targets: followers that keep them
// elsewhere, such as in a table, and must learn of a deletion before its
// event is erased (forge 7t-2).
func (p *Projections) Lagging(ctx context.Context, tenant uint64, area live.Area, typ string) ([]string, error) {
	stream, err := p.Stream(ctx, tenant, area)
	if err != nil {
		return nil, err
	}
	of := live.Target{Area: area, Type: typ, ID: "*"}.Subjects(tenant)
	var out []string
	l := stream.ListConsumers(ctx)
	for c := range l.Info() {
		if c.Config.Durable == "" || c.NumPending == 0 && c.NumAckPending == 0 {
			continue
		}
		filters := c.Config.FilterSubjects
		if c.Config.FilterSubject != "" {
			filters = append(filters, c.Config.FilterSubject)
		}
		if len(filters) == 0 || slices.ContainsFunc(filters, func(f string) bool { return overlap(f, of) }) {
			out = append(out, c.Name)
		}
	}
	if err := l.Err(); err != nil {
		return nil, log.Wrapf(err, "cannot list who reads %s", stream.CachedInfo().Config.Name)
	}
	return out, nil
}

// overlap tells whether some subject matches both patterns.
func overlap(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; ; i++ {
		switch {
		case i < len(x) && x[i] == ">":
			return i < len(y)
		case i < len(y) && y[i] == ">":
			return i < len(x)
		case i >= len(x) || i >= len(y):
			return len(x) == len(y)
		case x[i] != y[i] && x[i] != "*" && y[i] != "*":
			return false
		}
	}
}
