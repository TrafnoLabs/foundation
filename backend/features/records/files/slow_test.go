package files_test

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
)

// A file is read to its end however slow whoever reads it is.
func TestReadSlowly(t *testing.T) {
	s := recordsfiles.New(natsd.StartTest(t).JS())
	want := bytes.Repeat([]byte("0123456789abcdef"), 3<<20)
	ref, err := s.Put(context.Background(), 1, 1, "big.bin", "", bytes.NewReader(want), 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	r, _, ok, err := s.Open(context.Background(), 1, ref.ID)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	defer r.Close()
	first := make([]byte, 1000)
	if _, err := io.ReadFull(r, first); err != nil {
		t.Fatal(err)
	}
	time.Sleep(6 * time.Second)
	rest, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(append(first, rest...), want) {
		t.Fatalf("read %d of %d bytes: %v", len(first)+len(rest), len(want), err)
	}
}
