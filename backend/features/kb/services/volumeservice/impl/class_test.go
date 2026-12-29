package impl

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// A Volume is internal until classified (forge 64f-2); its class covers
// its folders and shows in listings.
func TestVolumeClass(t *testing.T) {
	base := t.TempDir()
	root := kbservice.TenantRoot(base, 1)
	_ = os.MkdirAll(root, 0o755)
	s := &service{root: base, events: volumeservice.NewFileEvents()}
	args := features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}
	path := func(f ...string) kbservice.VolumePath { return *kbservice.NewVolumePath().Folder(f...) }
	if err := os.MkdirAll(filepath.Join(root, "deals", "acme"), 0o755); err != nil {
		t.Fatal(err)
	}
	if r := s.CreateVolume(volumeservice.CreateVolumeArgs{ServiceArgs: args, Path: path("deals")}); r.Common.Code != 200 {
		t.Fatalf("volume: %+v", r.Common)
	}
	inner := filepath.Join(root, "deals", "acme")
	if c := volumeservice.ClassOf(root, inner); c != dataclass.Internal {
		t.Fatalf("default class %q", c)
	}
	if r := s.SetClass(volumeservice.SetClassArgs{ServiceArgs: args, Path: path("deals"), Class: "secret"}); r.Common.Code != 400 {
		t.Fatalf("unknown class: %+v", r.Common)
	}
	if r := s.SetClass(volumeservice.SetClassArgs{ServiceArgs: args, Path: path("deals", "acme"), Class: dataclass.MNPI}); r.Common.Code != 400 {
		t.Fatalf("a folder is no Library: %+v", r.Common)
	}
	if r := s.SetClass(volumeservice.SetClassArgs{ServiceArgs: args, Path: path("deals"), Class: dataclass.MNPI}); r.Common.Code != 200 {
		t.Fatalf("set: %+v", r.Common)
	}
	marker, err := volumeservice.ReadMarker(filepath.Join(root, "deals"))
	if err != nil || marker.Class != dataclass.MNPI || marker.ID == 0 {
		t.Fatalf("marker %+v %v", marker, err)
	}
	if c := volumeservice.ClassOf(root, inner); c != dataclass.MNPI {
		t.Fatalf("class %q", c)
	}
	list := s.ListFolder(volumeservice.ListFolderArgs{ServiceArgs: args})
	if len(list.Folders) != 1 || list.Folders[0].Class != dataclass.MNPI {
		t.Fatalf("listing %+v", list.Folders)
	}
	if in := s.ListFolder(volumeservice.ListFolderArgs{ServiceArgs: args, Path: path("deals", "acme")}); in.Class != dataclass.MNPI {
		t.Fatalf("inside %+v", in)
	}
	// Back to the default, which is not written
	s.SetClass(volumeservice.SetClassArgs{ServiceArgs: args, Path: path("deals"), Class: dataclass.Internal})
	if marker, _ := volumeservice.ReadMarker(filepath.Join(root, "deals")); marker.Class != "" {
		t.Fatalf("default written: %+v", marker)
	}
}

// Closing a Volume to AI (forge 81c-1) takes volume.write, keeps its class,
// makes what it holds the class no model reads, and has the index look at
// every file again without a page being saved.
func TestSetClosed(t *testing.T) {
	base := t.TempDir()
	root := kbservice.TenantRoot(base, 1)
	_ = os.MkdirAll(filepath.Join(root, "book", "pages"), 0o755)
	events := volumeservice.NewFileEvents()
	var seen []volumeservice.FileEvent
	events.Subscribe(func(e volumeservice.FileEvent) { seen = append(seen, e) })
	s := &service{root: base, events: events}
	args := features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}
	path := *kbservice.NewVolumePath().Folder("book")
	made := s.CreateVolume(volumeservice.CreateVolumeArgs{ServiceArgs: args, Path: path})
	s.SetClass(volumeservice.SetClassArgs{ServiceArgs: args, Path: path, Class: dataclass.Confidential})
	if err := os.WriteFile(filepath.Join(root, "book", "pages", "1.md"), []byte("Once"), 0o644); err != nil {
		t.Fatal(err)
	}
	closed := func(to bool, who features.ServiceArgs) volumeservice.SetClosedResponse {
		return s.SetClosed(volumeservice.SetClosedArgs{ServiceArgs: who, VolumeID: made.VolumeID, Closed: to})
	}
	if r := closed(true, features.ServiceArgs{Ctx: args.Ctx, Principal: features.AnonymousPrincipal()}); r.Common.Code < 400 {
		t.Fatalf("anyone may close it: %+v", r)
	}
	if r := closed(true, args); r.Common.Code != 200 || !r.Changed {
		t.Fatalf("close: %+v", r)
	}
	if r := closed(true, args); r.Common.Code != 200 || r.Changed {
		t.Fatalf("close twice: %+v", r)
	}
	inner := filepath.Join(root, "book", "pages")
	if c := volumeservice.ClassOf(root, inner); c != dataclass.Closed || !volumeservice.ClosedToAI(root, inner) {
		t.Fatalf("class %q", c)
	}
	if ids := volumeservice.ClosedVolumes(root); !ids[made.VolumeID] || len(ids) != 1 {
		t.Fatalf("closed Libraries %v", ids)
	}
	if l := s.ListFolder(volumeservice.ListFolderArgs{ServiceArgs: args}); !l.Folders[0].Closed || l.Folders[0].Class != dataclass.Confidential {
		t.Fatalf("listing %+v", l.Folders)
	}
	if l := s.ListFolder(volumeservice.ListFolderArgs{ServiceArgs: args, Path: path}); !l.Closed || l.Class != dataclass.Confidential {
		t.Fatalf("inside %+v", l)
	}
	if len(seen) != 1 || seen[0].Op != volumeservice.FileAgain || filepath.Base(seen[0].File) != "1.md" {
		t.Fatalf("events %+v", seen)
	}
	if r := closed(false, args); r.Common.Code != 200 || volumeservice.ClassOf(root, inner) != dataclass.Confidential || volumeservice.ClosedVolumes(root) != nil {
		t.Fatalf("open: %+v, %q", r, volumeservice.ClassOf(root, inner))
	}
	if r := s.SetClosed(volumeservice.SetClosedArgs{ServiceArgs: args, VolumeID: 5, Closed: true}); r.Common.Code != 404 {
		t.Fatalf("no such Library: %+v", r.Common)
	}
}
