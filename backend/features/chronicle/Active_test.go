package chronicle

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/db"
)

// What a workspace switches off (forge 16e) is an entry with all under it,
// but for what is switched on again there; and a story bible the same way.
func TestOffIn(t *testing.T) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, Models()...); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("testdata/switches.json") // the browser's isOn passes the same cases
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Entries []struct {
			ID     uint64 `json:"id,string"`
			Parent uint64 `json:"parent,string"`
			Tenant uint64 `json:"tenant"`
			Scope  string `json:"scope"`
		} `json:"entries"`
		Cases []struct {
			Name     string          `json:"name"`
			Switches map[string]bool `json:"switches"`
			Off      []string        `json:"off"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	for _, e := range table.Entries {
		if err := gdb.Create(&Entry{Model: db.Model{ID: e.ID}, Tenanted: db.Tenanted{TenantID: cmp.Or(e.Tenant, 1)}, Title: "e", Fields: "{}", ParentID: e.Parent, Scope: e.Scope, Status: StatusActive}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range table.Cases {
		s := Switches{Entries: map[uint64]bool{}, Projects: map[string]bool{}}
		for id, on := range c.Switches {
			if n, err := strconv.ParseUint(id, 10, 64); err == nil {
				s.Entries[n] = on
			} else {
				s.Projects[id] = on
			}
		}
		got, err := OffIn(t.Context(), gdb, 1, s)
		var ids []string
		for _, id := range got {
			ids = append(ids, strconv.FormatUint(id, 10))
		}
		if err != nil || !slices.Equal(ids, c.Off) {
			t.Errorf("%s: %v %v, want %v", c.Name, ids, err, c.Off)
		}
	}
}

// ActiveOnly only takes entries away, and gives none when it cannot tell.
func TestActiveOnly(t *testing.T) {
	t.Cleanup(func() { SetSwitched(nil) })
	list := []Entry{{Model: db.Model{ID: 1}}, {Model: db.Model{ID: 2}}}
	in := features.ServiceArgs{Principal: features.LocalPrincipal(), Meta: features.Meta{Workspace: features.WorkspaceRef{UserID: 1, ID: "w"}}}
	if got, err := ActiveOnly(in, list); err != nil || len(got) != 2 {
		t.Errorf("with nothing set: %v %v", got, err)
	}
	SetSwitched(func(features.ServiceArgs) (map[uint64]bool, error) { return map[uint64]bool{1: true, 7: true}, nil })
	if got, err := ActiveOnly(in, list); err != nil || len(got) != 1 || got[0].ID != 2 || list[0].ID != 1 {
		t.Errorf("one off: %v %v", got, err)
	}
	if got, err := ActiveOnly(features.ServiceArgs{Principal: features.LocalPrincipal()}, list); err != nil || len(got) != 2 {
		t.Errorf("asked for in no workspace: %v %v", got, err)
	}
	// A connected program's is the person's Default workspace; an agent of
	// the tenant's has none
	var in2 features.WorkspaceRef
	SetSwitched(func(args features.ServiceArgs) (map[uint64]bool, error) {
		in2 = args.Meta.Workspace
		return map[uint64]bool{1: true}, nil
	})
	program := features.ServiceArgs{Ctx: dataclass.ForModel(t.Context()), Principal: features.LocalPrincipal()}
	if got, err := ActiveOnly(program, list); err != nil || len(got) != 1 || in2 != (features.WorkspaceRef{UserID: program.Principal.UserID, ID: features.DefaultWorkspace}) {
		t.Errorf("for a connected program: %v %v in %v", got, err, in2)
	}
	SetSwitched(func(features.ServiceArgs) (map[uint64]bool, error) { return nil, errors.New("down") })
	if got, err := ActiveOnly(in, list); err == nil || got != nil {
		t.Errorf("when it cannot be told: %v %v", got, err)
	}
}
