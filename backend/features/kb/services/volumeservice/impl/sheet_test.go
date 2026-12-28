package impl

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// TestSheetFiles: a spreadsheet is a file of a Volume (forge 80a-4), made
// empty or from content, refused when it is none, and read as tables.
func TestSheetFiles(t *testing.T) {
	base := t.TempDir()
	root := kbservice.TenantRoot(base, 1)
	if err := os.MkdirAll(filepath.Join(root, "v"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &service{root: base, events: volumeservice.NewFileEvents()}
	args := features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}
	path := func(f ...string) kbservice.VolumePath { return *kbservice.NewVolumePath().Folder(f...) }
	if r := s.CreateVolume(volumeservice.CreateVolumeArgs{ServiceArgs: args, Path: path("v")}); r.Common.Code != 200 {
		t.Fatalf("volume: %+v", r.Common)
	}
	make := func(name, content string) features.ServiceResponse {
		return s.CreateFile(volumeservice.CreateFileArgs{ServiceArgs: args, Path: path("v", name), Type: "sheet", Content: content}).Common
	}
	text := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(root, "v", name+".sheet.json"))
		if err != nil {
			t.Fatal(err)
		}
		out, err := volumeservice.TextOf("sheet", raw)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if r := make("empty", ""); r.Code != 200 {
		t.Fatalf("empty: %+v", r)
	}
	if got := text("empty"); strings.Contains(got, "|") {
		t.Errorf("an empty workbook reads %q", got)
	}
	costs := `{"format":1,"sheets":[{"id":"s","name":"Costs","cols":["a","b"],"rows":["1","2"],"cells":{"1":{"a":"Rent","b":1200},"2":{"a":"Twice","b":{"f":"{b.1}*2","v":2400}}}}]}`
	if r := make("costs", costs); r.Code != 200 {
		t.Fatalf("costs: %+v", r)
	}
	if got := text("costs"); !strings.Contains(got, "Costs") || !strings.Contains(got, "2400") {
		t.Errorf("costs read %q", got)
	}
	if r := make("bad", `{"format":1,"sheets":[]}`); r.Code != 400 || r.ErrorCode != "invalid_document" {
		t.Errorf("bad: %+v", r)
	}
	list := s.ListFolder(volumeservice.ListFolderArgs{ServiceArgs: args, Path: path("v")})
	var names []string
	for _, f := range list.Files {
		names = append(names, f.Name+":"+f.Type)
	}
	if strings.Join(names, ",") != "costs:sheet,empty:sheet" {
		t.Errorf("listed %v", names)
	}
}
