package data_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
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

// An app deletes for good the files its own records held and hold no more,
// and nobody else's (forge 63c-5a).
func TestDropKept(t *testing.T) {
	f := setup(t)
	store := files.New(f.js)
	f.deps.Files = store
	f.ok("entity.create", "tape", map[string]any{"name": "tape", "owner": "app:phone", "fields": []any{map[string]any{"name": "title", "type": "text"}, map[string]any{"name": "sound", "type": "file"}}})
	f.publish("tape", 1)
	put := func(user uint64) string {
		t.Helper()
		ref, err := store.Put(t.Context(), 1, user, "a.wav", "audio/wav", bytes.NewReader([]byte("la")), 100)
		if err != nil {
			t.Fatal(err)
		}
		return ref.ID
	}
	there := func(id string) bool {
		_, ok, err := store.Uploader(t.Context(), 1, id)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	app, other := args(), args()
	app.Principal, other.Principal = features.AppPrincipal(1, "phone"), features.AppPrincipal(1, "other")
	kept, theirs := put(0), put(5)
	service := features.BackgroundArgs(t.Context())
	raw, _ := json.Marshal(map[string]any{"entity": "tape", "values": map[string]any{"title": "one", "sound": map[string]any{"id": kept, "name": "a.wav", "size": 2, "contentType": "audio/wav"}}})
	if res := f.bus.Execute(bus.Request{ServiceArgs: service, ID: "tape-1", Type: "record.create", Target: "t1", Args: raw}); res.Common.Code >= 300 {
		t.Fatal(res.Common.Message, res.Problems)
	}
	f.settle()
	refuse := func(who string, a features.ServiceArgs, id, want string) {
		t.Helper()
		if _, err := data.DropKept(a, *f.deps, "tape", "t1", []string{id}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", who, err)
		}
	}
	refuse("a person", args(), kept, "only the app")
	refuse("another app", other, kept, "only the app")
	refuse("a file still held", app, kept, "still holds")
	refuse("a person's upload", app, theirs, "a person uploaded")
	f.ok("record.delete", "t1", map[string]any{"entity": "tape"})
	f.settle()
	if !there(kept) || !there(theirs) {
		t.Fatal("a file went though nobody dropped it")
	}
	for want := 1; want >= 0; want-- {
		if n, err := data.DropKept(app, *f.deps, "tape", "t1", []string{kept}); err != nil || n != want {
			t.Fatalf("dropped %d, want %d: %v", n, want, err)
		}
	}
	if there(kept) {
		t.Error("the file is still there")
	}
}
