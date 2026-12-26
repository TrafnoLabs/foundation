package story_test

import (
	"bytes"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// A game taken apart into its parts and put together again is the same
// game, and each part written as a file is the file it came from.
func TestFiles(t *testing.T) {
	for _, pack := range []string{"sample", "first-hour", "blank"} {
		dir := os.DirFS("../packages/" + pack)
		whole, err := story.Load(dir)
		if err != nil {
			t.Fatal(pack, err)
		}
		g, parts, err := story.Files(dir)
		if err != nil {
			t.Fatal(pack, err)
		}
		again, err := story.Build(g, parts)
		if err != nil {
			t.Fatal(pack, err)
		}
		if !reflect.DeepEqual(whole, again) {
			t.Errorf("%s: put together again it is another game", pack)
		}
		files := 1 // game.json
		for _, p := range parts {
			k, _ := story.KindOf(p.Kind)
			was, err := fs.ReadFile(dir, k.Path(p.ID))
			if err != nil {
				t.Fatal(err)
			}
			now, err := story.Write(p.Value)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(was, now) {
				t.Errorf("%s/%s is written as\n%s", pack, k.Path(p.ID), now)
			}
			files++
		}
		_ = fs.WalkDir(dir, ".", func(_ string, e fs.DirEntry, _ error) error {
			if !e.IsDir() {
				files--
			}
			return nil
		})
		if files != 0 {
			t.Errorf("%s: %d files are no part of it", pack, -files)
		}
	}
}

func TestReadFile(t *testing.T) {
	for _, c := range []struct{ kind, id, raw, wrong string }{
		{"item", "mint", `{"title":"Mint","id":"mint","mends":false}`, ""},
		{"item", "mint", `{"id":"sage","title":"Mint"}`, "it must be its file's name"},
		{"item", "a-b", `{"id":"a-b","title":"Mint"}`, "cannot be an id"},
		{"line", "../up", `{"id":"../up"}`, "cannot be an id"},
		{"item", "mint", `{"id":"mint","tilte":"Mint"}`, "unknown field"},
		{"item", "mint", `{"id":"mint","title":7}`, "items/mint.json"},
		{"item", "mint", `{"id":"mint"} {}`, "more than one value"},
	} {
		k, _ := story.KindOf(c.kind)
		got, err := k.Read(c.id, []byte(c.raw))
		if c.wrong == "" {
			if err != nil || string(got) != `{"id":"mint","title":"Mint"}` {
				t.Errorf("%s: %s, %v", c.raw, got, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), c.wrong) {
			t.Errorf("%s: %v", c.raw, err)
		}
	}
	k, _ := story.KindOf("dialogue")
	if want := "{id: string, title: string, description: string, speaker: string, for?: string, when?: string, reaches?: string, start: string, nodes: {<id>: {text: string, choices: [{text: string, next?: string, end?: true}]}}}"; k.Fields() != want {
		t.Errorf("a dialogue's fields: %s", k.Fields())
	}
	for _, k := range story.Kinds {
		if k.Title == "" || k.Description == "" || len(k.Fields()) < 10 {
			t.Errorf("%s does not say what it is", k.ID)
		}
	}
}
