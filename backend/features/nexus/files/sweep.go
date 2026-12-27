package files

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// When a file's bytes go (question 26): a day after an upload no message
// took, a week after its message was deleted or removed.
const (
	neverPosted = 24 * time.Hour
	afterDelete = 7 * 24 * time.Hour
	lookAgain   = 24 * time.Hour
	sweepEvery  = time.Hour
	sweepKey    = "sweep"
)

// Sweep deletes the bytes of a tenant's message files that no message has
// held for long enough, and gives how many it deleted. Every process may
// run it: the hour's claim lets one do the work, and a file is deleted only
// after the messages themselves were read.
func (d Deps) Sweep(ctx context.Context, tenant uint64) (int, error) {
	kv, err := d.bucketOf(ctx, tenant, false)
	if err != nil || kv == nil {
		return 0, err
	}
	now := d.now()
	if ok, err := claim(ctx, kv, now); !ok || err != nil {
		return 0, err
	}
	lister, err := kv.ListKeysFiltered(ctx, "f.>")
	if err != nil {
		return 0, err
	}
	var keys []string
	for k := range lister.Keys() {
		keys = append(keys, k)
	}
	deleted := 0
	var errs []error
	for _, key := range keys {
		ok, err := d.sweepOne(ctx, kv, tenant, key, now)
		if err != nil {
			errs = append(errs, err)
		}
		if ok {
			deleted++
		}
	}
	return deleted, errors.Join(errs...)
}

// claim takes the hour's sweep; false when another process has it.
func claim(ctx context.Context, kv jetstream.KeyValue, now time.Time) (bool, error) {
	e, err := kv.Get(ctx, sweepKey)
	stamp := []byte(strconv.FormatInt(now.Unix(), 10))
	switch {
	case errors.Is(err, jetstream.ErrKeyNotFound):
		_, err = kv.Create(ctx, sweepKey, stamp)
	case err != nil:
		return false, err
	default:
		if at, _ := strconv.ParseInt(string(e.Value()), 10, 64); now.Sub(time.Unix(at, 0)) < sweepEvery {
			return false, nil
		}
		_, err = kv.Update(ctx, sweepKey, stamp, e.Revision())
	}
	if err != nil && lost(err) {
		return false, nil
	}
	return err == nil, err
}

func (d Deps) sweepOne(ctx context.Context, kv jetstream.KeyValue, tenant uint64, key string, now time.Time) (bool, error) {
	raw, err := kv.Get(ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var e entry
	if err := json.Unmarshal(raw.Value(), &e); err != nil {
		return false, err
	}
	if !e.due(now) {
		return false, nil
	}
	holder, gone, err := d.holder(ctx, tenant, e)
	if err != nil {
		return false, err // never delete on a failed read
	}
	drafted := false
	if holder == "" {
		if drafted, err = d.drafted(ctx, tenant, e); err != nil {
			return false, err
		}
	}
	switch {
	case drafted:
		e.Next = now.Add(lookAgain)
	case holder != "":
		e.Message, e.Next = holder, now.Add(lookAgain)
	case !gone.IsZero() && now.Sub(gone) < afterDelete:
		e.Next = gone.Add(afterDelete)
	case gone.IsZero() && now.Sub(e.At) < neverPosted:
		e.Next = e.At.Add(neverPosted)
	default:
		if err := d.Files.Delete(ctx, tenant, e.ID); err != nil {
			return false, err
		}
		if err := kv.Delete(ctx, key, jetstream.LastRevision(raw.Revision())); err != nil {
			if lost(err) {
				return false, nil
			}
			return false, err
		}
		if e.Guest {
			return true, release(ctx, kv, e.User, e.Size)
		}
		return true, nil
	}
	next, _ := json.Marshal(e)
	if _, err := kv.Update(ctx, key, next, raw.Revision()); err != nil && !lost(err) {
		return false, err
	}
	return false, nil
}

// holder is the message holding a file, or when the last message that may
// have held it was deleted: a deleted message no longer names its files, so
// any the uploader deleted in that channel since the upload counts, which
// errs on keeping the file longer.
func (d Deps) holder(ctx context.Context, tenant uint64, e entry) (string, time.Time, error) {
	args := service(ctx, tenant)
	t, problems := data.Entity(args, d.Records.Projections, entityMessage)
	if problems != nil {
		return "", time.Time{}, errors.New(problems[0].Message)
	}
	f, _, _ := t.FieldByID("files")
	holds := func(r data.Record) bool {
		return slices.ContainsFunc(records.FilesOf(f, r["files"]), func(x records.FileRef) bool { return x.ID == e.ID })
	}
	var gone time.Time
	if e.Message != "" {
		m, err := d.read(ctx, tenant, entityMessage, e.Message)
		if err != nil {
			return "", gone, err
		}
		if m != nil && holds(m) {
			return e.Message, gone, nil
		}
		if m != nil {
			gone, _ = time.Parse(time.RFC3339Nano, text(m, "_updatedAt"))
		}
	}
	channel, _ := json.Marshal(e.Channel)
	since, _ := json.Marshal(e.At.Add(-time.Minute).Format(time.RFC3339Nano))
	q := data.Query{Entity: entityMessage, Where: map[string]json.RawMessage{"channel": channel}, Filter: &data.Filter{Field: "_createdAt", Op: "gte", Value: since}, Sort: []data.Sort{{Field: "createdAt"}}, Limit: 500}
	user := strconv.FormatUint(e.User, 10)
	for {
		res, err := data.Find(args, d.Records, q)
		if err != nil {
			return "", gone, err
		}
		for _, r := range res.Records {
			if text(r, "author") != user {
				continue
			}
			if holds(r) {
				return text(r, "_id"), gone, nil
			}
			if yes(r, "deleted") {
				if at, err := time.Parse(time.RFC3339Nano, text(r, "_updatedAt")); err == nil && at.After(gone) {
					gone = at
				}
			}
		}
		if res.Next == "" {
			return "", gone, nil
		}
		q.Cursor = res.Next
	}
}

// drafted tells whether a draft post of the uploader's holds a file (forge
// 68z-3): a draft names its files without taking them, so they wait for it
// however long it is written.
func (d Deps) drafted(ctx context.Context, tenant uint64, e entry) (bool, error) {
	channel, _ := json.Marshal(e.Channel)
	q := data.Query{Entity: entityDraft, Where: map[string]json.RawMessage{"channel": channel}, Limit: 500}
	for {
		res, err := data.Find(service(ctx, tenant), d.Records, q)
		if err != nil {
			return false, err
		}
		for _, r := range res.Records {
			var files []records.FileRef
			_ = json.Unmarshal(r["files"], &files) // a draft without files
			if slices.ContainsFunc(files, func(f records.FileRef) bool { return f.ID == e.ID }) {
				return true, nil
			}
		}
		if res.Next == "" {
			return false, nil
		}
		q.Cursor = res.Next
	}
}
