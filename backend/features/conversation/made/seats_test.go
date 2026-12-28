package made_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/conversation/made"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// Without a seat of App Builder a person makes and changes chat modes of
// their own, and no other graph (forge 88j-5).
func TestWithoutSeat(t *testing.T) {
	f := setup(t)
	authz.Contribute(f.reg)
	cognition.ContributeAccess(f.reg)
	conversation.ContributeAccess(f.reg)
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, authz.Models()...); err != nil {
		t.Fatal(err)
	}
	pol := authz.NewPolicy(gdb, f.reg)
	authz.Install(pol)
	authz.SetSeats(func(uint64, uint64, string) string { return "Only App Builder users may do this." })
	authz.SetSeatFree(made.OwnGraphs(func() made.Deps { return f.deps }))
	t.Cleanup(func() { authz.SetSeats(nil); authz.SetSeatFree(nil); authz.Install(nil) })
	for _, u := range []uint64{7, 8} {
		if _, err := pol.Grant(t.Context(), nil, authz.GrantArgs{UserID: u, RoleID: authz.RoleOwner, Resource: "tenant:1"}); err != nil {
			t.Fatal(err)
		}
	}
	r, err := f.tool(ana, "chat.mode.create", map[string]any{"label": "Support answers", "purpose": "Answers customers' questions briefly.", "instructions": "Be brief."})
	if err != nil {
		t.Fatal(err)
	}
	id := r.Content["graph"].(string)
	f.modes(ana, r.Content["seq"].(uint64))
	rename := func(who features.ServiceArgs, graph string) features.ServiceResponse {
		return f.bus.Execute(bus.Request{ServiceArgs: who, ID: fmt.Sprint(features.NewTSID()), Type: "bp.setInfo", Target: graph, Args: json.RawMessage(`{"name":"Renamed"}`)}).Common
	}
	if r := rename(ana, id); r.Code >= 300 {
		t.Errorf("Ana cannot change her own mode's graph: %s", r.Message)
	}
	for who, r := range map[string]features.ServiceResponse{"Ben, Ana's mode": rename(ben, id), "Ana, a built-in": rename(ana, made.TemplateID)} {
		if r.ErrorCode != authz.SeatCode {
			t.Errorf("%s: %d %s %s", who, r.Code, r.ErrorCode, r.Message)
		}
	}
	// A mode over another graph does not make that graph theirs
	add := f.bus.Execute(bus.Request{ServiceArgs: ana, ID: "add-1", Type: "chat.mode.add", Target: made.TemplateID,
		Args: json.RawMessage(`{"label":"Mine","purpose":"Tries to open the template.","graphRef":"` + made.TemplateID + `"}`)})
	if add.Common.Code < 300 {
		f.modes(ana, add.Seq)
	}
	if r := rename(ana, made.TemplateID); r.ErrorCode != authz.SeatCode {
		t.Errorf("a mode over a built-in opened it: %d %s", r.Code, r.Message)
	}
}
