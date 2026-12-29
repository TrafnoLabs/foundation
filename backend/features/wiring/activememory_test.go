package wiring

import (
	"encoding/json"
	"path/filepath"
	"testing"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	chronicleimpl "github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice/impl"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/workspace"
)

// What a person switches off in a workspace (forge 16e) is off in work asked
// for there, with all under it, and nowhere else.
func TestSwitchedOffInAWorkspace(t *testing.T) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, chronicle.Models()...); err != nil {
		t.Fatal(err)
	}
	ana := foundation.ServiceArgs{Ctx: t.Context(), Principal: foundation.Principal{Kind: foundation.PrincipalUser, UserID: 7, TenantID: 1}}
	var entries []chronicle.Entry
	for i, parent := range []uint64{0, 51, 0} {
		e := chronicle.Entry{Model: db.Model{ID: uint64(51 + i)}, Tenanted: db.TenantOf(ana.Principal), Owned: db.OwnedBy(ana.Principal), Title: "e", Fields: "{}", ParentID: parent, Status: chronicle.StatusActive}
		if err := gdb.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
		entries = append(entries, e)
	}

	reg := extensions.NewRegistry()
	conns := connections.Deps{}
	env := &Env{ConnectionDeps: &conns}
	workspace.ContributeAccess(reg)
	workspace.Contribute(reg, func() workspace.Deps { return workspace.Deps{Store: conns.Projections, Bus: conns.Bus} })
	svc := chronicleimpl.CreateService(chronicleimpl.WithDB(gdb))
	env.Chronicle = func() chronicleservice.Service { return svc }
	chronicle.SetSwitched(func(args foundation.ServiceArgs) (map[uint64]bool, error) { return switchedOff(env, args) })
	defer chronicle.SetSwitched(nil)
	in := func(id string) foundation.ServiceArgs {
		args := ana
		args.Meta.Workspace = foundation.WorkspaceRef{UserID: 7, ID: id}
		return args
	}
	if got, err := chronicle.ActiveOnly(in("spring"), entries); err == nil || len(got) != 0 {
		t.Errorf("before the workspaces can be read: %v %v", got, err)
	}

	conns.Projections = project.New(natsd.StartTest(t).JS(), reg)
	defer conns.Projections.Close()
	conns.Bus = bus.New(conns.Projections)
	target := "spring"
	do := func(id, typ string, args map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(args)
		if res := conns.Bus.Execute(bus.Request{ServiceArgs: ana, ID: id, Type: typ, Target: target, Args: raw}); res.Common.Code >= 300 {
			t.Fatalf("%s: %s", typ, res.Common.Message)
		}
		if err := conns.Projections.Settle(t.Context(), 1, workspace.Projector); err != nil {
			t.Fatal(err)
		}
	}
	do("1", "workspace.create", map[string]any{"name": "Spring"})
	w, ok := workspace.Get(ana, conns.Projections, "spring")
	if !ok {
		t.Fatal("no workspace")
	}
	do("2", "workspace.update", map[string]any{"version": w.Version, "context": map[string]any{workspace.KindChronicleActive: map[string]bool{"51": false}}})
	if got, err := chronicle.ActiveOnly(in("spring"), entries); err != nil || len(got) != 1 || got[0].ID != 53 {
		t.Errorf("in the workspace: %v %v", got, err)
	}
	for _, id := range []string{"default", ""} {
		if got, err := chronicle.ActiveOnly(in(id), entries); err != nil || len(got) != 3 {
			t.Errorf("in %q: %v %v", id, got, err)
		}
	}

	// A program they connected (forge 77g) follows their Default workspace
	program := ana
	program.Ctx = dataclass.ForModel(ana.Ctx)
	if got, err := chronicle.ActiveOnly(program, entries); err != nil || len(got) != 3 {
		t.Errorf("for a program, nothing off in Default: %v %v", got, err)
	}
	target = workspace.DefaultID
	if fail := workspace.EnsureDefault(ana, conns.Bus); fail != nil {
		t.Fatal(fail.Message)
	}
	if err := conns.Projections.Settle(t.Context(), 1, workspace.Projector); err != nil {
		t.Fatal(err)
	}
	if w, ok = workspace.Get(ana, conns.Projections, workspace.DefaultID); !ok {
		t.Fatal("no Default workspace")
	}
	do("3", "workspace.update", map[string]any{"version": w.Version, "context": map[string]any{workspace.KindChronicleActive: map[string]bool{"53": false}}})
	if got, err := chronicle.ActiveOnly(program, entries); err != nil || len(got) != 2 || got[1].ID != 52 {
		t.Errorf("for a program: %v %v", got, err)
	}
	if got, err := chronicle.ActiveOnly(ana, entries); err != nil || len(got) != 3 {
		t.Errorf("for the person: %v %v", got, err)
	}
}
