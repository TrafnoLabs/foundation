package game_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// Every area can be laid out as its file says, with pieces the server has
func TestPackageLayouts(t *testing.T) {
	t.Run("first-hour", func(t *testing.T) { layouts(t, "first-hour", 3) })
	t.Run("sample", func(t *testing.T) { layouts(t, "sample", 2) })
}

func layouts(t *testing.T, pack string, areas int) {
	p, err := story.Load(os.DirFS("packages/" + pack))
	if err != nil {
		t.Fatal(err)
	}
	laid := 0
	for id, a := range p.Areas {
		if a.Layout == nil {
			continue
		}
		laid++
		set, ok := game.PieceSetOf(a.Layout.PieceSet)
		if !ok {
			t.Fatalf("areas/%s.json: there is no piece set %q", id, a.Layout.PieceSet)
		}
		if set.Interior != a.Inside {
			t.Errorf("areas/%s.json: inside is %v, its piece set's %v", id, a.Inside, set.Interior)
		}
		placed := map[string]game.Placement{}
		for i, pc := range a.Layout.Pieces {
			pl := game.Placement{ID: fmt.Sprint(i), Piece: pc.Piece, X: pc.X, Z: pc.Z, Rot: pc.Rot}
			if why := game.Fit(set, a.Layout.Width, a.Layout.Depth, placed, pl); why != "" {
				t.Errorf("areas/%s.json: %s", id, why)
			}
			placed[pl.ID] = pl
		}
	}
	if laid != areas {
		t.Errorf("%d areas are laid out", laid)
	}
}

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
	written(t, dir)
}

// The sample, a small story of invented people, uses each kind of scene once
func TestSamplePackage(t *testing.T) {
	dir := os.DirFS("packages/sample")
	p, err := story.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, s := range p.Scenes {
		kinds[s.Kind]++
	}
	if len(kinds) != 4 || len(p.StepIDs()) != 13 {
		t.Fatalf("scenes %v, steps %v", kinds, p.StepIDs())
	}
	for kind, n := range kinds {
		if n != 1 {
			t.Errorf("%d scenes of the kind %s", n, kind)
		}
	}
	written(t, dir)
}

func written(t *testing.T, dir fs.FS) {
	err := fs.WalkDir(dir, ".", func(name string, e fs.DirEntry, err error) error {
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
