package kblive

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

func TestFiles(t *testing.T) {
	base := t.TempDir()
	root := kbservice.TenantRoot(base, 1)
	old := time.Now().Add(-time.Hour)
	n := 0
	write := func(name, text string) {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		n++
		_ = os.Chtimes(file, old.Add(time.Duration(n)*time.Second), old.Add(time.Duration(n)*time.Second))
	}
	write("home/"+volumeservice.MarkerFile, `{"id":"1"}`)
	write("code/"+volumeservice.MarkerFile, `{"id":"2","mirror":{"connection":"c","ref":"main"}}`)
	write("home/Budget.sheet.json", "{}")
	write("home/money/Rent.pdf", "%PDF-")
	write("home/pages/123.doc.json", "{}")
	write("home/pages/Notes.doc.json", "{}")
	write("home/picture.png", "")
	write("loose/Outside.md", "")
	write("code/README.md", "")
	args := features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}
	list := func(p filesParams) string {
		var out []string
		for _, f := range filesOf(args, base, p).Files {
			out = append(out, f.Path)
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		p    filesParams
		want string
	}{
		{filesParams{}, "home/pages/Notes.doc.json home/money/Rent.pdf home/Budget.sheet.json"},
		{filesParams{Kind: "sheet"}, "home/Budget.sheet.json"},
		{filesParams{Search: "MONEY rent"}, "home/money/Rent.pdf"},
		{filesParams{Search: "readme"}, "code/README.md"},
		{filesParams{Kind: "markdown", Paths: []string{"code/README.md", "home/Gone.md", "../x.md"}}, "code/README.md"},
	} {
		if got := list(c.p); got != c.want {
			t.Errorf("%+v lists %q, want %q", c.p, got, c.want)
		}
	}
	f := filesOf(args, base, filesParams{Kind: "pdf"}).Files[0]
	if f.Name != "Rent" || f.Library != "home" || f.Folder != "money" || f.Size != 5 || !f.Writes {
		t.Errorf("Rent.pdf is %+v", f)
	}
	for i := range MostFiles + 1 {
		write(fmt.Sprintf("home/many/N%d.md", i), "")
	}
	got := filesOf(args, base, filesParams{Paths: []string{"home/Budget.sheet.json"}})
	if len(got.Files) != MostFiles+1 || !got.More || got.Files[MostFiles].Name != "Budget" {
		t.Errorf("%d files, more %v", len(got.Files), got.More)
	}
	args.Principal = features.Principal{Kind: features.PrincipalSubmitter, TenantID: features.LocalTenantID}
	if got := list(filesParams{Paths: []string{"home/Budget.sheet.json"}}); got != "" {
		t.Errorf("somebody without a grant is told of %s", got)
	}
}
