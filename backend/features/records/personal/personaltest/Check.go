// Package personaltest checks that every shipped entity type that points at
// people says whether its records go with a deleted person or stay (forge
// 88k-9b).
package personaltest

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/records/personal"
)

// whose are field names that say whose a record is, whatever their type.
var whose = []string{"user", "owner", "person", "by", "author", "recipient", "who", "createdBy", "assignee"}

// Check reads every entity type among the files under root, and fails for
// one that points at a person and is in no personal.Kinds. It gives the
// types it read.
func Check(t *testing.T, reg *extensions.Registry, root string, more ...string) []string {
	t.Helper()
	known := map[string]personal.Kind{}
	for _, k := range personal.Kinds.All(reg) {
		n := 0
		for _, set := range []bool{k.Goes != nil || k.Under != "", k.Stays != ""} {
			if set {
				n++
			}
		}
		if n != 1 || (k.Under == "") != (k.By == "") {
			t.Errorf("%s must either go or stay", k.ID)
		}
		known[k.ID] = k
	}
	var read []string
	files := os.DirFS(root)
	err := fs.WalkDir(files, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".json") || strings.Contains(p, "testdata/") || (path.Base(path.Dir(p)) != "entities" && !slices.Contains(more, p)) {
			return err
		}
		raw, err := fs.ReadFile(files, p)
		if err != nil {
			return err
		}
		var typ struct {
			ID     string
			Fields json.RawMessage
			Access json.RawMessage
		}
		if err := json.Unmarshal(raw, &typ); err != nil {
			t.Errorf("%s: %v", p, err)
			return nil
		}
		if typ.ID == "" {
			typ.ID = strings.TrimSuffix(path.Base(p), ".json")
		}
		read = append(read, typ.ID)
		type field struct {
			ID       string
			Relation *struct{ Entity string }
		}
		fields := map[string]field{}
		var list []field
		if json.Unmarshal(typ.Fields, &fields) != nil {
			if err := json.Unmarshal(typ.Fields, &list); err != nil {
				t.Errorf("%s: %v", p, err)
			}
			for _, f := range list {
				fields[f.ID] = f
			}
		}
		why := ""
		for id, f := range fields {
			if (f.Relation != nil && f.Relation.Entity == "user") || slices.Contains(whose, id) {
				why = "its field " + id
			}
		}
		if why == "" && strings.Contains(string(typ.Access), "principal.user") {
			why = "its access rules"
		}
		if k, ok := known[typ.ID]; ok {
			if k.By != "" {
				if _, there := fields[k.By]; !there {
					t.Errorf("%s has no field %s, which is to say what it is under", typ.ID, k.By)
				}
			}
			return nil
		}
		if why != "" {
			t.Errorf("%s (%s) points at a person, by %s: say in personal.Kinds whether its records go with them or stay", typ.ID, p, why)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return read
}

// None fails for a kind of a source that no type read is.
func None(t *testing.T, reg *extensions.Registry, read []string) {
	t.Helper()
	for _, k := range personal.Kinds.All(reg) {
		if !slices.Contains(read, k.ID) {
			t.Errorf("%s says %s goes or stays, but there is no such type", k.Source, k.ID)
		}
	}
}
