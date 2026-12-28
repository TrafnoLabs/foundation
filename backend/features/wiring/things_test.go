package wiring

import (
	"os"
	"path/filepath"
	"testing"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass/things"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	kbtools "github.com/SgtFlame/foundation/backend/features/kb/tools"
)

// A file open in its viewer (forge 84c-1) is told to the chat, but for one in
// a Volume closed to AI.
func TestAClosedVolumesFileIsNotTold(t *testing.T) {
	base := t.TempDir()
	root := kbservice.TenantRoot(base, 1)
	for name, marker := range map[string]string{"Books": `{"id":"11","closed":true}`, "Handbook": `{"id":"12"}`} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, ".volume.json"), []byte(marker), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := &Env{KB: &kbtools.Deps{Root: base}}
	args := foundation.ServiceArgs{Ctx: t.Context(), Principal: foundation.LocalPrincipal()}
	got := ClosedThings(env, args, []things.Thing{
		{Type: "file", ID: "Books/Draft.pdf", Path: "/Books/Draft.pdf"},
		{Type: "file", ID: "Handbook/Lease.pdf", Path: "/Handbook/Lease.pdf"},
	})
	if !got[0] || got[1] {
		t.Errorf("closed: %v, want the first alone", got)
	}
}
