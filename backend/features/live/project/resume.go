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

// After a restart a projector or a follower starts when somebody first needs
// it. What nobody needs for a while would leave its events waiting, such as
// those an upgrade commits for a list only builders open (forge 099-178), so
// serve starts again, in every tenant, what ran there before (wiring.Resume).

type resumingKey struct{}

// Resuming is a context under which Follow and FollowNew start only a
// follower that has run in the tenant before, in this process or an earlier
// one, and leave out one that never ran, with no error: made then, it would
// read a tenant's whole history for work nobody has asked for.
func Resuming(ctx context.Context) context.Context {
	return context.WithValue(ctx, resumingKey{}, true)
}

func resuming(ctx context.Context) bool {
	on, _ := ctx.Value(resumingKey{}).(bool)
	return on
}

// hasConsumer tells whether the tenant's area has a durable consumer, making
// neither it nor its stream.
func (p *Projections) hasConsumer(ctx context.Context, tenant uint64, area live.Area, name string) (bool, error) {
	js, err := p.JetStreamFor(ctx, tenant)
	if err != nil {
		return false, err
	}
	_, err = js.Consumer(ctx, live.StreamName(tenant, area), name)
	if errors.Is(err, jetstream.ErrStreamNotFound) || errors.Is(err, jetstream.ErrConsumerNotFound) {
		return false, nil
	}
	return err == nil, err
}

// ResumeAll resumes (Resume) every projector of the registry and every
// installed app's that has run in the tenant before. One that fails leaves
// the others; the errors come together.
func (p *Projections) ResumeAll(ctx context.Context, tenant uint64) error {
	var ids []string
	for _, pr := range live.Projectors.All(p.reg) {
		ids = append(ids, pr.ID)
	}
	apps, err := p.resolvedIDs(ctx, tenant)
	errs := []error{err}
	for _, id := range append(ids, apps...) {
		if _, err := p.Resume(ctx, tenant, id); err != nil {
			errs = append(errs, fmt.Errorf("projector %s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

// resolvedIDs are the ids a resolver has given projectors for in the tenant
// (NoteResolved), without their generations, those it still knows.
func (p *Projections) resolvedIDs(ctx context.Context, tenant uint64) ([]string, error) {
	if p.resolver == nil {
		return nil, nil
	}
	js, err := p.JetStreamFor(ctx, tenant)
	if err != nil {
		return nil, err
	}
	keys, err := natsd.Keys(ctx, js, resolvedBucket(tenant))
	if err != nil {
		return nil, err
	}
	var out []string
	seen := map[string]bool{}
	for _, k := range keys {
		i := strings.LastIndex(k, ".")
		if i < 0 || seen[k[:i]] {
			continue
		}
		seen[k[:i]] = true
		if _, ok, err := p.resolver(ctx, tenant, k[:i]); err != nil {
			return out, err
		} else if ok { // else its app is uninstalled, or the new version has none
			out = append(out, k[:i])
		}
	}
	return out, nil
}
