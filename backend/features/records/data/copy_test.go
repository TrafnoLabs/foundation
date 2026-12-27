package data_test

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/records/services/recordservice"
	recordimpl "github.com/SgtFlame/foundation/backend/features/records/services/recordservice/impl"
)

// A file as large as the type it goes to takes is copied whole, as a file of
// its own (forge 74g-2: what is sold is carried to the live shop); one the
// type does not take is left out, with why.
func TestCopyLargeFiles(t *testing.T) {
	f := setup(t)
	store := files.New(f.js)
	f.deps.Files = store
	svc := recordimpl.New(recordimpl.WithRecords(f.bus, f.subs, *f.deps), recordimpl.WithFiles(store))
	for name, field := range map[string]map[string]any{
		"parcel": {"name": "content", "type": "file", "maxMB": 100},
		"note":   {"name": "content", "type": "file"},
	} {
		f.ok("entity.create", name, map[string]any{"name": name, "fields": []any{map[string]any{"name": "title", "type": "text"}, field}})
		f.publish(name, 1)
	}
	large := bytes.Repeat([]byte("a large file of 32 bytes, again "), 26<<20/32)
	up := svc.Upload(recordservice.UploadArgs{ServiceArgs: as(5), Entity: "parcel", Name: "book.pdf", ContentType: "application/pdf", Content: bytes.NewReader(large)})
	if up.Common.Code != 200 {
		t.Fatalf("upload: %d %s", up.Common.Code, up.Common.Message)
	}
	res := f.by(f.bus, 5, "record.create", "", map[string]any{"entity": "parcel", "values": map[string]any{"title": "book", "content": up.File}})
	if res.Common.Code >= 300 {
		t.Fatalf("create: %s %+v", res.Common.Message, res.Problems)
	}
	f.get("parcel", res.Target, res.Seq)
	from := data.HeldBy{Entity: "parcel", Record: res.Target, Field: "content"}

	copied, problems, err := data.CopyFiles(as(6), *f.deps, from, []string{up.File.ID}, "parcel")
	if err != nil || len(problems) != 0 || len(copied) != 1 {
		t.Fatalf("copied %v, problems %v, %v", copied, problems, err)
	}
	want := records.FileRef{ID: copied[0].ID, Name: "book.pdf", Size: int64(len(large)), ContentType: "application/pdf"}
	if copied[0] != want || want.ID == up.File.ID {
		t.Errorf("the copy is %+v", copied[0])
	}
	r, _, found, err := store.Open(t.Context(), 1, copied[0].ID)
	if err != nil || !found {
		t.Fatalf("the copy: %v, found %v", err, found)
	}
	defer r.Close()
	if b, err := io.ReadAll(r); err != nil || !bytes.Equal(b, large) {
		t.Errorf("the copy holds %d bytes of %d: %v", len(b), len(large), err)
	}

	copied, problems, err = data.CopyFiles(as(6), *f.deps, from, []string{up.File.ID, "123"}, "note")
	if err != nil || len(copied) != 0 || len(problems) != 2 || !strings.Contains(problems[0], "book.pdf") {
		t.Errorf("to a type that takes smaller ones: %v, problems %v, %v", copied, problems, err)
	}
}
