package impl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

// While a workbook is open its writer is asked, with the version the cells
// were named in; the file is left to its saves.
func TestProposeCellsInAnOpenWorkbook(t *testing.T) {
	base := t.TempDir()
	volume := filepath.Join(kbservice.TenantRoot(base, 1), "vol")
	if err := os.MkdirAll(volume, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(volume, volumeservice.MarkerFile), []byte("{}"), 0o644)
	file := filepath.Join(volume, "book.sheet.json")
	_ = os.WriteFile(file, sheet.Empty("s1"), 0o644)
	s := newService(WithRoot(base), WithGracePeriod(time.Hour), WithFileEvents(volumeservice.NewFileEvents()))
	sa := features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}
	path := *kbservice.NewVolumePath().Folder("vol", "book")
	id := s.OpenFile(collabservice.OpenFileArgs{ServiceArgs: sa, Path: path, Type: "sheet"}).FileID
	conn := newFakeConn()
	go s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: sa, FileID: id, Conn: conn})
	conn.expectControl(t, "writer role", func(c control) bool { return c.Op == "role" && c.Writer })
	conn.in <- controlMessage(control{Op: "seeded"})
	conn.expectControl(t, "ready", func(c control) bool { return c.Op == "ready" })

	for _, answer := range []control{{Code: 200}, {Code: 409, Message: "read it again"}} {
		answered := make(chan collabservice.ProposeCellsResponse, 1)
		go func() {
			answered <- s.ProposeCells(collabservice.ProposeCellsArgs{ServiceArgs: sa, Path: path, Version: "v1", Cells: map[string]map[string]sheet.Proposed{
				"s1": {sheet.ProposedKey("1", "2"): {Text: "=A1", From: [2]string{"1", "2"}, By: "The chat", Ask: "7"}},
			}})
		}()
		var asked control
		conn.expectControl(t, "edit", func(c control) bool { asked = c; return c.Op == "edit" })
		if asked.Cells == nil || asked.Cells.Version != "v1" || asked.Cells.Sheets["s1"]["~1.2"].Text != "=A1" {
			raw, _ := json.Marshal(asked)
			t.Fatalf("asked %s", raw)
		}
		conn.in <- controlMessage(control{Op: "edited", ID: asked.ID, Code: answer.Code, Message: answer.Message})
		resp := <-answered
		if int(resp.Common.Code) != answer.Code || resp.Live != (answer.Code == 200) || resp.Common.Message != answer.Message {
			t.Errorf("answered %+v", resp)
		}
	}
}
