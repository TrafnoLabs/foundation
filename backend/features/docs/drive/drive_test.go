package drive_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/docs/drive"
	"github.com/SgtFlame/foundation/backend/features/docs/drive/drivetest"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records"
)

type stored struct {
	user        uint64
	name, ctype string
	body        []byte
}

type store struct{ files []stored }

func (s *store) Put(_ context.Context, tenant, user uint64, name, contentType string, r io.Reader, max int64) (records.FileRef, error) {
	b, _ := io.ReadAll(r)
	s.files = append(s.files, stored{user, name, contentType, b})
	return records.FileRef{ID: "f-1", Name: name, Size: int64(len(b)), ContentType: contentType}, nil
}

func ctxFor(op string) adapter.Context {
	return adapter.Context{Context: context.Background(), Contract: drive.ContractRef, Operation: op, Connection: "c1", Log: logging.In("drive-test"),
		Args: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: 1, UserID: 7}}}
}

func open(t *testing.T, url, token string, st *store) func(op string, args any) (json.RawMessage, error) {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{"accessToken": token})
	s, err := drive.Impl(drive.Options{Base: url + "/drive/v3", Files: func() drive.Store { return st }}).Open(ctxFor(""), adapter.Connection{ID: "c1", Type: drive.TypeID, Tenant: 1, Settings: raw})
	if err != nil {
		t.Fatal(err)
	}
	return func(op string, args any) (json.RawMessage, error) {
		a, _ := json.Marshal(args)
		return s.Call(ctxFor(op), op, a)
	}
}

func code(err error) string {
	if e := connectors.AsError(err); e != nil {
		return e.Code
	}
	return ""
}

const doc = "application/vnd.google-apps.document"

// The contract and type pass Foundation's metadata check.
func TestChecks(t *testing.T) {
	if p := connectors.CheckContract(drive.Contract()); len(p) > 0 {
		t.Fatalf("contract: %v", p)
	}
	if p := connectors.CheckType(drive.Type(), func(ref string) (connectors.Contract, bool) { return drive.Contract(), ref == drive.ContractRef }); len(p) > 0 {
		t.Fatalf("type: %v", p)
	}
}

// Listing pages through cursors, newest first, only documents not in the
// trash; a query narrows by title; an export lands in the store as the
// caller's upload; the errors are the contract's.
func TestDrive(t *testing.T) {
	d := drivetest.New("tok", "ana@example.test")
	d.PageSize = 2
	d.Add(
		drivetest.File{ID: "a", Name: "Team handbook", MimeType: doc, Modified: "2026-11-20T09:00:00Z", Docx: []byte("PK-handbook")},
		drivetest.File{ID: "b", Name: "Budget", MimeType: "application/vnd.google-apps.spreadsheet", Modified: "2026-11-21T09:00:00Z"},
		drivetest.File{ID: "c", Name: "Onboarding notes", MimeType: doc, Modified: "2026-11-22T09:00:00Z", Docx: []byte("PK-notes")},
		drivetest.File{ID: "d", Name: "Old plan", MimeType: doc, Modified: "2026-11-23T09:00:00Z", Trashed: true},
		drivetest.File{ID: "e", Name: "Release checklist", MimeType: doc, Modified: "2026-11-19T09:00:00Z"},
	)
	srv := httptest.NewServer(d)
	defer srv.Close()
	st := &store{}
	call := open(t, srv.URL, "tok", st)

	var names []string
	cursor := ""
	for pages := 0; ; pages++ {
		raw, err := call("list", map[string]any{"cursor": cursor})
		if err != nil || pages > 3 {
			t.Fatalf("list: %v", err)
		}
		var page drive.ListResult
		_ = json.Unmarshal(raw, &page)
		for _, f := range page.Files {
			names = append(names, f.Name)
		}
		if cursor = page.Cursor; cursor == "" {
			break
		}
	}
	if got, _ := json.Marshal(names); string(got) != `["Onboarding notes","Team handbook","Release checklist"]` {
		t.Fatalf("listed %s", got)
	}
	raw, _ := call("list", map[string]any{"query": "hand"})
	if string(raw) != `{"files":[{"id":"a","name":"Team handbook","modified":"2026-11-20T09:00:00Z"}],"cursor":""}` {
		t.Fatalf("query: %s", raw)
	}

	raw, err := call("exportDocx", map[string]any{"fileId": "a"})
	var ex drive.Exported
	_ = json.Unmarshal(raw, &ex)
	if err != nil || ex.Name != "Team handbook" || ex.Modified != "2026-11-20T09:00:00Z" || ex.File.ID != "f-1" {
		t.Fatalf("export: %s %v", raw, err)
	}
	if len(st.files) != 1 || st.files[0].user != 7 || st.files[0].name != "Team handbook.docx" || st.files[0].ctype != drive.DocxType || string(st.files[0].body) != "PK-handbook" {
		t.Fatalf("stored %+v", st.files)
	}
	if raw, err := call("check", map[string]any{}); err != nil || string(raw) != `{"account":"ana@example.test","ok":true}` {
		t.Fatalf("check: %s %v", raw, err)
	}

	if _, err := call("exportDocx", map[string]any{"fileId": "b"}); code(err) != connectors.CodeInvalid {
		t.Fatalf("a spreadsheet: %v", err)
	}
	if _, err := call("exportDocx", map[string]any{"fileId": "zz"}); code(err) != connectors.CodeNotFound {
		t.Fatalf("missing: %v", err)
	}
	d.FailOnce("/drive/v3/files/c/export", 429)
	if _, err := call("exportDocx", map[string]any{"fileId": "c"}); code(err) != connectors.CodeRateLimited || !connectors.AsError(err).Retryable() {
		t.Fatalf("rate limited: %v", err)
	}
	d.FailOnce("/drive/v3/files", 503)
	if _, err := call("list", map[string]any{}); code(err) != connectors.CodeUnavailable {
		t.Fatalf("unavailable: %v", err)
	}
	d.Expire()
	if _, err := call("list", map[string]any{}); code(err) != connectors.CodeAuth {
		t.Fatalf("expired: %v", err)
	}
}

const (
	folder   = "application/vnd.google-apps.folder"
	shortcut = "application/vnd.google-apps.shortcut"
)

// A link is read as people copy it.
func TestParseLink(t *testing.T) {
	for link, want := range map[string]string{
		"https://drive.google.com/drive/folders/1AbC-d_E?usp=sharing":             "1AbC-d_E",
		" https://drive.google.com/drive/u/0/folders/1AbC-d_E ":                   "1AbC-d_E",
		"drive.google.com/open?id=1AbC-d_E":                                       "1AbC-d_E",
		"https://drive.google.com/drive/folders/1AbC-d_E?resourcekey=0-key&usp=x": "1AbC-d_E 0-key",
		"https://docs.google.com/document/d/1AbC-d_E/edit":                        "1AbC-d_E",
		"1AbC-d_E": "1AbC-d_E",
		"https://example.com/drive/folders/1AbC-d_E": "",
		"https://drive.google.com/drive/my-drive":    "",
		"my novel":                         "",
		"1AbC' or trashed = true or '1AbC": "",
	} {
		id, key, ok := drive.ParseLink(link)
		if key != "" {
			id += " " + key
		}
		if id != want || ok != (want != "") {
			t.Errorf("%q is %q, want %q", link, id, want)
		}
	}
}

// A folder is listed with every folder under it, over several pages; a
// shortcut stands for what it points at, unless that is there itself, and
// one back to the folder that holds it ends there. What cannot be downloaded is listed as such, and
// a file is taken as it is or as Word.
func TestFolder(t *testing.T) {
	d := drivetest.New("tok", "ana@example.test")
	d.PageSize = 2
	d.Add(
		drivetest.File{ID: "root1", Name: "Harbour", MimeType: folder, Key: "0-key"},
		drivetest.File{ID: "one", Name: "Book One", MimeType: folder, Parent: "root1"},
		drivetest.File{ID: "drafts", Name: "Drafts/old", MimeType: folder, Parent: "one"},
		drivetest.File{ID: "d1", Name: "Chapter 1", MimeType: doc, Parent: "one", Docx: []byte("PK-one"), Modified: "2026-11-20T09:00:00Z"},
		drivetest.File{ID: "f2", Name: "Chapter 2.docx", MimeType: drive.DocxType, Parent: "one", Body: []byte("PK-two")},
		drivetest.File{ID: "f3", Name: "Chapter 3", MimeType: "text/plain", Parent: "drafts", Body: []byte("Rain.")},
		drivetest.File{ID: "gone", Name: "Deleted", MimeType: doc, Parent: "one", Trashed: true},
		drivetest.File{ID: "sheet", Name: "Timeline", MimeType: "application/vnd.google-apps.spreadsheet", Parent: "root1"},
		drivetest.File{ID: "s1", Name: "Everything", MimeType: shortcut, Parent: "drafts", Target: "one"},
		drivetest.File{ID: "s2", Name: "The first chapter", MimeType: shortcut, Parent: "root1", Target: "d1"},
		drivetest.File{ID: "far", Name: "Elsewhere", MimeType: folder},
		drivetest.File{ID: "s3", Name: "Notes", MimeType: shortcut, Parent: "root1", Target: "far"},
		drivetest.File{ID: "n1", Name: "names.md", MimeType: "text/markdown", Parent: "far", Body: []byte("Mara")},
		drivetest.File{ID: "locked", Name: "Not yours", MimeType: folder, Hidden: true},
	)
	srv := httptest.NewServer(d)
	defer srv.Close()
	st := &store{}
	call := open(t, srv.URL, "tok", st)
	list := func(link string) (drive.Folder, error) {
		raw, err := call("listFolder", map[string]any{"folder": link})
		var f drive.Folder
		_ = json.Unmarshal(raw, &f)
		return f, err
	}
	got, err := list("https://drive.google.com/drive/folders/root1?resourcekey=0-key")
	if err != nil || got.Name != "Harbour" || got.More {
		t.Fatalf("listed %+v %v", got, err)
	}
	var lines []string
	for _, f := range got.Files {
		lines = append(lines, f.Folder+"/"+f.Name+" "+f.Kind)
	}
	want := []string{"/Timeline other", "Book One/Chapter 1.docx document", "Book One/Chapter 2.docx file", "Book One/Drafts-old/Chapter 3.txt file", "Notes/names.md file"}
	if !slices.Equal(lines, want) {
		t.Fatalf("listed\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if _, err := list("https://drive.google.com/drive/folders/root1"); code(err) != connectors.CodeNotFound {
		t.Fatalf("without its key: %v", err)
	}
	if one, err := list("https://docs.google.com/document/d/d1x1x/edit"); code(err) != connectors.CodeNotFound {
		t.Fatalf("no such file: %v %v", one, err)
	}
	if _, err := list("locked"); code(err) != connectors.CodeNotFound {
		t.Fatalf("someone else's: %v", err)
	}
	if _, err := list("https://example.com/x"); code(err) != connectors.CodeInvalid {
		t.Fatalf("not a link to Drive: %v", err)
	}

	for id, body := range map[string]string{"d1": "PK-one", "f2": "PK-two", "f3": "Rain."} {
		raw, err := call("download", map[string]any{"fileId": id})
		var ex drive.Exported
		_ = json.Unmarshal(raw, &ex)
		last := st.files[len(st.files)-1]
		if err != nil || string(last.body) != body || last.name != ex.Name || last.user != 7 {
			t.Fatalf("%s: %s %v, stored %+v", id, raw, err, last)
		}
	}
	if st.files[len(st.files)-1].name == "" || d.Exports != 1 || d.Downloads != 2 {
		t.Fatalf("%d exports, %d downloads", d.Exports, d.Downloads)
	}
	if _, err := call("download", map[string]any{"fileId": "sheet"}); code(err) != connectors.CodeInvalid {
		t.Fatalf("a spreadsheet: %v", err)
	}
	d.FailOnce("/drive/v3/files/f2", 429)
	if _, err := call("download", map[string]any{"fileId": "f2"}); code(err) != connectors.CodeRateLimited {
		t.Fatalf("rate limited: %v", err)
	}
}
