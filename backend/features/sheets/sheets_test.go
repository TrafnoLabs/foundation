package sheets

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

type feed struct {
	live.Feed
	ctx  context.Context
	p    features.Principal
	sent chan any
}

func (f feed) Args() features.ServiceArgs         { return features.ServiceArgs{Ctx: f.ctx, Principal: f.p} }
func (f feed) Context() context.Context           { return f.ctx }
func (f feed) Snapshot(data any, _ live.Position) { f.sent <- data }

func tablesOf(t *testing.T, reg *extensions.Registry, tenant uint64) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	f := feed{ctx: ctx, p: features.Principal{Kind: features.PrincipalUser, TenantID: tenant, UserID: 7}, sent: make(chan any, 1)}
	for _, q := range live.Queries.All(reg) {
		if q.ID == Query {
			go func() { _ = q.Run(f) }()
		}
	}
	raw, _ := json.Marshal(<-f.sent)
	var got struct{ Tables []Kind }
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, k := range got.Tables {
		ids = append(ids, k.ID)
	}
	return ids
}

func TestTablesAreThoseOfTheTenantsApps(t *testing.T) {
	reg := extensions.NewRegistry()
	Contribute(reg)
	Tables.Register(reg, Table{Descriptor: extensions.Descriptor{ID: "money.plan", Order: 1}, Title: "Plan", Query: "money.sheet", App: "money"})
	Tables.Register(reg, Table{Descriptor: extensions.Descriptor{ID: "people", Order: 2}, Title: "People", Query: "people.sheet"})
	authz.SetApps(func(tenant uint64, app string) bool { return tenant == 5 && app == "money" })
	t.Cleanup(func() { authz.SetApps(nil) })
	if got := tablesOf(t, reg, 5); len(got) != 2 || got[0] != "money.plan" {
		t.Errorf("a tenant with the app is offered %v", got)
	}
	if got := tablesOf(t, reg, 6); len(got) != 1 || got[0] != "people" {
		t.Errorf("a tenant without it is offered %v", got)
	}
}

func TestSame(t *testing.T) {
	for _, c := range []struct {
		a, b any
		same bool
	}{
		{"1200", "1200.00", true}, {1200.0, "1200", true}, {json.Number("0.10"), "0.1", true},
		{nil, "", true}, {nil, nil, true}, {"Rent", " Rent ", true}, {true, true, true},
		{nil, "0", false}, {"1200", "1200.01", false}, {"Rent", "rent", false}, {true, "true", false}, {false, nil, false}, {true, 1, false},
	} {
		if Same(c.a, c.b) != c.same || Same(c.b, c.a) != c.same {
			t.Errorf("%#v and %#v: want %v", c.a, c.b, c.same)
		}
	}
}

func TestCheck(t *testing.T) {
	good := func() Data {
		return Data{Columns: []Column{{ID: "what", Name: "What"}, {ID: "jan", Name: "Jan", Type: "number", Editable: true}},
			Rows: []Row{{ID: "rent", Cells: map[string]Cell{"what": {V: "Rent"}, "jan": {V: "1200.00", K: Changed, Base: "1100.00"}}}, {ID: "add", Kind: New, Needs: []string{"what"}, Cells: map[string]Cell{}}}}
	}
	if err := good().Check(); err != nil {
		t.Fatal(err)
	}
	for name, spoil := range map[string]func(*Data){
		"an id with a dot":  func(d *Data) { d.Rows[0].ID = "a.b" },
		"the head's id":     func(d *Data) { d.Rows[0].ID = "_head" },
		"a row twice":       func(d *Data) { d.Rows[1].ID = "rent" },
		"a column twice":    func(d *Data) { d.Columns[1].ID = "what" },
		"no such column":    func(d *Data) { d.Rows[0].Cells["feb"] = Cell{V: 1} },
		"needs no column":   func(d *Data) { d.Rows[1].Needs = []string{"feb"} },
		"no such kind":      func(d *Data) { d.Rows[0].Kind = "sum" },
		"a list for a cell": func(d *Data) { d.Rows[0].Cells["jan"] = Cell{V: []string{"a"}} },
		"no columns":        func(d *Data) { d.Columns = nil },
	} {
		d := good()
		spoil(&d)
		if d.Check() == nil {
			t.Errorf("%s passes", name)
		}
	}
}

// The schema given to commands is one, and takes what a sheet sends.
func TestWriteSchema(t *testing.T) {
	var s map[string]any
	if err := json.Unmarshal([]byte(`{"type":"object","properties":{"budget":{"type":"string"},`+WriteSchema+`}}`), &s); err != nil {
		t.Fatal(err)
	}
	var w Write
	if err := json.Unmarshal([]byte(`{"changes":[{"row":"rent","column":"jan","value":null,"seen":"1200.00"}],"add":[{"key":"k","row":"add","cells":{"what":"Water"}}],"remove":["gas"],"restore":["oil"]}`), &w); err != nil || len(w.Changes) != 1 || w.Add[0].Cells["what"] != "Water" {
		t.Fatalf("%+v %v", w, err)
	}
	if ChangePath(3) != "changes.3" || AddPath(0, "") != "add.0" || AddPath(1, "what") != "add.1.cells.what" || RemovePath(2) != "remove.2" {
		t.Error("the paths are not those the browser reads")
	}
}
