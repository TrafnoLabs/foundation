package impl

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// Two tenants make a Volume of one name, each in its own root (forge
// 68s-1), and never see the other's.
func TestVolumesPerTenant(t *testing.T) {
	base := t.TempDir()
	events := volumeservice.NewFileEvents()
	var seen []string
	events.Subscribe(func(e volumeservice.FileEvent) { seen = append(seen, e.File) })
	s := &service{root: base, events: events}
	as := func(tenant uint64) features.ServiceArgs {
		return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: tenant}}
	}
	path := func(f ...string) kbservice.VolumePath { return *kbservice.NewVolumePath().Folder(f...) }
	for _, tenant := range []uint64{5, 9} {
		if r := s.MakeFolder(volumeservice.MakeFolderArgs{ServiceArgs: as(tenant), Path: path("handbook")}); r.Common.Code != 200 {
			t.Fatalf("tenant %d's folder: %+v", tenant, r.Common)
		}
		if r := s.CreateVolume(volumeservice.CreateVolumeArgs{ServiceArgs: as(tenant), Path: path("handbook")}); r.Common.Code != 200 {
			t.Fatalf("tenant %d's Library: %+v", tenant, r.Common)
		}
	}
	if r := s.CreateFile(volumeservice.CreateFileArgs{ServiceArgs: as(5), Path: path("handbook", "secret"), Type: "markdown", Content: "five"}); r.Common.Code != 200 {
		t.Fatalf("a file: %+v", r.Common)
	}
	if _, err := os.Stat(filepath.Join(kbservice.TenantRoot(base, 5), "handbook", "secret.md")); err != nil {
		t.Fatal("the file is not in tenant 5's root")
	}
	if len(seen) != 1 || !kbservice.Within(kbservice.TenantRoot(base, 5), seen[0]) {
		t.Fatalf("file events %v", seen)
	}
	list := s.ListFolder(volumeservice.ListFolderArgs{ServiceArgs: as(9), Path: path("handbook")})
	if list.Common.Code != 200 || len(list.Files) != 0 {
		t.Fatalf("tenant 9 sees tenant 5's file: %+v", list)
	}
	a, _ := volumeservice.ReadMarker(filepath.Join(kbservice.TenantRoot(base, 5), "handbook"))
	b, _ := volumeservice.ReadMarker(filepath.Join(kbservice.TenantRoot(base, 9), "handbook"))
	if a.ID == 0 || a.ID == b.ID {
		t.Fatalf("Library ids %d %d", a.ID, b.ID)
	}
	// A tenant with no Volumes lists nothing
	if r := s.ListFolder(volumeservice.ListFolderArgs{ServiceArgs: as(12)}); r.Common.Code != 200 || len(r.Folders) != 0 {
		t.Fatalf("an empty tenant: %+v", r)
	}
}
