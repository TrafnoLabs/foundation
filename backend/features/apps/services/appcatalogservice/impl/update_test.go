package impl

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// TestUpdateBringsLibraries: an app's new definitions may name what only the
// newest libraries have, and nobody can update those by themselves, so
// updating or installing an app updates the libraries it needs first, an app
// whose libraries alone are behind shows the update, and a library no
// installed app needs has its own (forge 099-080).
func TestUpdateBringsLibraries(t *testing.T) {
	ctx := context.Background()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(authz.Models(), catalog.Models())...); err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry()
	var got, took []string
	var refuse error // what Took answers
	for _, p := range []catalog.Package{
		{Descriptor: extensions.Descriptor{ID: "people"}, Kind: catalog.KindLibrary, Digest: "2"},
		{Descriptor: extensions.Descriptor{ID: "base"}, Kind: catalog.KindLibrary, Digest: "2"},
		{Descriptor: extensions.Descriptor{ID: "crm"}, Kind: catalog.KindLibrary, Digest: "2", Requires: []string{"base"}},
		{Descriptor: extensions.Descriptor{ID: "tasks"}, Kind: catalog.KindLibrary, Digest: "1"},
		{Descriptor: extensions.Descriptor{ID: "agents"}, Kind: catalog.KindApp, Digest: "2"},
		{Descriptor: extensions.Descriptor{ID: "mail"}, Kind: catalog.KindApp, Digest: "2", Requires: []string{"tasks", "agents", "crm"}},
		{Descriptor: extensions.Descriptor{ID: "sales"}, Kind: catalog.KindApp, Digest: "1", Requires: []string{"crm"}},
		{Descriptor: extensions.Descriptor{ID: "shop"}, Kind: catalog.KindApp, Digest: "2", Requires: []string{"crm"}},
		{Descriptor: extensions.Descriptor{ID: "board"}, Kind: catalog.KindApp, Digest: "1", Requires: []string{"tasks"}},
	} {
		p.Install = func(features.ServiceArgs, uint64) error { got = append(got, p.ID); return nil }
		p.Took = func(as features.ServiceArgs, tenant uint64) error {
			took = append(took, fmt.Sprintf("%s in %d", p.ID, tenant))
			return refuse
		}
		catalog.Packages.Register(reg, p)
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(10)}
	here := map[string]apps.Install{}
	start := func() {
		got = nil
		for _, id := range []string{"people", "base", "crm", "tasks", "agents", "mail", "sales", "board"} {
			here[id] = apps.Install{App: id, Status: apps.InstallInstalled, Version: apps.Version{Version: 1}}
			if err := copied(gdb, id, 10, "1"); err != nil {
				t.Fatal(err)
			}
		}
	}
	deps := Deps{Projections: fakeStore{10: here}, Registry: reg, Tenant: func(context.Context, uint64) (bool, error) { return true, nil }}
	s := New(WithDB(gdb), WithDeps(func() Deps { return deps }))
	waiting := func() []string {
		r := s.List(appcatalogservice.ListArgs{ServiceArgs: args, TenantID: 10})
		if r.Common.Code >= 300 {
			t.Fatalf("list: %+v", r.Common)
		}
		out := []string{}
		for _, i := range r.Apps {
			if i.Update {
				out = append(out, i.App)
			}
		}
		slices.Sort(out)
		return out
	}
	install := func(app string, update bool, want ...string) {
		t.Helper()
		start()
		r := s.Install(appcatalogservice.InstallArgs{ServiceArgs: args, App: app, TenantID: 10, Update: update})
		if r.Common.Code >= 300 || !slices.Equal(got, want) || !slices.Equal(r.Installed, want) {
			t.Fatalf("%s (update %v) put in %v, answered %v %+v; want %v", app, update, got, r.Installed, r.Common, want)
		}
	}

	start()
	if w := waiting(); !slices.Equal(w, []string{"agents", "mail", "people", "sales"}) {
		t.Fatalf("updates wait for %v", w)
	}
	install("mail", true, "base", "crm", "mail")
	if w := waiting(); !slices.Equal(w, []string{"agents", "people"}) {
		t.Fatalf("after mail's update, updates wait for %v", w)
	}
	install("sales", true, "base", "crm", "sales")
	install("people", true, "people")

	// A library the server's start put in has no recorded digest: it is
	// taken with the application over it, once (forge 97a-1)
	start()
	if err := gdb.Where("app_id = ?", "tasks").Delete(&catalog.Copy{}).Error; err != nil {
		t.Fatal(err)
	}
	if w := waiting(); !slices.Contains(w, "board") || slices.Contains(w, "tasks") {
		t.Fatalf("over a library of unknown age, updates wait for %v", w)
	}
	got = nil
	if r := s.Install(appcatalogservice.InstallArgs{ServiceArgs: args, App: "board", TenantID: 10, Update: true}); r.Common.Code >= 300 || !slices.Equal(got, []string{"tasks", "board"}) {
		t.Fatalf("board put in %v: %+v", got, r.Common)
	}
	if w := waiting(); slices.Contains(w, "board") {
		t.Fatalf("board still waits: %v", w)
	}
	if err := gdb.Create(&catalog.Offer{AppID: "shop", Audience: catalog.OfferAll}).Error; err != nil {
		t.Fatal(err)
	}
	install("shop", false, "base", "crm", "shop")
	if r := s.Install(appcatalogservice.InstallArgs{ServiceArgs: args, App: "people", TenantID: 10}); r.Common.ErrorCode != "app_included" {
		t.Fatalf("installed a library by itself: %+v", r.Common)
	}

	// What comes with an application beside its parts follows each update,
	// and an update it fails in waits to be made again (forge 97b-1)
	start()
	took, refuse = nil, errors.New("not now")
	if r := s.Install(appcatalogservice.InstallArgs{ServiceArgs: args, App: "sales", TenantID: 10, Update: true}); r.Common.Code < 300 || !slices.Equal(took, []string{"base in 10"}) {
		t.Fatalf("took %v: %+v", took, r.Common)
	}
	if w := waiting(); !slices.Contains(w, "sales") {
		t.Fatalf("a failed update does not wait: %v", w)
	}
	refuse, got, took = nil, nil, nil
	if r := s.Install(appcatalogservice.InstallArgs{ServiceArgs: args, App: "sales", TenantID: 10, Update: true}); r.Common.Code >= 300 || !slices.Equal(took, []string{"base in 10", "crm in 10", "sales in 10"}) {
		t.Fatalf("took %v: %+v", took, r.Common)
	}
}
