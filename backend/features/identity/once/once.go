// Package once keeps what a one-use address is for (forge 77h-3): somebody
// with no token, such as the machine a connected program works on, may do
// one thing with it, once, within a few minutes. The address's key is kept
// as its hash alone.
package once

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// For is how long a key works.
const For = 10 * time.Minute

const bucket = "one_use_addresses"

// ErrGone is a key that was used, is over, or never was.
var ErrGone = errors.New("identity: this address was used already, or is over")

// Keys keeps them in the services' JetStream.
type Keys struct {
	JetStream func() jetstream.JetStream
}

var valid = regexp.MustCompile(`^[0-9a-f]{64}$`)

func hashed(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func (k Keys) kv(ctx context.Context) (jetstream.KeyValue, error) {
	if k.JetStream == nil || k.JetStream() == nil {
		return nil, errors.New("identity: one-use addresses are not kept here")
	}
	return connectors.KV(ctx, k.JetStream(), natsd.KV(jetstream.KeyValueConfig{Bucket: bucket, History: 1, TTL: For,
		Description: "One-use addresses: a hash of the key → what it is for, for 10 minutes"}))
}

// Make gives a key for one use of what is meant.
func (k Keys) Make(ctx context.Context, meant any) (string, error) {
	kv, err := k.kv(ctx)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(meant)
	if err != nil {
		return "", err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	key := hex.EncodeToString(b)
	_, err = kv.Create(ctx, hashed(key), raw)
	return key, err
}

// Look reads what a key is for into meant, and uses nothing up. take does:
// of several at once, in any process, only one is not told ErrGone.
func (k Keys) Look(ctx context.Context, key string, meant any) (take func() error, err error) {
	if !valid.MatchString(key) {
		return nil, ErrGone
	}
	kv, err := k.kv(ctx)
	if err != nil {
		return nil, err
	}
	e, err := kv.Get(ctx, hashed(key))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, ErrGone
	}
	if err != nil {
		return nil, err
	}
	return func() error {
		if err := kv.Delete(ctx, hashed(key), jetstream.LastRevision(e.Revision())); err != nil {
			return errors.Join(ErrGone, err)
		}
		return nil
	}, json.Unmarshal(e.Value(), meant)
}
