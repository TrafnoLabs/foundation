package data

import (
	"context"
	"fmt"
	"io"
	"regexp"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// Large files (forge 74c-1) are uploaded in pieces: each its own request,
// so a dropped connection costs one piece and nothing in between holds the
// whole. Pieces nobody joins are gone after a day.

// PieceSize is the size of every piece but the last.
const PieceSize = 8 << 20

// partsPerPiece is how many parts the store keeps a piece as.
const partsPerPiece = PieceSize / partSize

// partSize is files.PartSize, which this package cannot import.
const partSize = 256 << 10

// PieceFiles is a store that takes a file in parts (files.Files).
type PieceFiles interface {
	// PutPart keeps one part of an upload; sending it again replaces it.
	PutPart(ctx context.Context, tenant uint64, upload string, index int, content []byte) error
	// PutParts joins an upload's parts, in order, into one file.
	PutParts(ctx context.Context, tenant, user uint64, upload string, parts int, name, contentType string, max int64) (records.FileRef, error)
}

var uploadPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,40}$`)

// uploadOf is the upload's name in the store: its sender's, so nobody adds
// to or takes another person's.
func uploadOf(args features.ServiceArgs, upload string) (string, error) {
	if !uploadPattern.MatchString(upload) {
		return "", log.Code("bad_upload").Errorf("%q is not an upload id", upload)
	}
	return fmt.Sprintf("%d-%s", args.Principal.UserID, upload), nil
}

func pieces(d Deps) (PieceFiles, error) {
	p, ok := d.Files.(PieceFiles)
	if !ok {
		return nil, log.Code("files_unavailable").Errorf("files are not taken in pieces here")
	}
	return p, nil
}

// UploadPiece keeps the piece at index (from 0) of an upload whose id the
// sender made. Every piece but the last is PieceSize bytes.
func UploadPiece(args features.ServiceArgs, d Deps, entity, upload string, index int, content io.Reader) error {
	if err := mayUpload(args, d, entity); err != nil {
		return err
	}
	id, err := uploadOf(args, upload)
	if err != nil {
		return err
	}
	store, err := pieces(d)
	if err != nil {
		return err
	}
	if max := d.maxFile(args, entity); index < 0 || int64(index)*PieceSize >= max {
		return log.Code("file_too_large").Errorf("the file is larger than %d MB", max>>20)
	}
	buf := make([]byte, partSize)
	for i := 0; ; i++ {
		n, err := io.ReadFull(content, buf)
		if n > 0 {
			if i == partsPerPiece {
				return log.Code("bad_piece").Errorf("a piece is at most %d bytes", PieceSize)
			}
			if err := store.PutPart(args.Context(), args.Principal.TenantID, id, index*partsPerPiece+i, append([]byte(nil), buf[:n]...)); err != nil {
				return err
			}
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil
		}
		if err != nil {
			return log.Code("bad_piece").Wrap(err)
		}
	}
}

// JoinPieces makes a file of size bytes from an upload's pieces.
func JoinPieces(args features.ServiceArgs, d Deps, entity, upload, name, contentType string, size int64) (records.FileRef, error) {
	if err := mayUpload(args, d, entity); err != nil {
		return records.FileRef{}, err
	}
	id, err := uploadOf(args, upload)
	if err != nil {
		return records.FileRef{}, err
	}
	if name, err = fileName(name); err != nil {
		return records.FileRef{}, err
	}
	store, err := pieces(d)
	if err != nil {
		return records.FileRef{}, err
	}
	max := d.maxFile(args, entity)
	if size <= 0 || size > max {
		return records.FileRef{}, tooLarge(ErrTooLarge, name, max)
	}
	ref, err := store.PutParts(args.Context(), args.Principal.TenantID, args.Principal.UserID, id, int((size+partSize-1)/partSize), name, contentType, size)
	if err != nil {
		return ref, tooLarge(err, name, max)
	}
	if ref.Size != size {
		return records.FileRef{}, log.Code("bad_upload").Errorf("%s arrived incomplete: send it again", name)
	}
	return ref, nil
}
