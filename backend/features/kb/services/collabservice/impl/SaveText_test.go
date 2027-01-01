package impl

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

func TestSaveText(t *testing.T) {
	base := t.TempDir()
	root := kbservice.TenantRoot(base, 1)
	_ = os.MkdirAll(root, 0o755)
	volume := filepath.Join(root, "vol")
	file := filepath.Join(volume, "note.md")
	if err := os.MkdirAll(volume, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(volume, volumeservice.MarkerFile), []byte("{}"), 0o644)
	_ = os.WriteFile(file, []byte("one two three"), 0o644)
	s := newService(WithRoot(base), WithGracePeriod(time.Hour), WithFileEvents(volumeservice.NewFileEvents()))
	sa := features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}
	save := func(text, was string) collabservice.SaveTextResponse {
		return s.SaveText(collabservice.SaveTextArgs{ServiceArgs: sa, Path: *kbservice.NewVolumePath().Folder("vol", "note"), Text: text, Was: collabservice.TextVersion(was)})
	}

	// As it was last seen, it is replaced; changed since, it stays
	if resp := save("new", "one two three"); resp.Common.Code != 200 || !resp.Saved || resp.Version != collabservice.TextVersion("new") {
		t.Fatalf("SaveText = %+v", resp)
	}
	if resp := save("newer", "one two three"); resp.Common.Code != 200 || resp.Saved || resp.Version != collabservice.TextVersion("new") {
		t.Fatalf("over a change: %+v", resp)
	}
	if content, _ := os.ReadFile(file); string(content) != "new" {
		t.Fatalf("file holds %q", content)
	}
	if resp := s.SaveText(collabservice.SaveTextArgs{ServiceArgs: sa, Path: *kbservice.NewVolumePath().Folder("vol", "none"), Text: "x"}); resp.Common.Code != 404 {
		t.Fatalf("a file that is not there: %+v", resp)
	}

	// Open, the writer puts the whole text in its place
	id := s.OpenFile(collabservice.OpenFileArgs{ServiceArgs: sa, Path: *kbservice.NewVolumePath().Folder("vol", "note"), Type: "markdown"}).FileID
	conn := newFakeConn()
	go s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: sa, FileID: id, Conn: conn})
	conn.expectControl(t, "writer role", func(c control) bool { return c.Op == "role" && c.Writer })
	conn.in <- controlMessage(control{Op: "seeded"})
	conn.expectControl(t, "ready", func(c control) bool { return c.Op == "ready" })
	if resp := save("newest", "older"); resp.Common.Code != 200 || resp.Saved || resp.Version != collabservice.TextVersion("new") {
		t.Fatalf("open, over a change: %+v", resp)
	}
	answered := make(chan collabservice.SaveTextResponse, 1)
	go func() { answered <- save("newest", "new") }()
	var asked control
	conn.expectControl(t, "edit", func(c control) bool { asked = c; return c.Op == "edit" })
	if len(asked.Edits) != 1 || asked.Edits[0] != (collabservice.Edit{Find: "new", Replace: "newest"}) {
		t.Fatalf("edit sent = %+v", asked)
	}
	conn.in <- controlMessage(control{Op: "edited", ID: asked.ID, Code: 200})
	if resp := <-answered; resp.Common.Code != 200 || !resp.Saved || !resp.Live {
		t.Fatalf("live SaveText = %+v", resp)
	}
}
