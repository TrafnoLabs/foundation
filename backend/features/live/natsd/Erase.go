package natsd

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/nats-io/nats.go/jetstream"
)

// StreamsOf lists a tenant's streams in js, its buckets and object stores
// among them, found by the tenant id in their names (TenantOfName).
func StreamsOf(ctx context.Context, js jetstream.JetStream, tenant uint64) ([]string, error) {
	var out []string
	names := js.StreamNames(ctx)
	for name := range names.Name() {
		if id, ok := TenantOfName(name); ok && id == tenant {
			out = append(out, name)
		}
	}
	if err := names.Err(); err != nil && !errors.Is(err, jetstream.ErrEndOfData) {
		return nil, log.Wrap(err)
	}
	return out, nil
}

// EraseStreams deletes a tenant's streams for good (forge 88k-10). Running
// it again does nothing.
func EraseStreams(ctx context.Context, js jetstream.JetStream, tenant uint64) error {
	names, err := StreamsOf(ctx, js, tenant)
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := js.DeleteStream(ctx, name); err != nil && !errors.Is(err, jetstream.ErrStreamNotFound) {
			return log.Wrapf(err, "delete stream %s", name)
		}
	}
	return nil
}

// KeyOf tells whether a key of a bucket every tenant shares is the
// tenant's: one of the parts it is made of is the tenant's id, alone or
// after a t (t123, as the deployment's own records are keyed).
func KeyOf(key string, tenant uint64) bool {
	id := strconv.FormatUint(tenant, 10)
	for _, part := range strings.FieldsFunc(key, func(r rune) bool { return strings.ContainsRune("._-:/=~", r) }) {
		if part == id || part == "t"+id {
			return true
		}
	}
	return false
}

// Key is a key of a shared bucket. Marker says that only the note of its
// deletion is left, which still names it.
type Key struct {
	Bucket, Key string
	Marker      bool
}

// SharedKeys lists the keys of the shared buckets in js that are the
// tenant's: those KeyOf says, and those also says of a bucket's key and
// value (nil says none). The control plane's own (ctl_…) follow from the
// root tenant's records and are left to it.
func SharedKeys(ctx context.Context, js jetstream.JetStream, tenant uint64, also func(bucket, key string, value []byte) bool) ([]Key, error) {
	var out []Key
	names := js.KeyValueStoreNames(ctx)
	var buckets []string
	for name := range names.Name() {
		name = strings.TrimPrefix(name, "KV_")
		if strings.HasPrefix(name, "ctl_") {
			continue
		}
		// The root tenant's buckets keep the deployment's own state by
		// tenant; its projections change only by events
		if id, ok := TenantOfName(name); !ok || (id == features.RootTenantID && !strings.HasPrefix(name, "PRJ_")) {
			buckets = append(buckets, name)
		}
	}
	if err := names.Error(); err != nil {
		return nil, log.Wrap(err)
	}
	for _, name := range buckets {
		kv, err := js.KeyValue(ctx, name)
		if errors.Is(err, jetstream.ErrBucketNotFound) {
			continue
		}
		if err != nil {
			return nil, log.Wrapf(err, "open bucket %s", name)
		}
		w, err := kv.WatchAll(ctx)
		if err != nil {
			return nil, log.Wrapf(err, "read the keys of %s", name)
		}
		for e := range w.Updates() {
			if e == nil {
				break // all there is now
			}
			marker := e.Operation() != jetstream.KeyValuePut
			if KeyOf(e.Key(), tenant) || (!marker && also != nil && also(name, e.Key(), e.Value())) {
				out = append(out, Key{name, e.Key(), marker})
			}
		}
		if err := w.Stop(); err != nil {
			return nil, log.Wrapf(err, "read the keys of %s", name)
		}
	}
	return out, ctx.Err()
}

// EraseKeys removes keys of shared buckets for good. A key's deletion is
// noted first, for whoever watches it, and the note removed when the key is
// given again as a Marker.
func EraseKeys(ctx context.Context, js jetstream.JetStream, keys []Key) error {
	for _, k := range keys {
		if k.Marker {
			s, err := js.Stream(ctx, "KV_"+k.Bucket)
			if err == nil {
				err = s.Purge(ctx, jetstream.WithPurgeSubject("$KV."+k.Bucket+"."+k.Key))
			}
			if err != nil {
				return log.Wrapf(err, "purge a key of %s", k.Bucket)
			}
			continue
		}
		kv, err := js.KeyValue(ctx, k.Bucket)
		if err == nil {
			err = kv.Purge(ctx, k.Key)
		}
		if err != nil {
			return log.Wrapf(err, "purge a key of %s", k.Bucket)
		}
	}
	return nil
}
