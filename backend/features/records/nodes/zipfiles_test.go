package recordsnodes

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"math/rand"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

func zipItem(path string) ZipItem {
	it := ZipItem{Path: path}
	it.File = &struct {
		ID     string      `json:"id"`
		HeldBy data.HeldBy `json:"heldBy"`
	}{ID: path}
	return it
}

func TestZipFiles(t *testing.T) {
	photo := make([]byte, 400<<10) // it does not shrink
	rand.New(rand.NewSource(1)).Read(photo)
	content := func(it ZipItem) ([]byte, string, error) {
		switch it.File.ID {
		case "gone.jpg":
			return nil, "the file is gone", nil
		case "huge.jpg":
			return make([]byte, 2<<20), "", nil
		}
		return photo, "", nil
	}
	const limit = 1 << 20
	kept := map[string][]string{}
	keep := func(name string, body io.Reader) (records.FileRef, error) {
		b, err := io.ReadAll(body)
		if err != nil {
			return records.FileRef{}, err
		}
		if len(b) > limit {
			t.Errorf("%s has %d bytes", name, len(b))
		}
		z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return records.FileRef{}, err
		}
		for _, f := range z.File {
			r, err := f.Open()
			if err != nil {
				return records.FileRef{}, err
			}
			got, err := io.ReadAll(r) // checks its sum
			if err != nil {
				return records.FileRef{}, err
			}
			if strings.HasSuffix(f.Name, ".jpg") && !bytes.Equal(got, photo) {
				t.Errorf("%s came out different", f.Name)
			}
			kept[name] = append(kept[name], f.Name)
		}
		return records.FileRef{ID: name, Name: name}, nil
	}

	refs, problems, err := zipFiles([]ZipItem{{Path: "books/invoices.csv", Text: "Number\n1"}, zipItem("a.jpg"), zipItem("gone.jpg"), zipItem("a.jpg"), zipItem("huge.jpg"), zipItem("b.jpg")}, "books-2026.zip", limit, content, keep)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(kept); got != "map[books-2026-1.zip:[books/invoices.csv a.jpg a (2).jpg] books-2026-2.zip:[b.jpg]]" || len(refs) != 2 {
		t.Errorf("kept %s", got)
	}
	if got := strings.Join(problems, "|"); got != "gone.jpg: the file is gone|huge.jpg: larger than 1 MB" {
		t.Errorf("problems %s", got)
	}
	clear(kept)
	if _, _, err = zipFiles([]ZipItem{{Path: "x.txt", Text: "x"}}, "one", limit, content, keep); err != nil || fmt.Sprint(kept) != "map[one.zip:[x.txt]]" {
		t.Errorf("one: %v %v", kept, err)
	}
}

func TestZipPathStaysInside(t *testing.T) {
	taken := map[string]bool{}
	for in, want := range map[string]string{
		"../../etc/passwd":                "etc/passwd",
		`C:\temp\x.txt`:                   "C temp x.txt",
		"/receipts/Cafe: 3/4 <no>.jpg":    "receipts/Cafe 3/4 no .jpg",
		"":                                "file",
		"a/\x00/..  /b.csv":               "a/b.csv",
		strings.Repeat("é", 200) + ".pdf": strings.Repeat("é", 116) + ".pdf",
	} {
		if got := zipPath(in, taken); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
