package game_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// A package's files are written one way (keys in order, two spaces, a line
// end), so a change to one never touches the rest. The built-in one keeps
// the ids and places saved games know.
func TestPackageFiles(t *testing.T) {
	dir := os.DirFS("packages/first-hour")
	p, err := story.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ids := p.StepIDs(); len(ids) != 43 || ids[0] != "arrive" || ids[42] != "kingscouncil" {
		t.Fatalf("steps %v", ids)
	}
	if got := strings.Join(p.GatheredItems(), " "); got != "lavender mugwort nettle riverstones sage thyme valerian yarrow" {
		t.Fatalf("gathered %s", got)
	}
	err = fs.WalkDir(dir, ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		raw, err := fs.ReadFile(dir, name)
		if err != nil {
			return err
		}
		var v any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&v); err != nil {
			return err
		}
		var want bytes.Buffer
		enc := json.NewEncoder(&want)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(v); err != nil {
			return err
		}
		if !bytes.Equal(raw, want.Bytes()) {
			t.Errorf("%s is not written the package's way", name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
