package impl

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// A file renamed while somebody types in it is saved under its new name
// alone, and one deleted is not brought back by a save (forge 89n).
func TestRenameAndDeleteAnOpenFile(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(kbservice.TenantRoot(base, 1), "home")
	_ = os.MkdirAll(filepath.Join(dir, "pages"), 0o755)
	for name, text := range map[string]string{volumeservice.MarkerFile: "{}", "Plan.md": "one", "Taken.md": "mine", "pages/123.doc.json": "{}"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bus := volumeservice.NewFileEvents()
	var ops []volumeservice.FileOp
	bus.Subscribe(func(e volumeservice.FileEvent) { ops = append(ops, e.Op) })
	s := newService(WithRoot(base), WithGracePeriod(time.Hour), WithFileEvents(bus))
	as := features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}
	at := func(names ...string) kbservice.VolumePath {
		return *kbservice.NewVolumePath().Folder(append([]string{"home"}, names...)...)
	}
	open := func(name string) collabservice.OpenFileResponse {
		return s.OpenFile(collabservice.OpenFileArgs{ServiceArgs: as, Path: at(name), Type: "markdown"})
	}
	rename := func(sa features.ServiceArgs, name, to string) collabservice.RenameFileResponse {
		return s.RenameFile(collabservice.RenameFileArgs{ServiceArgs: sa, Path: at(name), Type: "markdown", Name: to})
	}
	held := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "none"
		}
		return string(raw)
	}

	id := open("Plan").FileID
	conn, left := newFakeConn(), make(chan collabservice.CollaborateResponse, 1)
	go func() { left <- s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: as, FileID: id, Conn: conn}) }()
	conn.expectControl(t, "the writer's role", func(c control) bool { return c.Op == "role" && c.Writer })
	conn.in <- syncMessage(syncUpdate, []byte("seed"))
	conn.in <- controlMessage(control{Op: "seeded"})

	stranger := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalSubmitter, TenantID: features.LocalTenantID}}
	if r := rename(stranger, "Plan", "Theirs"); r.Common.Code != http.StatusForbidden {
		t.Fatalf("a stranger renamed it: %+v", r.Common)
	}
	if r := rename(as, "Plan", "Taken"); r.Common.ErrorCode != "file_exists" || held("Taken.md") != "mine" {
		t.Fatalf("a taken name: %+v", r.Common)
	}
	if r := rename(as, "Plan", "?"); r.Common.ErrorCode != "invalid_name" {
		t.Fatalf("no name: %+v", r.Common)
	}
	if r := rename(as, "Plan", "Plan v1.2.md"); r.Common.Code != 200 || r.Name != "Plan v1-2" {
		t.Fatalf("rename: %+v %q", r.Common, r.Name)
	}
	conn.expectControl(t, "the new name", func(c control) bool { return c.Op == "renamed" && c.Name == "Plan v1-2" })
	conn.in <- syncMessage(syncUpdate, []byte("more"))
	conn.in <- controlMessage(control{Op: "save", Markdown: "two"})
	conn.expectControl(t, "saved", func(c control) bool { return c.Op == "saved" && c.Code == 200 })
	if held("Plan v1-2.md") != "two" || held("Plan.md") != "none" {
		t.Fatalf("saved to %q and %q", held("Plan v1-2.md"), held("Plan.md"))
	}
	if again := open("Plan v1-2"); again.FileID != id {
		t.Fatalf("the new name opens another room: %+v", again)
	}

	r := s.room(id)
	if d := s.DeleteFile(collabservice.DeleteFileArgs{ServiceArgs: as, Path: at("Plan v1-2"), Type: "markdown"}); d.Common.Code != 200 {
		t.Fatalf("delete: %+v", d.Common)
	}
	select {
	case resp := <-left:
		if resp.Common.Code != http.StatusGone || resp.Common.ErrorCode != "file_deleted" {
			t.Fatalf("left with %+v", resp.Common)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("still in a deleted file")
	}
	if err := r.doc.save(as, "three"); err == nil || held("Plan v1-2.md") != "none" {
		t.Fatalf("a save brought it back: %v", err)
	}
	if d := s.DeleteFile(collabservice.DeleteFileArgs{ServiceArgs: as, Path: at("pages", "123"), Type: "document"}); d.Common.ErrorCode != "docs_page" {
		t.Fatalf("a page of Docs: %+v", d.Common)
	}
	if want := []volumeservice.FileOp{volumeservice.FileMoved, volumeservice.FileChanged, volumeservice.FileDeleted}; len(ops) != 3 || ops[0] != want[0] || ops[1] != want[1] || ops[2] != want[2] {
		t.Fatalf("told %v, want %v", ops, want)
	}
}
