package chronicletools

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

type entries struct {
	chronicleservice.Service
	changed int
}

func (e *entries) Get(a chronicleservice.GetArgs) chronicleservice.GetResponse {
	return chronicleservice.GetResponse{Common: features.OK(), Entry: chronicle.Entry{Model: db.Model{ID: a.ID}, Title: "Ada", ParentID: 8, Fields: "{}"},
		Links: []chronicle.EntryLink{{FromID: a.ID, ToID: 9}, {FromID: 10, ToID: a.ID}}}
}

func (e *entries) Change(a chronicleservice.ChangeArgs) chronicleservice.EntryResponse {
	e.changed++
	return chronicleservice.EntryResponse{Common: features.OK()}
}

// The tools neither read nor change an entry switched off in the workspace,
// nor name one beside another (forge 16e).
func TestSwitchedOff(t *testing.T) {
	reg := extensions.NewRegistry()
	reg.Declare(tools.Tools)
	svc := &entries{}
	Contribute(reg, func() Deps { return Deps{Entries: svc} })
	chronicle.SetSwitched(func(features.ServiceArgs) (map[uint64]bool, error) {
		return map[uint64]bool{7: true, 8: true, 9: true}, nil
	})
	defer chronicle.SetSwitched(nil)
	run := func(tool string, args map[string]any) (tools.Result, error) {
		t.Helper()
		raw, _ := json.Marshal(args)
		all := tools.Tools.All(reg)
		i := slices.IndexFunc(all, func(x tools.Tool) bool { return x.ID == tool })
		return all[i].Run(tools.Call{Args: raw, ServiceArgs: features.ServiceArgs{Ctx: t.Context(), Principal: features.LocalPrincipal(),
			Meta: features.Meta{Workspace: features.WorkspaceRef{UserID: 1, ID: "w"}}}})
	}
	for _, tool := range []string{"chronicle.getEntry", "chronicle.updateEntry"} {
		if r, err := run(tool, map[string]any{"id": "7", "title": "Other"}); !errors.Is(err, ErrSwitchedOff) || r.Content != nil || strings.Contains(err.Error(), "Ada") {
			t.Errorf("%s: %+v %v", tool, r, err)
		}
	}
	if svc.changed != 0 {
		t.Error("one switched off was changed")
	}
	r, err := run("chronicle.getEntry", map[string]any{"id": strconv.Itoa(6)})
	if err != nil || r.Content["parentId"] != nil || !slices.Equal(r.Content["related"].([]string), []string{"10"}) {
		t.Errorf("one that is on: %+v %v", r.Content, err)
	}
}
