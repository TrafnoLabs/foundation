package manuscriptapp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/docs/drive"
	"github.com/SgtFlame/foundation/backend/features/docs/drive/drivetest"
)

// driving serves an online drive and connects the local user to it.
func (s *stack) driving(d *drivetest.Server) (connection string) {
	s.t.Helper()
	api := httptest.NewServer(d)
	s.t.Cleanup(api.Close)
	ctx, cancel := context.WithCancel(context.Background())
	s.t.Cleanup(cancel)
	if err := connections.Serve(ctx, s.nats.Conn(), s.connDeps); err != nil {
		s.t.Fatal(err)
	}
	go func() {
		_ = adapter.Serve(ctx, s.nats.Conn(), adapter.Options{Name: "drive-test", Types: []connectors.Type{drivetest.Type()}, Contracts: []connectors.Contract{drive.Contract()},
			Impls: []adapter.Impl{drivetest.Impl(api.URL+"/drive/v3", func() drive.Store { return s.files })}})
	}()
	connection = s.do("connection.create", "", map[string]any{"type": drivetest.TypeID, "name": "Drive", "owner": "tenant", "settings": map[string]any{"accessToken": "tok"}})
	until(s.t, "the drive online", func() bool {
		_, e := s.dispatcher.Call(s.args(), connectors.Call{Contract: drive.ContractRef, Operation: "check", Connection: connection, Args: json.RawMessage(`{}`)})
		return e == nil
	})
	return connection
}

const (
	folderType   = "application/vnd.google-apps.folder"
	shortcutType = "application/vnd.google-apps.shortcut"
)

// A folder of a drive is looked into by its link, nothing copied, then the
// files its person picks come in ten a job: a busy drive makes nothing
// twice, and a file it will not give is named.
func TestBringDriveFolderIn(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	d := drivetest.New("tok", "ana@example.test")
	d.PageSize = 7
	d.Add(drivetest.File{ID: "top-0123456789", Name: "Salt", MimeType: folderType},
		drivetest.File{ID: "one-0123456789", Name: "The Long Tide", MimeType: folderType, Parent: "top-0123456789"},
		drivetest.File{ID: "loop", Name: "Back to the top", MimeType: shortcutType, Target: "top-0123456789", Parent: "one-0123456789"},
		drivetest.File{ID: "map", Name: "map.png", MimeType: "image/png", Body: []byte("png"), Parent: "top-0123456789"})
	var want []string
	for i := 1; i <= 24; i++ {
		line := fmt.Sprintf("Bell %d rang over the harbour.", i)
		f := drivetest.File{ID: fmt.Sprintf("c%02d", i), Name: fmt.Sprintf("%02d The bell.md", i), MimeType: "text/markdown", Body: []byte(line), Parent: "one-0123456789"}
		if i%2 == 0 { // every other chapter a Google document
			f.Name, f.MimeType, f.Body, f.Docx = fmt.Sprintf("%02d The bell", i), drive.GoogleDocType, nil, word(t, line)
		}
		d.Add(f)
		if i != 5 && i != 24 {
			want = append(want, strings.Fields(line)...)
		}
	}
	conn := s.driving(d)

	id := s.made("startImport", cognition.Values{"drive": map[string]any{"connection": conn, "link": "https://drive.google.com/drive/folders/top-0123456789?usp=sharing"}, "volume": volumeID})
	r := s.settled(id, "choosing", "failed")
	if r.State != "choosing" || r.Title != "Salt" || len(r.Drive.Files) != 25 || r.Drive.More || d.Downloads+d.Exports != 0 {
		t.Fatalf("looked into: %+v, %+v, %d copied", r, r.Drive, d.Downloads+d.Exports)
	}
	var take []any
	for _, f := range r.Drive.Files {
		if (f.Why != "") != (f.ID == "map") {
			t.Fatalf("%s: %q", f.Name, f.Why)
		}
		if f.Why == "" && f.ID != "c24" { // the last is not picked
			take = append(take, f.ID)
		}
	}
	for _, bad := range [][]string{{}, {"c01", "elsewhere"}} {
		if res := s.try("manuscript.import.take", id, map[string]any{"files": bad}); res.Common.Code < 300 {
			t.Fatalf("%v was taken", bad)
		}
	}
	d.FailOnce("/drive/v3/files/c05", http.StatusNotFound)
	d.FailOnce("/drive/v3/files/c13", http.StatusTooManyRequests)
	s.made("takeImportFiles", cognition.Values{"import": id, "files": take})
	r = s.settled(id, "ready", "failed")
	if r.State != "ready" || len(r.Files) != 22 || len(r.Left) != 1 || !strings.Contains(r.Left[0].Name, "05 The bell") || r.Drive.Taken != 23 || r.Drive.Copied != 23 {
		t.Fatalf("read: %+v %+v", r, r.Drive)
	}
	if len(r.Layout.Books) != 1 || r.Layout.Books[0].Title != "The Long Tide" || len(r.Layout.Books[0].Sections) != 22 {
		t.Fatalf("the folder's book: %+v", r.Layout)
	}
	if res := s.try("manuscript.import.take", id, map[string]any{"files": take}); res.Common.Code < 300 {
		t.Fatal("its files were taken again")
	}
	s.made("makeImport", cognition.Values{"import": id})
	if r = s.settled(id, "done", "failed"); r.State != "done" {
		t.Fatalf("made: %+v", r)
	}
	if got := s.written(r.Books[0].ID); !slices.Equal(got, want) {
		t.Fatalf("the words are not the files':\n%v\n%v", got, want)
	}
	if r := s.imported(person(member), id); r != nil {
		t.Fatalf("another person sees the folder: %+v", r)
	}
}

// What the drive refuses is said in words, and copying that failed can be
// started again.
func TestDriveFolderRefusals(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	d := drivetest.New("tok", "ana@example.test")
	d.Add(drivetest.File{ID: "top-0123456789", Name: "Salt", MimeType: folderType},
		drivetest.File{ID: "empty-0123456789", Name: "Empty", MimeType: folderType},
		drivetest.File{ID: "hidden-0123456789", Name: "Not yours", MimeType: folderType, Hidden: true},
		drivetest.File{ID: "c1", Name: "01 The bell.txt", MimeType: "text/plain", Body: []byte("It rang."), Parent: "top-0123456789"})
	conn := s.driving(d)
	link := func(id string) map[string]any {
		return map[string]any{"connection": conn, "link": "https://drive.google.com/drive/folders/" + id}
	}
	for name, drive := range map[string]map[string]any{"no connection": {"connection": "", "link": "x"}, "no link": {"connection": conn, "link": " "}} {
		if res := s.try("manuscript.import.start", "", map[string]any{"files": []any{}, "drive": drive, "volume": volumeID}); res.Common.Code < 300 {
			t.Errorf("%s was started", name)
		}
	}
	for _, c := range []map[string]any{link("hidden-0123456789"), link("empty-0123456789"), {"connection": conn, "link": "https://example.com/salt"}} {
		id := s.made("startImport", cognition.Values{"drive": c, "volume": volumeID})
		if r := s.settled(id, "choosing", "failed"); r.State != "failed" || r.Error == "" {
			t.Errorf("%v: %+v", c, r)
		} else {
			t.Log(r.Error)
		}
	}

	id := s.made("startImport", cognition.Values{"drive": link("top-0123456789"), "volume": volumeID, "title": "My book"})
	if r := s.settled(id, "choosing", "failed"); r.State != "choosing" || r.Title != "My book" {
		t.Fatalf("looked into: %+v", r)
	}
	d.FailOnce("/drive/v3/files/c1", http.StatusNotFound)
	s.made("takeImportFiles", cognition.Values{"import": id, "files": []any{"c1"}})
	if r := s.settled(id, "ready", "failed"); r.State != "failed" || r.Error == "" {
		t.Fatalf("nothing copied: %+v", r)
	}
	s.made("takeImportFiles", cognition.Values{"import": id, "files": []any{"c1"}})
	if r := s.settled(id, "ready", "failed"); r.State != "ready" || len(r.Files) != 1 {
		t.Fatalf("copied the second time: %+v", r)
	}
}

// A sign-in that may not read the drive stops an import in words that say
// what to do, and marks its connection, whose form is then shown; once it may,
// the same import looks again.
func TestDriveFolderLooksAgain(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	d := drivetest.New("tok", "ana@example.test")
	d.Add(drivetest.File{ID: "top-0123456789", Name: "Salt", MimeType: folderType},
		drivetest.File{ID: "c1", Name: "01 The bell.txt", MimeType: "text/plain", Body: []byte("It rang."), Parent: "top-0123456789"})
	conn := s.driving(d)
	d.Unscope(true)
	id := s.made("startImport", cognition.Values{"drive": map[string]any{"connection": conn, "link": "https://drive.google.com/drive/folders/top-0123456789"}, "volume": volumeID})
	r := s.settled(id, "choosing", "failed")
	if r.State != "failed" || !strings.Contains(r.Error, "without permission to read your Drive") || r.Drive.Connection != conn {
		t.Fatalf("stopped: %+v %+v", r, r.Drive)
	}
	until(t, "the connection marked", func() bool {
		c, _, _ := connections.Get(context.Background(), s.connDeps().Projections, s.args().Principal.TenantID, conn)
		return c.Status == connections.StatusError
	})
	// Signed in again, as setting its token does here
	d.Unscope(false)
	s.do("connection.update", conn, map[string]any{"settings": map[string]any{"accessToken": "tok"}})
	s.do("manuscript.import.again", id, map[string]any{})
	until(t, "it looking again", func() bool { return s.imported(s.args(), id).State != "failed" })
	if r = s.settled(id, "choosing", "failed"); r.State != "choosing" || r.Error != "" || r.Title != "Salt" || len(r.Drive.Files) != 1 {
		t.Fatalf("looked again: %+v %+v", r, r.Drive)
	}
	if res := s.try("manuscript.import.again", id, map[string]any{}); res.Common.Code < 300 {
		t.Fatal("it was looked into once more after it was found")
	}
}
