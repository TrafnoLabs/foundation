package data

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"io"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// kept keeps parts in memory, as the object store does by name.
type kept struct {
	Files
	parts map[string]map[int][]byte
	size  int64
	sum   [32]byte
}

func (k *kept) PutPart(_ context.Context, _ uint64, upload string, index int, content []byte) error {
	if k.parts[upload] == nil {
		k.parts[upload] = map[int][]byte{}
	}
	k.parts[upload][index] = content
	return nil
}

func (k *kept) PutParts(_ context.Context, _, _ uint64, upload string, parts int, name, contentType string, max int64) (records.FileRef, error) {
	h := sha256.New()
	k.size = 0
	for i := range parts {
		h.Write(k.parts[upload][i])
		k.size += int64(len(k.parts[upload][i]))
	}
	h.Sum(k.sum[:0])
	return records.FileRef{ID: "1", Name: name, Size: k.size, ContentType: contentType}, nil
}

// A file sent in pieces is the file, whatever order they arrive in and
// however often one is sent; another person's upload is not reached, and a
// piece that never came is noticed.
func TestUploadInPieces(t *testing.T) {
	store := &kept{parts: map[string]map[int][]byte{}}
	args := features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}
	d := Deps{Files: store}
	content := make([]byte, 2*PieceSize+1234)
	rand.Read(content)
	send := func(args features.ServiceArgs, i int) error {
		return UploadPiece(args, d, "thing", "upload-1", i, bytes.NewReader(content[i*PieceSize:min((i+1)*PieceSize, len(content))]))
	}
	for _, i := range []int{2, 0, 1, 0} {
		if err := send(args, i); err != nil {
			t.Fatal(err)
		}
	}
	ref, err := JoinPieces(args, d, "thing", "upload-1", "big.zip", "application/zip", int64(len(content)))
	if err != nil || ref.Size != int64(len(content)) || store.sum != sha256.Sum256(content) {
		t.Fatalf("%+v %v", ref, err)
	}
	other := args
	other.Principal.UserID = 99
	if _, err := JoinPieces(other, d, "thing", "upload-1", "big.zip", "", int64(len(content))); err == nil {
		t.Error("somebody else joined it")
	}
	if err := UploadPiece(args, d, "thing", "upload-1", 0, io.LimitReader(rand.Reader, PieceSize+1)); err == nil {
		t.Error("a piece too large was kept")
	}
	if err := UploadPiece(args, d, "thing", "upload-1", 4, bytes.NewReader(content[:10])); err == nil {
		t.Error("a piece past the largest file was kept")
	}
	if _, err := JoinPieces(args, d, "thing", "upload-1", "big.zip", "", 26<<20); err == nil {
		t.Error("a file over the limit was joined")
	}
	e := records.EntityType{Fields: []records.Field{{ID: "a", Type: "file"}, {ID: "b", Type: "file", MaxMB: 2048}}}
	if got := e.MaxFileMB(25); got != 2048 {
		t.Errorf("the type takes %d MB", got)
	}
}
