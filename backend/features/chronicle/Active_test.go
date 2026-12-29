package chronicle

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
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
	add := func(id, parent, tenant uint64, scope string) {
		if err := gdb.Create(&Entry{Model: db.Model{ID: id}, Tenanted: db.Tenanted{TenantID: tenant}, Title: "e", Fields: "{}", ParentID: parent, Scope: scope, Status: StatusActive}).Error; err != nil {
			t.Fatal(err)
		}
	}
	const novel = "project:novel"
	add(1, 0, 1, "")
	add(2, 1, 1, "")
	add(3, 2, 1, "")
	add(4, 2, 1, "")
	add(5, 0, 1, "")
	add(10, 0, 1, novel)
	add(11, 10, 1, novel)
	add(12, 0, 1, novel)
	add(13, 0, 1, "project:other")
	add(20, 0, features.GlobalTenantID, "")
	add(21, 20, features.GlobalTenantID, "")
	add(30, 0, 9, "") // another tenant's
	add(31, 1, 9, "")
	add(40, 41, 1, "") // a circle, which nothing should make
	add(41, 40, 1, "")

	on, off := true, false
	for name, c := range map[string]struct {
		entries  map[uint64]bool
		projects map[string]bool
		want     []uint64
	}{
		"nothing said":                     {},
		"only on":                          {entries: map[uint64]bool{1: on}, projects: map[string]bool{novel: on}},
		"an entry and all under it":        {entries: map[uint64]bool{1: off}, want: []uint64{1, 2, 3, 4}},
		"but what is on again":             {entries: map[uint64]bool{1: off, 2: on, 4: off}, want: []uint64{1, 4}},
		"a story bible":                    {projects: map[string]bool{novel: off}, want: []uint64{10, 11, 12}},
		"one branch of it on":              {projects: map[string]bool{novel: off}, entries: map[uint64]bool{10: on}, want: []uint64{12}},
		"one of it off, the bible on":      {projects: map[string]bool{novel: on}, entries: map[uint64]bool{11: off}, want: []uint64{11}},
		"what is shared with every tenant": {entries: map[uint64]bool{20: off}, want: []uint64{20, 21}},
		"another tenant's":                 {entries: map[uint64]bool{30: off}},
		"one that is gone":                 {entries: map[uint64]bool{99: off}},
		"a circle":                         {entries: map[uint64]bool{40: off}, want: []uint64{40, 41}},
	} {
		got, err := OffIn(t.Context(), gdb, 1, Switches{Entries: c.entries, Projects: c.projects})
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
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
	SetSwitched(func(features.ServiceArgs) (map[uint64]bool, error) { return nil, errors.New("down") })
	if got, err := ActiveOnly(in, list); err == nil || got != nil {
		t.Errorf("when it cannot be told: %v %v", got, err)
	}
}
