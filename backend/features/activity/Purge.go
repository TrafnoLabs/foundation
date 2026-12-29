package activity

import (
	"context"
	"errors"

	"github.com/nats-io/nats.go/jetstream"
)

// Purge deletes everything kept for a person in a tenant whose JetStream js
// is, without making a stream where there is none (forge 88k-9b).
func Purge(ctx context.Context, js jetstream.JetStream, tenant, user uint64) error {
	st, err := js.Stream(ctx, StreamName(tenant))
	if errors.Is(err, jetstream.ErrStreamNotFound) {
		return nil
	}
	if err != nil {
		return log.Wrap(err)
	}
	if err := st.Purge(ctx, jetstream.WithPurgeSubject(Subject(tenant, user))); err != nil {
		return log.Wrapf(err, "cannot clear the activity of user %d", user)
	}
	return nil
}
