package pages

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
)

// Store keeps the pictures of pages in each tenant's object store for a day.
// They are of no use without the file, since whoever asks for one is checked
// to read it first, and one that is gone is drawn again.
type Store struct {
	JetStreamFor func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
}

// Bucket is a tenant's object store.
func Bucket(tenant uint64) string { return fmt.Sprintf("PAGES_%d", tenant) }

func (s Store) bucket(ctx context.Context, tenant uint64) (jetstream.ObjectStore, error) {
	js, err := s.JetStreamFor(ctx, tenant)
	if err != nil {
		return nil, err
	}
	b, err := js.ObjectStore(ctx, Bucket(tenant))
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		b, err = js.CreateOrUpdateObjectStore(ctx, natsd.Object(jetstream.ObjectStoreConfig{
			Bucket: Bucket(tenant), Description: "Pictures of the pages of PDFs somebody looked at, kept for a day", Storage: jetstream.FileStorage, TTL: 24 * time.Hour,
		}))
	}
	return b, err
}

// Get is a picture that was kept.
func (s Store) Get(ctx context.Context, tenant uint64, key string) ([]byte, bool) {
	b, err := s.bucket(ctx, tenant)
	if err != nil {
		log.Warn(ctx, "the pictures of pages cannot be read: %v", err)
		return nil, false
	}
	picture, err := b.GetBytes(ctx, key)
	return picture, err == nil && len(picture) > 0
}

// Put keeps a picture; without it the page is only drawn again.
func (s Store) Put(ctx context.Context, tenant uint64, key string, picture []byte) {
	b, err := s.bucket(ctx, tenant)
	if err == nil {
		_, err = b.PutBytes(ctx, key, picture)
	}
	if err != nil {
		log.Warn(ctx, "a page's picture cannot be kept: %v", err)
	}
}
