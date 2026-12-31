package impl

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// Every tenant has its own root (forge 68s-1): one tenant opens its own
// file of a name another tenant also has, and a room's id lets no one of
// another tenant in.
func TestRoomsStayInTheirTenant(t *testing.T) {
	base := t.TempDir()
	for _, tenant := range []uint64{5, 9} {
		volume := filepath.Join(kbservice.TenantRoot(base, tenant), "handbook")
		if err := os.MkdirAll(volume, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(volume, volumeservice.MarkerFile), []byte(`{"id":"`+map[uint64]string{5: "55", 9: "99"}[tenant]+`"}`), 0o644)
		_ = os.WriteFile(filepath.Join(volume, "intro.md"), []byte(map[uint64]string{5: "five", 9: "nine"}[tenant]), 0o644)
	}
	s := newService(WithRoot(base), WithGracePeriod(time.Hour), WithFileEvents(volumeservice.NewFileEvents()))
	as := func(tenant uint64) features.ServiceArgs {
		return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: tenant}}
	}
	path := *kbservice.NewVolumePath().Folder("handbook", "intro")
	five := s.OpenFile(collabservice.OpenFileArgs{ServiceArgs: as(5), Path: path, Type: "markdown"})
	nine := s.OpenFile(collabservice.OpenFileArgs{ServiceArgs: as(9), Path: path, Type: "markdown"})
	if five.Common.Code != 200 || nine.Common.Code != 200 || five.FileID == nine.FileID {
		t.Fatalf("each tenant's own room: %+v %+v", five, nine)
	}
	if r := s.room(five.FileID); r == nil || !kbservice.Within(kbservice.TenantRoot(base, 5), r.doc.(fileDoc).file()) {
		t.Fatal("tenant 5's room holds another file")
	}
	resp := s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: as(9), FileID: five.FileID, Conn: newFakeConn()})
	if resp.Common.Code != authz.Status {
		t.Fatalf("tenant 9 joined tenant 5's room: %+v", resp.Common)
	}
}

// A member of any tenant opens a global managed Volume's file (forge
// 170j-6) read only, in the one room every tenant shares; a guest does
// not.
func TestGlobalVolumeRooms(t *testing.T) {
	base := t.TempDir()
	if _, err := volumeservice.DeployManaged(kbservice.TenantRoot(base, features.GlobalTenantID), nil, volumeservice.Deploy{
		Name: "axiom-docs", Global: true, Files: []volumeservice.ManagedFile{{Path: "Docs.md", Text: "# Docs"}}}); err != nil {
		t.Fatal(err)
	}
	s := newService(WithRoot(base), WithGracePeriod(time.Hour), WithFileEvents(volumeservice.NewFileEvents()))
	as := func(tenant uint64, guest bool) features.ServiceArgs {
		return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: tenant, Guest: guest}}
	}
	path := *kbservice.NewVolumePath().Folder("managed", "axiom-docs", "Docs")
	five := s.OpenFile(collabservice.OpenFileArgs{ServiceArgs: as(5, false), Path: path, Type: "markdown"})
	nine := s.OpenFile(collabservice.OpenFileArgs{ServiceArgs: as(9, false), Path: path, Type: "markdown"})
	if five.Common.Code != 200 || !five.ReadOnly || nine.FileID != five.FileID {
		t.Fatalf("members' rooms: %+v %+v", five, nine)
	}
	if resp := s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: as(9, true), FileID: five.FileID, Conn: newFakeConn()}); resp.Common.Code != authz.Status {
		t.Fatalf("a guest joined the vault's room: %+v", resp.Common)
	}
	if g := s.OpenFile(collabservice.OpenFileArgs{ServiceArgs: as(5, true), Path: path, Type: "markdown"}); g.Common.Code == 200 {
		t.Fatal("a guest opened the vault outside a space")
	}
}
