package archive

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if ChildRequested() {
		ServeChild()
	}
	os.Exit(m.Run())
}

func zipped(t *testing.T, files ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		w, err := z.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(files[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func readers(t *testing.T) map[string]Reader {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return map[string]Reader{"in process": InProcess, "child": ChildReader(exe)}
}

func TestRead(t *testing.T) {
	raw := zipped(t, "Two Moons/", "", "Two Moons/Part One/1.docx", "one", "Two Moons/Pärt/2.TXT", "two\nlines", "map.png", "png",
		"__MACOSX/._1.docx", "x", ".DS_Store", "x", "Two Moons/~$1.docx", "x", "../../etc/passwd.txt", "x", "/abs.txt", "x", `win\dows.txt`, "three", "empty.txt", "")
	for name, read := range readers(t) {
		t.Run(name, func(t *testing.T) {
			var got []string
			err := read(context.Background(), raw, []string{".docx", ".txt"}, func(e Entry, b []byte) error {
				got = append(got, e.Path+"="+string(b)+e.Why)
				return nil
			})
			want := "Two Moons/Part One/1.docx=one|Two Moons/Pärt/2.TXT=two\nlines|map.png=kind|win/dows.txt=three|empty.txt="
			if err != nil || strings.Join(got, "|") != want {
				t.Fatalf("%v\n got %q\nwant %q", err, strings.Join(got, "|"), want)
			}
			stop := errors.New("stop")
			if err := read(context.Background(), raw, nil, func(Entry, []byte) error { return stop }); err != stop {
				t.Errorf("stopped: %v", err)
			}
			none := func(Entry, []byte) error { return nil }
			if err := read(context.Background(), []byte("PK\x03\x04 broken"), nil, none); err != ErrNotZip {
				t.Errorf("a broken zip: %v", err)
			}
			if err := read(context.Background(), make([]byte, MaxBytes+1), nil, none); err != ErrTooLarge {
				t.Errorf("a huge zip: %v", err)
			}
		})
	}
}

// A small zip that inflates past the limits is stopped, in the child too.
func TestBomb(t *testing.T) {
	big := strings.Repeat("\x00", MaxFile+10)
	raw := zipped(t, "bomb.txt", big, "after.txt", "still here")
	half := strings.Repeat("\x00", MaxFile)
	many := zipped(t, "a", half, "b", half, "c", half, "d", half, "e", half, "f", half, "g", half)
	for name, read := range readers(t) {
		t.Run(name, func(t *testing.T) {
			var got []string
			err := read(context.Background(), raw, nil, func(e Entry, b []byte) error { got = append(got, e.Path+e.Why); return nil })
			if err != nil || strings.Join(got, " ") != "bomb.txtlarge after.txt" {
				t.Errorf("%v %v", got, err)
			}
			if err := read(context.Background(), many, nil, func(Entry, []byte) error { return nil }); !errors.Is(err, ErrTooLarge) {
				t.Errorf("seven files of the largest size: %v", err)
			}
		})
	}
}
