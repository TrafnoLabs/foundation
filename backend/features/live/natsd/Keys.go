package natsd

import (
	"context"
	"errors"
	"strings"

	"github.com/nats-io/nats.go/jetstream"
)

// Keys are the keys of a KV bucket, at one moment, deleted ones too: who
// reads one finds it gone. jetstream's own ListKeys reads the values one
// after another, and leaves out a key that is written while it does in a
// bucket with a history of 1, so never decide from it that something is not
// there.
func Keys(ctx context.Context, js jetstream.JetStream, bucket string) ([]string, error) {
	s, err := js.Stream(ctx, "KV_"+bucket)
	if errors.Is(err, jetstream.ErrStreamNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	prefix := "$KV." + bucket + "."
	info, err := s.Info(ctx, jetstream.WithSubjectFilter(prefix+">"))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(info.State.Subjects))
	for sub := range info.State.Subjects {
		out = append(out, strings.TrimPrefix(sub, prefix))
	}
	return out, nil
}
