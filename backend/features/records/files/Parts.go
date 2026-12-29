package files

import (
	"context"
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"io"
	"strconv"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Files is what the files data service keeps (forge 21d-4): the store
// in its own process, filesservice.Remote elsewhere.
type Files interface {
	data.Files
	// Open reads a file; ok is false when there is none. The caller
	// closes the reader.
	Open(ctx context.Context, tenant uint64, id string) (io.ReadCloser, records.FileRef, bool, error)
	// Delete removes a file; one already gone is no error.
	Delete(ctx context.Context, tenant uint64, id string) error
	data.PieceFiles
	Parts
}

// Parts reads an upload's parts back, for a file that is not kept here (a
// Volume's, forge 84b-2).
type Parts interface {
	// GetPart reads one part of an upload; one that never came is ErrNoPart.
	GetPart(ctx context.Context, tenant uint64, upload string, index int) ([]byte, error)
	// DropParts removes an upload's parts; those already gone are no error.
	DropParts(ctx context.Context, tenant uint64, upload string, parts int) error
}

// ErrNoPart is a part of an upload that never came, or is gone after a day.
var ErrNoPart = errors.New("a part of this upload never came")

var _ Files = (*Store)(nil)

// PartSize is the largest part of an upload sent in one call.
const PartSize = 256 << 10

// UploadsBucket is where a tenant's uploads in parts wait to be joined:
// what nobody joins is gone after a day (forge 74c-1).
func UploadsBucket(tenant uint64) string { return fmt.Sprintf("UPLOADS_%d", tenant) }

func (s *Store) uploads(ctx context.Context, tenant uint64) (jetstream.ObjectStore, error) {
	return s.open(ctx, tenant, jetstream.ObjectStoreConfig{
		Bucket: UploadsBucket(tenant), Description: "Uploads in parts, waiting to be joined into files", Storage: jetstream.FileStorage, TTL: 24 * time.Hour,
	})
}

func partName(upload string, index int) string {
	return "upload/" + upload + "/" + strconv.Itoa(index)
}

// Delete removes a file; one already gone is no error.
func (s *Store) Delete(ctx context.Context, tenant uint64, id string) error {
	b, err := s.bucket(ctx, tenant)
	if err != nil {
		return err
	}
	if err := b.Delete(ctx, id); err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
		return log.Wrap(err)
	}
	return nil
}

// PutPart keeps one part of an upload sent in parts, under the upload's
// id, so the parts may reach any process of the service; sending a part
// again replaces it.
func (s *Store) PutPart(ctx context.Context, tenant uint64, upload string, index int, content []byte) error {
	if err := trial.Room(ctx, tenant, int64(len(content))); err != nil {
		return err
	}
	b, err := s.uploads(ctx, tenant)
	if err != nil {
		return err
	}
	if _, err := b.PutBytes(ctx, partName(upload, index), content); err != nil {
		return log.Wrap(err)
	}
	return nil
}

// PutParts stores an upload's parts, in order, as one file (as Put), and
// removes the parts.
func (s *Store) PutParts(ctx context.Context, tenant, user uint64, upload string, parts int, name, contentType string, max int64) (records.FileRef, error) {
	b, err := s.uploads(ctx, tenant)
	if err != nil {
		return records.FileRef{}, err
	}
	defer func() {
		for i := 0; i < parts; i++ {
			_ = b.Delete(context.Background(), partName(upload, i))
		}
	}()
	pr, pw := io.Pipe()
	go func() {
		for i := 0; i < parts; i++ {
			raw, err := b.GetBytes(ctx, partName(upload, i))
			if err != nil {
				pw.CloseWithError(log.Wrapf(err, "part %d of upload %s", i, upload))
				return
			}
			if _, err := pw.Write(raw); err != nil {
				return
			}
		}
		pw.Close()
	}()
	defer pr.Close()
	return s.Put(ctx, tenant, user, name, contentType, pr, max)
}

// GetPart reads one part of an upload back.
func (s *Store) GetPart(ctx context.Context, tenant uint64, upload string, index int) ([]byte, error) {
	b, err := s.uploads(ctx, tenant)
	if err != nil {
		return nil, err
	}
	raw, err := b.GetBytes(ctx, partName(upload, index))
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return nil, ErrNoPart
	}
	if err != nil {
		return nil, log.Wrap(err)
	}
	return raw, nil
}

// DropParts removes an upload's parts.
func (s *Store) DropParts(ctx context.Context, tenant uint64, upload string, parts int) error {
	b, err := s.uploads(ctx, tenant)
	if err != nil {
		return err
	}
	for i := 0; i < parts; i++ {
		if err := b.Delete(ctx, partName(upload, i)); err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
			return log.Wrap(err)
		}
	}
	return nil
}
