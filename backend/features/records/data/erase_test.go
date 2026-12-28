package data_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// What an app erases (forge 83b-1) leaves its tenant's stream and the
// projection; the records committed in the same batches stay, a projection
// built anew from the stream is the same, and an erased id can be used
// again.
func TestEraseDeleted(t *testing.T) {
	f := setup(t)
	for _, id := range []string{"line", "found"} {
		f.ok("entity.create", id, map[string]any{"name": id, "owner": "app:purse", "fields": []any{
			map[string]any{"name": "text", "type": "text", "searchable": id == "found"}}})
		f.publish(id, 1)
	}
	row := func(text string) any { return map[string]any{"text": text} }
	ids := map[string]string{}
	f.ok(data.UpsertID, "", map[string]any{"entity": "line", "rows": []any{row("marked first"), row("kept"), row("marked last")}})
	f.settle()
	read := func() map[string]string {
		t.Helper()
		res, err := data.Find(args(), *f.deps, data.Query{Entity: "line"})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, r := range res.Records {
			id := strings.Trim(str(r["_id"]), `"`)
			ids[str(r["text"])] = id
			out[id] = str(r["text"])
		}
		return out
	}
	read()
	f.ok("record.update", ids[`"marked last"`], map[string]any{"entity": "line", "set": row("marked again")})
	for _, text := range []string{`"marked first"`, `"marked last"`} {
		f.ok("record.delete", ids[text], map[string]any{"entity": "line"})
	}
	f.settle()

	app := args()
	app.Principal = features.AppPrincipal(features.LocalTenantID, "purse")
	other := args()
	other.Principal = features.AppPrincipal(features.LocalTenantID, "other")
	for who, a := range map[string]features.ServiceArgs{"a person": args(), "another app": other} {
		if _, err := data.EraseDeleted(a, *f.deps, "line"); err == nil {
			t.Errorf("%s erased an app's records", who)
		}
	}
	if _, err := data.EraseDeleted(app, *f.deps, "found"); err == nil {
		t.Error("records a search index keeps too were erased")
	}
	if n, err := data.EraseDeleted(app, *f.deps, "line"); err != nil || n != 2 {
		t.Fatalf("erased %d: %v", n, err)
	}
	if n, err := data.EraseDeleted(app, *f.deps, "line"); err != nil || n != 0 {
		t.Fatalf("erased %d the second time: %v", n, err)
	}
	stream, err := f.p.Stream(t.Context(), features.LocalTenantID, live.AreaRecords)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := stream.Info(t.Context())
	for seq := info.State.FirstSeq; seq <= info.State.LastSeq; seq++ {
		if m, err := stream.GetMsg(t.Context(), seq); err == nil && bytes.Contains(m.Data, []byte("marked")) {
			t.Errorf("event %d is still there: %s", seq, m.Data)
		}
	}
	want := fmt.Sprint(map[string]string{ids[`"kept"`]: `"kept"`})
	if got := fmt.Sprint(read()); got != want {
		t.Errorf("after erasing: %s, want %s", got, want)
	}
	// Built anew from what is left
	if err := f.p.DropProjector(t.Context(), features.LocalTenantID, live.AreaRecords, data.Projector); err != nil {
		t.Fatal(err)
	}
	f.settle()
	if got := fmt.Sprint(read()); got != want {
		t.Errorf("built anew: %s, want %s", got, want)
	}
	began := time.Now()
	f.ok("record.create", ids[`"marked first"`], map[string]any{"entity": "line", "values": row("new")})
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("making it again waited %s for what was erased", took)
	}
	f.settle()
	if got := read(); got[ids[`"marked first"`]] != `"new"` {
		t.Errorf("made again: %v", got)
	}

	// Many at once do not each wait: a bank's year of lines is made again
	// in one command
	var many []string
	for range 20 {
		many = append(many, fmt.Sprint(features.NewTSID()))
	}
	for _, id := range many {
		f.ok("record.create", id, map[string]any{"entity": "line", "values": row("one of many")})
		f.ok("record.delete", id, map[string]any{"entity": "line"})
	}
	if n, err := data.EraseDeleted(app, *f.deps, "line"); err != nil || n != len(many) {
		t.Fatalf("erased %d of %d: %v", n, len(many), err)
	}
	began = time.Now()
	for _, id := range many {
		f.ok("record.create", id, map[string]any{"entity": "line", "values": row("again")})
	}
	if took := time.Since(began); took > time.Second {
		t.Errorf("making %d again took %s", len(many), took)
	}
}
