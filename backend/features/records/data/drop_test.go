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

// TestEraseWithFiles erases a deleted record with every file it ever held,
// a person's uploads too, and leaves those of a record that is there.
func TestEraseWithFiles(t *testing.T) {
	f := setup(t)
	store := files.New(f.js)
	f.deps.Files = store
	f.ok("entity.create", "paper", map[string]any{"name": "paper", "owner": "app:desk", "fields": []any{map[string]any{"name": "title", "type": "text"}, map[string]any{"name": "scan", "type": "file"}}})
	f.publish("paper", 1)
	service := features.BackgroundArgs(t.Context())
	scan := func() (string, map[string]any) {
		t.Helper()
		ref, err := store.Put(t.Context(), 1, 5, "a.pdf", "application/pdf", bytes.NewReader([]byte("la")), 100)
		if err != nil {
			t.Fatal(err)
		}
		return ref.ID, map[string]any{"scan": map[string]any{"id": ref.ID, "name": "a.pdf", "size": 2, "contentType": "application/pdf"}}
	}
	do := func(typ, target string, a map[string]any) {
		t.Helper()
		a["entity"] = "paper"
		raw, _ := json.Marshal(a)
		if res := f.bus.Execute(bus.Request{ServiceArgs: service, ID: typ + target + string(raw[len(raw)-9:]), Type: typ, Target: target, Args: raw}); res.Common.Code >= 300 {
			t.Fatal(res.Common.Message, res.Problems)
		}
	}
	first, one := scan()
	second, two := scan()
	stays, three := scan()
	do("record.create", "p1", map[string]any{"values": one})
	do("record.update", "p1", map[string]any{"set": two})
	do("record.create", "p2", map[string]any{"values": three})
	do("record.delete", "p1", map[string]any{})
	f.settle()
	there := func(id string) bool { _, ok, _ := store.Uploader(t.Context(), 1, id); return ok }
	app, other := args(), args()
	app.Principal, other.Principal = features.AppPrincipal(1, "desk"), features.AppPrincipal(1, "other")
	for who, a := range map[string]features.ServiceArgs{"a person": args(), "another app": other} {
		if _, err := data.EraseWithFiles(a, *f.deps, "paper"); err == nil || !there(first) {
			t.Errorf("%s erased an app's records", who)
		}
	}
	for want := 1; want >= 0; want-- {
		if n, err := data.EraseWithFiles(app, *f.deps, "paper"); err != nil || n != want {
			t.Fatalf("erased %d, want %d: %v", n, want, err)
		}
	}
	if there(first) || there(second) || !there(stays) {
		t.Errorf("files there after: %v %v %v", there(first), there(second), there(stays))
	}
}
