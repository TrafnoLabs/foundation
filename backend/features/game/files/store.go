package gamefiles

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"io"
	"os"
	"regexp"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

var log = logging.In("game").Tags("files")

// Store is every tenant's files of games.
type Store struct {
	JetStreamFor func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	Look         Looker
}

const metaType = "type"

var hashed = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Kept is a file that is kept: what an asset part says of it.
type Kept struct {
	About
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Bucket is a tenant's object store.
func Bucket(tenant uint64) string { return fmt.Sprintf("GAMEFILES_%d", tenant) }

func (s Store) bucket(ctx context.Context, tenant uint64) (jetstream.ObjectStore, error) {
	js, err := s.JetStreamFor(ctx, tenant)
	if err != nil {
		return nil, log.Wrap(err)
	}
	b, err := js.ObjectStore(ctx, Bucket(tenant))
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		b, err = js.CreateOrUpdateObjectStore(ctx, natsd.Object(jetstream.ObjectStoreConfig{
			Bucket: Bucket(tenant), Description: "Models, pictures and sounds of games, each by the hash of its bytes", Storage: jetstream.FileStorage,
		}))
	}
	return b, log.Wrapf(err, "cannot open the game files of tenant %d", tenant)
}

// Put looks at a file and keeps it, once however often it is put. One that
// is too large or that a game cannot use is refused with ErrWrong.
func (s Store) Put(ctx context.Context, tenant uint64, r io.Reader) (Kept, error) {
	f, err := os.CreateTemp("", "game-file-")
	if err != nil {
		return Kept{}, log.Wrap(err)
	}
	defer os.Remove(f.Name())
	defer f.Close()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(r, MaxFile+1))
	if err != nil {
		return Kept{}, log.Wrap(err)
	}
	if size > MaxFile {
		return Kept{}, &ErrWrong{fmt.Sprintf("the file is over %d MB", MaxFile>>20)}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return Kept{}, log.Wrap(err)
	}
	about, err := s.Look(ctx, f, size)
	if err != nil {
		return Kept{}, err
	}
	kept := Kept{About: about, SHA256: hex.EncodeToString(hash.Sum(nil)), Size: size}
	b, err := s.bucket(ctx, tenant)
	if err != nil {
		return kept, err
	}
	if _, err := b.GetInfo(ctx, kept.SHA256); err == nil {
		return kept, nil
	} else if !errors.Is(err, jetstream.ErrObjectNotFound) {
		return kept, log.Wrap(err)
	}
	if err := trial.Room(ctx, tenant, size); err != nil {
		return kept, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return kept, log.Wrap(err)
	}
	_, err = b.Put(ctx, jetstream.ObjectMeta{Name: kept.SHA256, Metadata: map[string]string{metaType: about.Type}}, f)
	return kept, log.Wrap(err)
}

// Open reads a file by its hash; ok is false when it is not kept here. The
// caller closes it.
func (s Store) Open(ctx context.Context, tenant uint64, hash string) (_ io.ReadCloser, _ Kept, ok bool, err error) {
	if !hashed.MatchString(hash) {
		return nil, Kept{}, false, nil
	}
	b, err := s.bucket(ctx, tenant)
	if err != nil {
		return nil, Kept{}, false, err
	}
	o, err := natsd.GetObject(ctx, b, hash)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return nil, Kept{}, false, nil
	}
	if err != nil {
		return nil, Kept{}, false, log.Wrap(err)
	}
	info, err := o.Info()
	if err != nil {
		o.Close()
		return nil, Kept{}, false, log.Wrap(err)
	}
	return o, Kept{About: About{Type: info.Metadata[metaType]}, SHA256: hash, Size: int64(info.Size)}, true, nil
}

// Has is whether a file is kept here.
func (s Store) Has(ctx context.Context, tenant uint64, hash string) (bool, error) {
	if !hashed.MatchString(hash) {
		return false, nil
	}
	b, err := s.bucket(ctx, tenant)
	if err != nil {
		return false, err
	}
	_, err = b.GetInfo(ctx, hash)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return false, nil
	}
	return err == nil, log.Wrap(err)
}

// CopyTo copies a file to another tenant's, as it is; false when it is not
// kept here. One that is there already is left alone.
func (s Store) CopyTo(ctx context.Context, from, to uint64, hash string) (bool, error) {
	r, kept, ok, err := s.Open(ctx, from, hash)
	if err != nil || !ok {
		return false, err
	}
	defer r.Close()
	if have, err := s.Has(ctx, to, hash); err != nil || have {
		return have, err
	}
	if err := trial.Room(ctx, to, kept.Size); err != nil {
		return false, err
	}
	b, err := s.bucket(ctx, to)
	if err != nil {
		return false, err
	}
	_, err = b.Put(ctx, jetstream.ObjectMeta{Name: hash, Metadata: map[string]string{metaType: kept.Type}}, r)
	return err == nil, log.Wrap(err)
}

// Delete takes a file away for good: for one nothing names any more.
func (s Store) Delete(ctx context.Context, tenant uint64, hash string) error {
	if !hashed.MatchString(hash) {
		return nil
	}
	b, err := s.bucket(ctx, tenant)
	if err != nil {
		return err
	}
	if err := b.Delete(ctx, hash); err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
		return log.Wrap(err)
	}
	return nil
}
