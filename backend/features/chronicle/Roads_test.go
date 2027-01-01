package chronicle_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// road reads what memory entries say: through the Chronicle service, its
// memory, its search table or the query of the entries themselves.
var road = regexp.MustCompile(`chronicleservice\.(GetArgs|ListArgs|BibleArgs|MemoryEntriesArgs)\{|chronicle\.Visible(To)?\(|chronicle/store/entrystore"|SourceID: *"chronicle"`)

// asks is how a road finds out what is switched off where it is used.
var asks = regexp.MustCompile(`chronicle\.(ActiveOnly|SwitchedOff)\(`)

// roads are the files that read memory entries, outside the Chronicle
// service, its storage and its REST routes, and why each may: roadAsks for
// one whose package takes out what is switched off in the workspace before a
// model is given any, else why no model is given what it reads.
const roadAsks = "asks"

var roads = map[string]string{
	"chronicle/entries/commands.go": roadAsks,
	"chronicle/entries/follow.go":   "writes what a command decided, for no model; its previews name entries read by own, which asks",
	"chronicle/entries/revision.go": "answers a digest of what a person's own screen lists, and no model may ask it",
	"knowledge/about.go":            roadAsks,
	"chronicle/nodes/Bible.go":      roadAsks,
	"chronicle/tools/Contribute.go": roadAsks,
	"manuscript/story/story.go":     roadAsks, // Load is a person's, ForAI a model's
	"manuscript/story/queries.go":   roadAsks,
	"manuscript/story/mapentry.go":  "writes the entries of maps and looks, for no model",
	"wiring/things.go":              roadAsks,
	"wiring/gamelore.go":            "gives game/lore its bible, whose tools ask (TestLoreSwitchedOff there)",
	"manuscript/story/forget.go":    "deletes a book's entries",
	"takeout/parts/parts.go":        "a person's own download",
}

// Every road from memory to a model asks which entries are off in the
// workspace (forge 16e): a new one is not found until it is named here.
func TestEveryRoadAsks(t *testing.T) {
	root := ".."
	found, asking := map[string]bool{}, map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch rel {
			case "chronicle/services", "chronicle/store", "chronicle/rest", "services":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if road.Match(src) {
			found[rel] = true
		}
		if asks.Match(src) {
			asking[filepath.ToSlash(filepath.Dir(rel))] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for rel := range found {
		switch why, known := roads[rel]; {
		case !known:
			t.Errorf("%s reads memory entries: take out what chronicle.ActiveOnly says is off before a model is given any, then name it in roads", rel)
		case why == roadAsks && !asking[filepath.ToSlash(filepath.Dir(rel))]:
			t.Errorf("%s no longer asks which entries are switched off", rel)
		}
	}
	for rel := range roads {
		if !found[rel] {
			t.Errorf("%s reads no memory entries any more: take it out of roads", rel)
		}
	}
	for _, pkg := range []string{"chronicle/source", "chronicle/steps", "game", "game/lore"} { // those that read them another way
		if !asking[pkg] {
			t.Errorf("%s no longer asks which entries are switched off", pkg)
		}
	}
}
