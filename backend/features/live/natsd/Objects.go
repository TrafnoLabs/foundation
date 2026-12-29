package natsd

import (
	"context"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// reading is how long one object may take to be read.
const reading = 24 * time.Hour

// GetObject opens an object to read it. NATS' own Get gives a context
// without a deadline 5 seconds for all of the object, not for its beginning,
// so whoever reads a large one slowly, such as over a phone, gets only its
// first part. The caller closes it.
func GetObject(ctx context.Context, b jetstream.ObjectStore, name string) (jetstream.ObjectResult, error) {
	ctx, cancel := context.WithTimeout(ctx, reading)
	r, err := b.Get(ctx, name)
	if err != nil {
		cancel()
		return nil, err
	}
	return &object{ObjectResult: r, cancel: cancel}, nil
}

type object struct {
	jetstream.ObjectResult
	cancel context.CancelFunc
}

func (o *object) Close() error {
	defer o.cancel()
	return o.ObjectResult.Close()
}
