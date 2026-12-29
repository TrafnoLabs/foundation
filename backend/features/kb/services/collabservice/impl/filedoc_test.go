package impl

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// pageLike is a FileDocument that lets in user 7 only (a docs page shared
// with them), read-only.
type pageLike struct{ file string }

func (p pageLike) Key() string                               { return "page:1" }
func (p pageLike) Name() string                              { return "page 1" }
func (p pageLike) File() string                              { return p.file }
func (p pageLike) FileType() string                          { return "document" }
func (p pageLike) Load(features.ServiceArgs) (string, error) { return "", nil }
func (p pageLike) Save(features.ServiceArgs, string) error   { return nil }
func (p pageLike) Access(args features.ServiceArgs) (bool, *features.ServiceResponse) {
	if args.Principal.UserID == 7 {
		return true, nil
	}
	return false, args.Fail(http.StatusForbidden, log.Code("forbidden").Errorf("not shared with you"))
}

// A file opened as a page and as a file is one room, which lets in whom
// either way lets in (forge 35a-3).
func TestFileDocumentSharesTheFileRoom(t *testing.T) {
	base := t.TempDir()
	root := kbservice.TenantRoot(base, 1)
	_ = os.MkdirAll(root, 0o755)
	volume := filepath.Join(root, "vol")
	file := filepath.Join(volume, "page.doc.json")
	_ = os.MkdirAll(volume, 0o755)
	_ = os.WriteFile(filepath.Join(volume, volumeservice.MarkerFile), []byte("{}"), 0o644)
	_ = os.WriteFile(file, []byte(`{"format":1,"doc":{"type":"doc","content":[]}}`), 0o644)
	kinds := func(kind string) (collabservice.DocumentKind, bool) {
		return collabservice.DocumentKind{Open: func(args features.ServiceArgs, _ json.RawMessage) (collabservice.Document, *features.ServiceResponse) {
			return pageLike{file: file}, nil
		}}, kind == "page"
	}
	s := newService(WithRoot(base), WithGracePeriod(time.Hour), WithFileEvents(volumeservice.NewFileEvents()), WithDocumentKinds(kinds))
	guest := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: features.LocalTenantID}}
	byPage := s.OpenDoc(collabservice.OpenDocArgs{ServiceArgs: guest, Kind: "page", Ref: json.RawMessage(`{}`)})
	if byPage.Common.Code != 200 || !byPage.ReadOnly {
		t.Fatalf("OpenDoc: %+v read-only %v", byPage.Common, byPage.ReadOnly)
	}
	local := features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}
	byFile := s.OpenFile(collabservice.OpenFileArgs{ServiceArgs: local, Path: *kbservice.NewVolumePath().Folder("vol", "page"), Type: "document"})
	if byFile.Common.Code != 200 || byFile.FileID != byPage.FileID {
		t.Fatalf("OpenFile gave room %d, the page's is %d (%+v)", byFile.FileID, byPage.FileID, byFile.Common)
	}
	// (no policy is installed here, so the Volume lets in every user;
	// docs/app's TestPageRoom checks the page's own rule)
	r := s.room(byPage.FileID)
	if _, failed := r.check(features.ServiceArgs{Ctx: context.Background(), Principal: features.AnonymousPrincipal()}); failed == nil {
		t.Errorf("an anonymous caller was let in")
	}
	if ro, failed := r.check(local); failed != nil || ro {
		t.Errorf("a Library writer: read-only %v, %+v", ro, failed)
	}
	// opened again as a page, the room does not add the page's access twice
	_ = s.OpenDoc(collabservice.OpenDocArgs{ServiceArgs: guest, Kind: "page", Ref: json.RawMessage(`{}`)})
	if n := len(r.access); n != 2 {
		t.Errorf("the room has %d ways in, want 2", n)
	}
}

// suggester is pageLike whose user 7 may suggest (a Commenter, 35b-3).
type suggester struct{ pageLike }

func (suggester) SuggestOnly(args features.ServiceArgs) bool { return args.Principal.UserID == 7 }

// A suggest-only connection's edits are relayed and its saves kept while
// they hold only suggestions; one holding more resets the room and drops
// it with 403 suggestions_only (forge 35b-3).
func TestSuggestOnlySaves(t *testing.T) {
	base := t.TempDir()
	root := kbservice.TenantRoot(base, 1)
	_ = os.MkdirAll(root, 0o755)
	volume := filepath.Join(root, "vol")
	file := filepath.Join(volume, "page.doc.json")
	_ = os.MkdirAll(volume, 0o755)
	_ = os.WriteFile(filepath.Join(volume, volumeservice.MarkerFile), []byte("{}"), 0o644)
	plain := `{"format":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"The fox"}]}]}}`
	_ = os.WriteFile(file, []byte(plain), 0o644)
	kinds := func(kind string) (collabservice.DocumentKind, bool) {
		return collabservice.DocumentKind{Open: func(args features.ServiceArgs, _ json.RawMessage) (collabservice.Document, *features.ServiceResponse) {
			return suggester{pageLike{file: file}}, nil
		}}, kind == "page"
	}
	s := newService(WithRoot(base), WithGracePeriod(time.Hour), WithFileEvents(volumeservice.NewFileEvents()), WithDocumentKinds(kinds))
	commenter := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: features.LocalTenantID}}
	open := s.OpenDoc(collabservice.OpenDocArgs{ServiceArgs: commenter, Kind: "page", Ref: json.RawMessage(`{}`)})
	if open.Common.Code != 200 || !open.ReadOnly || !open.SuggestOnly {
		t.Fatalf("OpenDoc: %+v read-only %v suggest-only %v", open.Common, open.ReadOnly, open.SuggestOnly)
	}
	conn := newFakeConn()
	done := make(chan collabservice.CollaborateResponse, 1)
	go func() {
		done <- s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: commenter, FileID: open.FileID, Conn: conn})
	}()
	conn.expectControl(t, "writer role with seed", func(c control) bool { return c.Op == "role" && c.Writer && c.Seed != nil })
	conn.in <- syncMessage(syncUpdate, []byte{1, 2, 3})
	conn.in <- controlMessage(control{Op: "seeded"})
	conn.expectControl(t, "ready", func(c control) bool { return c.Op == "ready" })

	suggested := `{"format":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"The "},{"type":"text","text":"quick ","marks":[{"type":"insertion","attrs":{"author":"7","id":"s1"}}]},{"type":"text","text":"fox"}]}]}}`
	conn.in <- syncMessage(syncUpdate, []byte{4})
	conn.in <- controlMessage(control{Op: "save", Markdown: suggested})
	conn.expectControl(t, "saved", func(c control) bool { return c.Op == "saved" && c.Code == 200 })
	if got, _ := os.ReadFile(file); !json.Valid(got) || !strings.Contains(string(got), "insertion") {
		t.Fatalf("the suggestion was not saved: %s", got)
	}

	conn.in <- syncMessage(syncUpdate, []byte{5})
	conn.in <- controlMessage(control{Op: "save", Markdown: strings.Replace(plain, "The fox", "A cat", 1)})
	select {
	case resp := <-done:
		if resp.Common.Code != http.StatusForbidden || resp.Common.ErrorCode != "suggestions_only" {
			t.Fatalf("dropped with %+v", resp.Common)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a save of more than suggestions was not refused")
	}
	if got, _ := os.ReadFile(file); strings.Contains(string(got), "cat") {
		t.Fatalf("the edit was saved: %s", got)
	}
	if s.room(open.FileID) != nil {
		t.Error("the room was not reset")
	}
}
