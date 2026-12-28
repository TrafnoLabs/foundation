package data_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/records/services/recordservice"
	recordimpl "github.com/SgtFlame/foundation/backend/features/records/services/recordservice/impl"
)

// Only who uploaded a file deletes it, not even the tenant's own service, and
// one already gone is no error (forge 83b-4).
func TestDropUpload(t *testing.T) {
	f := setup(t)
	store := files.New(f.js)
	f.deps.Files = store
	f.ok("entity.create", "paper", map[string]any{"name": "paper", "fields": []any{map[string]any{"name": "title", "type": "text"}, map[string]any{"name": "content", "type": "file"}}})
	f.publish("paper", 1)
	svc := recordimpl.New(recordimpl.WithRecords(f.bus, f.subs, *f.deps), recordimpl.WithFiles(store))
	up := svc.Upload(recordservice.UploadArgs{ServiceArgs: as(5), Entity: "paper", Name: "lines.csv", ContentType: "text/csv", Content: bytes.NewReader([]byte("a,b"))})
	if up.Common.Code != 200 {
		t.Fatalf("upload: %d %s", up.Common.Code, up.Common.Message)
	}
	there := func() bool {
		t.Helper()
		r, _, found, err := store.Open(t.Context(), 1, up.File.ID)
		if err != nil {
			t.Fatal(err)
		}
		if found {
			r.Close()
		}
		return found
	}
	for who, args := range map[string]features.ServiceArgs{"somebody else": as(6), "the service": features.BackgroundArgs(t.Context())} {
		if err := data.DropUpload(args, *f.deps, up.File.ID); err == nil || !strings.Contains(err.Error(), "only who uploaded") {
			t.Errorf("%s dropped it: %v", who, err)
		}
	}
	if !there() {
		t.Fatal("it is gone though everybody was refused")
	}
	for range 2 {
		if err := data.DropUpload(as(5), *f.deps, up.File.ID); err != nil {
			t.Errorf("who uploaded it: %v", err)
		}
	}
	if there() {
		t.Error("it is still there")
	}
}
