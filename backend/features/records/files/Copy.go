package files

import (
	"context"
	"errors"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// Copier copies a file from one tenant's store to another's under the same
// id, so that what names it needs no change (forge 7t-1). Only the server's
// own work may ask it, for records it brings along.
type Copier interface {
	// CopyTo reports false when from has no such file. A file to has
	// already is left as it is, so it may run again.
	CopyTo(ctx context.Context, from, to uint64, id string) (bool, error)
}

// CopyTo copies a file into another tenant's store, with its name, content
// type and uploader.
func (s *Store) CopyTo(ctx context.Context, from, to uint64, id string) (bool, error) {
	src, err := s.bucket(ctx, from)
	if err != nil {
		return false, err
	}
	dst, err := s.bucket(ctx, to)
	if err != nil {
		return false, err
	}
	info, err := src.GetInfo(ctx, id)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return false, nil
	}
	if err != nil {
		return false, log.Wrap(err)
	}
	have, err := dst.GetInfo(ctx, id)
	if err == nil && have.Digest == info.Digest && have.Size == info.Size {
		return true, nil
	}
	if err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
		return false, log.Wrap(err)
	}
	r, err := natsd.GetObject(ctx, src, id)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return false, nil
	}
	if err != nil {
		return false, log.Wrap(err)
	}
	defer r.Close()
	put, err := dst.Put(ctx, jetstream.ObjectMeta{Name: id, Metadata: info.Metadata}, r)
	if err != nil {
		return false, log.Wrapf(err, "cannot copy file %s", id)
	}
	if put.Size != info.Size {
		_ = dst.Delete(context.WithoutCancel(ctx), id)
		return false, log.Errorf("file %s was copied in part", id)
	}
	return true, nil
}
