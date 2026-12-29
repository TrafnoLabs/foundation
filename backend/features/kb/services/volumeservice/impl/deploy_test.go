package impl

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// A managed Volume (forge 170j-6) holds exactly what its last deploy
// sent, in the global tenant when global, and nobody writes it otherwise.
func TestDeployManagedVolume(t *testing.T) {
	base := t.TempDir()
	events := volumeservice.NewFileEvents()
	var seen []string
	events.Subscribe(func(e volumeservice.FileEvent) { seen = append(seen, e.File) })
	s := &service{root: base, events: events}
	admin := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 1, TenantID: 3}}
	deploy := func(dry bool, files ...string) volumeservice.DeployResponse {
		var fs []volumeservice.ManagedFile
		for i := 0; i < len(files); i += 2 {
			fs = append(fs, volumeservice.ManagedFile{Path: files[i], Text: files[i+1]})
		}
		r := s.Deploy(volumeservice.DeployArgs{ServiceArgs: admin, Name: "axiom-docs", Title: "Axiom Documentation",
			Global: true, Class: dataclass.Public, Files: fs, DryRun: dry})
		if r.Common.Code != 200 {
			t.Fatalf("deploy: %+v", r.Common)
		}
		return r
	}
	dir := volumeservice.ManagedDir(kbservice.TenantRoot(base, features.GlobalTenantID), "axiom-docs")

	// A dry run writes nothing
	if r := deploy(true, "Docs.md", "# Docs", "apps/Tasks.md", "# Tasks"); len(r.Written) != 2 || r.VolumeID != 0 {
		t.Fatalf("dry run: %+v", r)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("a dry run made the Library")
	}

	first := deploy(false, "Docs.md", "# Docs", "apps/Tasks.md", "# Tasks")
	if first.VolumeID == 0 || len(first.Written) != 2 || len(seen) != 2 {
		t.Fatalf("first deploy: %+v, events %v", first, seen)
	}
	marker, ok := volumeservice.ManagedOf(kbservice.TenantRoot(base, features.GlobalTenantID), "axiom-docs")
	if !ok || !marker.Managed.Global || marker.Managed.Version != first.Version || marker.Managed.Files != 2 || marker.Class != dataclass.Public {
		t.Fatalf("marker %+v", marker)
	}

	// The same bundle again changes nothing, whatever its order
	again := deploy(false, "apps/Tasks.md", "# Tasks", "Docs.md", "# Docs")
	if again.Version != first.Version || len(again.Written)+len(again.Removed) != 0 || len(again.Unchanged) != 2 || len(seen) != 2 {
		t.Fatalf("again: %+v", again)
	}

	// A file left out is removed (with its sidecar and emptied folder), a changed one written
	sidecar := filepath.Join(dir, "apps", ".Tasks.md.index.json")
	os.WriteFile(sidecar, []byte("{}"), 0o644)
	third := deploy(false, "Docs.md", "# Docs, changed")
	if third.VolumeID != first.VolumeID || !same(third.Written, "Docs.md") || !same(third.Removed, "apps/Tasks.md") {
		t.Fatalf("third: %+v", third)
	}
	if _, err := os.Stat(filepath.Join(dir, "apps")); err == nil {
		t.Fatal("the emptied folder stayed")
	}

	// Read-only to everyone, the deployer too
	if f := volumeservice.Check(admin, kbservice.TenantRoot(base, features.GlobalTenantID), dir, "write"); f == nil || f.ErrorCode != "volume_read_only" {
		t.Fatalf("a write was allowed: %+v", f)
	}
	if volumeservice.May(admin, kbservice.TenantRoot(base, features.GlobalTenantID), dir, "write") {
		t.Fatal("May allowed a write")
	}

	// Bad bundles are refused before anything is written
	for _, bad := range [][]volumeservice.ManagedFile{
		{{Path: ".volume.json", Text: "{}"}},
		{{Path: "a.b/c.md", Text: ""}},
		{{Path: "notes.txt", Text: ""}},
		{{Path: "../x.md", Text: ""}},
		{{Path: "x.md", Text: "1"}, {Path: "x.md", Text: "2"}},
	} {
		if r := s.Deploy(volumeservice.DeployArgs{ServiceArgs: admin, Name: "axiom-docs", Files: bad}); r.Common.Code != 400 {
			t.Fatalf("%v: %+v", bad, r.Common)
		}
	}
	// A folder that is another Volume is never taken over
	os.MkdirAll(volumeservice.ManagedDir(kbservice.TenantRoot(base, 3), "other"), 0o755)
	if r := s.Deploy(volumeservice.DeployArgs{ServiceArgs: admin, Name: "other", Files: []volumeservice.ManagedFile{{Path: "a.md"}}}); r.Common.Code == 200 {
		t.Fatal("deployed over a plain folder")
	}
	// Not global: the caller's own tenant
	if r := s.Deploy(volumeservice.DeployArgs{ServiceArgs: admin, Name: "handbook", Files: []volumeservice.ManagedFile{{Path: "a.md"}}}); r.Common.Code != 200 {
		t.Fatalf("tenant deploy: %+v", r.Common)
	}
	if _, ok := volumeservice.ManagedOf(kbservice.TenantRoot(base, 3), "handbook"); !ok {
		t.Fatal("the tenant's managed Library is missing")
	}
}

func same(got []string, want ...string) bool {
	sort.Strings(want)
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// What a release ships is put in place once (forge 170j-8): a deploy made by
// hand stays until a release ships something else, and an app's document is
// found by those who may read its Volume.
func TestShipManaged(t *testing.T) {
	base := t.TempDir()
	d := volumeservice.Deploy{Name: "axiom-docs", Title: "Axiom Documentation", Global: true, Apps: map[string]string{"sales": "apps/CRM.md"},
		Files: []volumeservice.ManagedFile{{Path: "apps/CRM.md", Text: "# CRM"}}}
	ship := func(want bool) {
		t.Helper()
		if done, err := volumeservice.ShipManaged(base, 0, nil, d, dataclass.Public); err != nil || done != want {
			t.Fatalf("shipped %v, %v", done, err)
		}
	}
	file := filepath.Join(volumeservice.ManagedDir(kbservice.TenantRoot(base, features.GlobalTenantID), "axiom-docs"), "apps", "CRM.md")
	reads := func(want string) {
		t.Helper()
		if got, _ := os.ReadFile(file); string(got) != want {
			t.Fatalf("the file holds %q, not %q", got, want)
		}
	}
	ship(true)
	ship(false)
	s := &service{root: base, events: volumeservice.NewFileEvents()}
	admin := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 1, TenantID: 3}}
	if r := s.Deploy(volumeservice.DeployArgs{ServiceArgs: admin, Name: d.Name, Title: d.Title, Global: true, Class: dataclass.Public, Apps: d.Apps,
		Files: []volumeservice.ManagedFile{{Path: "apps/CRM.md", Text: "# CRM, by hand"}}}); r.Common.Code != 200 {
		t.Fatalf("deploy: %+v", r.Common)
	}
	ship(false)
	reads("# CRM, by hand")
	d.Files[0].Text = "# CRM, next release"
	ship(true)
	reads("# CRM, next release")

	if m, _ := volumeservice.ManagedOf(kbservice.TenantRoot(base, features.GlobalTenantID), "axiom-docs"); m.Class != dataclass.Public {
		t.Fatalf("class %q", m.Class)
	}
	if p, ok := volumeservice.DocumentOf(admin, base, "sales"); !ok || p != "managed/axiom-docs/apps/CRM.md" {
		t.Fatalf("a member of another tenant finds %q, %v", p, ok)
	}
	if _, ok := volumeservice.DocumentOf(admin, base, "other"); ok {
		t.Fatal("an app without a document has one")
	}
	// A page by its path (forge 099-102)
	if text, ok := volumeservice.PageOf(admin, base, "apps/CRM"); !ok || text != "# CRM, next release" {
		t.Fatalf("the page reads %q, %v", text, ok)
	}
	for _, path := range []string{"apps/Sales", "../axiom-docs/apps/CRM", "/apps/CRM", ""} {
		if _, ok := volumeservice.PageOf(admin, base, path); ok {
			t.Fatalf("there is a page at %q", path)
		}
	}
	guest := admin
	guest.Principal.Guest = true
	if _, ok := volumeservice.PageOf(guest, base, "apps/CRM"); ok {
		t.Fatal("a guest reads the page")
	}
	if _, ok := volumeservice.DocumentOf(guest, base, "sales"); ok {
		t.Fatal("a guest finds it")
	}
	// One of a single tenant is that tenant's alone
	ops := volumeservice.Deploy{Name: "operations", Apps: map[string]string{"infraops": "I.md"}, Files: []volumeservice.ManagedFile{{Path: "I.md", Text: "# I"}}}
	if _, err := volumeservice.ShipManaged(base, 3, nil, ops, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := volumeservice.DocumentOf(admin, base, "infraops"); !ok {
		t.Fatal("its own tenant does not find it")
	}
	other := admin
	other.Principal.TenantID = 4
	if _, ok := volumeservice.DocumentOf(other, base, "infraops"); ok {
		t.Fatal("another tenant finds it")
	}
	ops.Apps["infraops"] = "missing.md"
	if _, err := volumeservice.ShipManaged(base, 3, nil, ops, ""); err == nil {
		t.Fatal("an app's document outside the deploy was taken")
	}
}

// Every tenant lists a global managed Volume's folders by its path (forge
// 170j-10), read only, a guest never; one a release no longer carries goes.
func TestGlobalVolumeListed(t *testing.T) {
	base := t.TempDir()
	d := volumeservice.Deploy{Name: "axiom-docs", Global: true, Files: []volumeservice.ManagedFile{{Path: "crm.md", Text: "# CRM"}, {Path: "crm/roles.md", Text: "# Roles"}}}
	if _, err := volumeservice.ShipManaged(base, 0, nil, d, dataclass.Public); err != nil {
		t.Fatal(err)
	}
	s := &service{root: base, events: volumeservice.NewFileEvents()}
	list := func(p features.Principal, path ...string) volumeservice.ListFolderResponse {
		return s.ListFolder(volumeservice.ListFolderArgs{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: p}, Path: *kbservice.NewVolumePath().Folder(path...)})
	}
	member := features.Principal{Kind: features.PrincipalUser, UserID: 9, TenantID: 7}
	r := list(member, "managed", "axiom-docs")
	if r.Common.Code != 200 || !r.IsVolume || !r.ReadOnly || len(r.Files) != 1 || len(r.Folders) != 1 {
		t.Fatalf("listed %+v", r)
	}
	if r := list(member, "managed", "axiom-docs", "crm"); len(r.Files) != 1 || r.Files[0].Name != "roles" || !r.ReadOnly {
		t.Fatalf("the folder: %+v", r)
	}
	guest := member
	guest.Guest = true
	if r := list(guest, "managed", "axiom-docs"); r.Common.Code != 404 {
		t.Fatalf("a guest: %+v", r)
	}

	// Retired: a shipped one with its files, never one deployed by hand
	own := volumeservice.Deploy{Name: "axiom-operations", Files: d.Files}
	if _, err := volumeservice.ShipManaged(base, 3, nil, own, dataclass.Internal); err != nil {
		t.Fatal(err)
	}
	gone := 0
	events := volumeservice.NewFileEvents()
	events.Subscribe(func(volumeservice.FileEvent) { gone++ })
	for _, want := range []bool{true, false} {
		if done, err := volumeservice.RetireManaged(base, 3, events, own.Name); err != nil || done != want {
			t.Fatalf("retired %v, %v", done, err)
		}
	}
	if _, err := os.Stat(volumeservice.ManagedDir(kbservice.TenantRoot(base, 3), own.Name)); err == nil || gone != 2 {
		t.Fatalf("still there, or %d files announced", gone)
	}
	own.Name = "handbook"
	if _, err := volumeservice.DeployManaged(kbservice.TenantRoot(base, 3), nil, own); err != nil {
		t.Fatal(err)
	}
	if done, _ := volumeservice.RetireManaged(base, 3, events, own.Name); done {
		t.Fatal("a Library deployed by hand was removed")
	}
}

// A managed Volume holds the pictures its pages show (forge 170j-11): sent
// ahead in batches or by hash when it has them, read by every member and by
// nobody else, and never listed or indexed as files.
func TestManagedPictures(t *testing.T) {
	base := t.TempDir()
	events := volumeservice.NewFileEvents()
	var seen []string
	events.Subscribe(func(e volumeservice.FileEvent) { seen = append(seen, filepath.Base(e.File)) })
	s := &service{root: base, events: events}
	admin := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 1, TenantID: 3}}
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	page := volumeservice.ManagedFile{Path: "crm.md", Text: "# CRM\n\n![The board](board.png)"}
	named := volumeservice.ManagedFile{Path: "board.png", Hash: volumeservice.PictureHash(png)}
	sent := volumeservice.ManagedFile{Path: "board.png", Data: png}
	deploy := func(add, dry bool, files ...volumeservice.ManagedFile) volumeservice.DeployResponse {
		return s.Deploy(volumeservice.DeployArgs{ServiceArgs: admin, Name: "axiom-docs", Title: "Axiom Documentation", Global: true, Files: files, Add: add, DryRun: dry})
	}
	if r := deploy(false, true, page, named); r.Common.Code != 200 || !same(r.Written, "board.png", "crm.md") {
		t.Fatalf("dry run: %+v", r)
	}
	if r := deploy(false, false, page, named); r.Common.Code != 409 || r.Common.ErrorCode != "pictures_missing" {
		t.Fatalf("a picture nobody sent: %+v", r.Common)
	}
	if r := deploy(true, false, sent); r.Common.Code != 200 || !same(r.Written, "board.png") {
		t.Fatalf("sent ahead: %+v", r)
	}
	first := deploy(false, false, page, named)
	if first.Common.Code != 200 || !same(first.Written, "crm.md") || !same(first.Unchanged, "board.png") || !same(seen, "crm.md") {
		t.Fatalf("the deploy: %+v, events %v", first, seen)
	}
	if again := deploy(false, false, page, sent); again.Version != first.Version || len(again.Written) != 0 {
		t.Fatalf("a picture by its bytes is the same as by its hash: %+v", again)
	}
	// Adding takes nothing away
	if r := deploy(true, false, sent); len(r.Removed) != 0 {
		t.Fatalf("adding removed %v", r.Removed)
	}
	if m, _ := volumeservice.ManagedOf(kbservice.TenantRoot(base, features.GlobalTenantID), "axiom-docs"); m.Managed.Version != first.Version {
		t.Fatal("adding changed the version")
	}

	read := func(p features.Principal, path string) volumeservice.ReadPictureResponse {
		return s.ReadPicture(volumeservice.ReadPictureArgs{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: p}, Path: path})
	}
	member := features.Principal{Kind: features.PrincipalUser, UserID: 9, TenantID: 7}
	if r := read(member, "managed/axiom-docs/board.png"); r.Common.Code != 200 || r.Type != "image/png" || len(r.Data) != len(png) {
		t.Fatalf("a member of another tenant: %+v", r.Common)
	}
	guest := member
	guest.Guest = true
	if r := read(guest, "managed/axiom-docs/board.png"); r.Common.Code == 200 {
		t.Fatal("a guest read it outside a space")
	}
	if r := read(features.AnonymousPrincipal(), "managed/axiom-docs/board.png"); r.Common.Code == 200 {
		t.Fatal("nobody read it")
	}
	for _, bad := range []string{"managed/axiom-docs/crm.md", "managed/axiom-docs/.volume.json", "managed/axiom-docs/../axiom-docs/board.png", "managed/axiom-docs/none.png", "board.png", "", "/etc/x.png"} {
		if r := read(member, bad); r.Common.Code == 200 {
			t.Errorf("%q was read", bad)
		}
	}
	// What is no picture is refused, whatever its name
	for _, f := range []volumeservice.ManagedFile{{Path: "a.png", Data: []byte("<svg onload=alert(1)>")}, {Path: "a.svg", Data: png}, {Path: "a.png"}} {
		if r := deploy(false, false, page, f); r.Common.Code != 400 {
			t.Errorf("%s went through: %+v", f.Path, r.Common)
		}
	}
	// A picture no page's deploy names any more goes
	if r := deploy(false, false, page); !same(r.Removed, "board.png") || !same(seen, "crm.md") {
		t.Fatalf("%+v, events %v", r, seen)
	}
}
