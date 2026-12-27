package limits

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// bucket is one rate limit's tokens, kept in JetStream.
type bucket struct {
	Tokens float64   `json:"tokens"`
	At     time.Time `json:"at"`
}

// tries is how often a bucket is tried again when others change it at the
// same time; after the last it is refused.
const tries = 20

// Take takes one token from a bucket refilled at rate a second up to
// burst, by compare-and-set so every process shares it. Refused, it gives
// how long until there is one again.
func Take(ctx context.Context, kv jetstream.KeyValue, id string, rate, burst float64, now time.Time) (bool, time.Duration, error) {
	if rate <= 0 {
		return true, 0, nil
	}
	for try := 0; try < tries; try++ {
		var b bucket
		var rev uint64
		e, err := kv.Get(ctx, id)
		switch {
		case errors.Is(err, jetstream.ErrKeyNotFound):
			b = bucket{Tokens: burst, At: now}
		case err != nil:
			return false, 0, err
		default:
			rev = e.Revision()
			if json.Unmarshal(e.Value(), &b) != nil {
				b = bucket{Tokens: burst, At: now}
			}
		}
		if dt := now.Sub(b.At).Seconds(); dt > 0 {
			b.Tokens = math.Min(burst, b.Tokens+dt*rate)
		}
		b.At = now
		allowed := b.Tokens >= 1
		if allowed {
			b.Tokens--
		}
		raw, _ := json.Marshal(b)
		if rev == 0 {
			_, err = kv.Create(ctx, id, raw)
		} else {
			_, err = kv.Update(ctx, id, raw, rev)
		}
		if err == nil {
			if allowed {
				return true, 0, nil
			}
			return false, time.Duration((1 - b.Tokens) / rate * float64(time.Second)), nil
		}
		if !moved(err) {
			return false, 0, err
		}
	}
	return false, 0, nil
}

// moved tells whether a write lost to another of the same key.
func moved(err error) bool {
	return errors.Is(err, jetstream.ErrKeyExists) || strings.Contains(err.Error(), "wrong last sequence")
}

// Level is the tokens left in a bucket, without taking one.
func Level(ctx context.Context, kv jetstream.KeyValue, id string, rate, burst float64, now time.Time) (float64, error) {
	e, err := kv.Get(ctx, id)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return burst, nil
	}
	if err != nil {
		return burst, err
	}
	var b bucket
	if json.Unmarshal(e.Value(), &b) != nil {
		return burst, nil
	}
	if dt := now.Sub(b.At).Seconds(); dt > 0 {
		b.Tokens = math.Min(burst, b.Tokens+dt*rate)
	}
	return b.Tokens, nil
}
