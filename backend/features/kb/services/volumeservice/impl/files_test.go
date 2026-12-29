package impl

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// pieces is the store of an upload's parts, in memory.
type pieces struct {
	mu    sync.Mutex
	parts map[string]map[int][]byte
}

func (p *pieces) PutPart(_ context.Context, _ uint64, upload string, i int, content []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.parts == nil {
		p.parts = map[string]map[int][]byte{}
	}
	if p.parts[upload] == nil {
		p.parts[upload] = map[int][]byte{}
	}
	p.parts[upload][i] = content
	return nil
}

func (p *pieces) GetPart(_ context.Context, _ uint64, upload string, i int) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if raw, ok := p.parts[upload][i]; ok {
		return raw, nil
	}
	return nil, os.ErrNotExist
}

func (p *pieces) DropParts(_ context.Context, _ uint64, upload string, _ int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.parts, upload)
	return nil
}

// desk is a Volume v in tenant 1 with the service over it.
type desk struct {
	t      *testing.T
	s      *service
	store  *pieces
	dir    string
	args   features.ServiceArgs
	events []volumeservice.FileEvent
}

func newDesk(t *testing.T) *desk {
	base := t.TempDir()
	d := &desk{t: t, store: &pieces{}, dir: filepath.Join(kbservice.TenantRoot(base, 1), "v"),
		args: features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}}
	if err := os.MkdirAll(d.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bus := volumeservice.NewFileEvents()
	bus.Subscribe(func(e volumeservice.FileEvent) { d.events = append(d.events, e) })
	d.s = &service{root: base, events: bus, getUploads: func() volumeservice.Uploads { return d.store }, getSettings: func() config.Reader { return nil }}
	if r := d.s.CreateVolume(volumeservice.CreateVolumeArgs{ServiceArgs: d.args, Path: at("v")}); r.Common.Code != 200 {
		t.Fatalf("volume: %+v", r.Common)
	}
	return d
}

func at(f ...string) kbservice.VolumePath { return *kbservice.NewVolumePath().Folder(f...) }

// send uploads content in pieces, leaving out those in lost.
func (d *desk) send(upload string, content []byte, lost ...int) {
	d.t.Helper()
	for i := 0; i*volumeservice.PieceSize < len(content); i++ {
		skip := false
		for _, l := range lost {
			skip = skip || l == i
		}
		if skip {
			continue
		}
		part := content[i*volumeservice.PieceSize : min(len(content), (i+1)*volumeservice.PieceSize)]
		if r := d.s.UploadPiece(volumeservice.UploadPieceArgs{ServiceArgs: d.args, Path: at("v"), Upload: upload, Index: i, Content: bytes.NewReader(part)}); r.Common.Code != 200 {
			d.t.Fatalf("piece %d: %+v", i, r.Common)
		}
	}
}

func (d *desk) add(upload, name string, size int, taken string) volumeservice.AddFileResponse {
	return d.s.AddFile(volumeservice.AddFileArgs{ServiceArgs: d.args, Path: at("v"), Name: name, Upload: upload, Size: int64(size), Taken: taken})
}

// names are every file in the folder but the Volume's marker, hidden ones too.
func (d *desk) names() string {
	entries, _ := os.ReadDir(d.dir)
	var out []string
	for _, e := range entries {
		if e.Name() != volumeservice.MarkerFile {
			out = append(out, e.Name())
		}
	}
	return strings.Join(out, "|")
}

func pdfOf(size int, seed int64) []byte {
	raw := make([]byte, size)
	rand.New(rand.NewSource(seed)).Read(raw)
	copy(raw, "%PDF-1.7\n")
	return raw
}

func docx(t *testing.T, name string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(w, "<w:document/>")
	_ = z.Close()
	return b.Bytes()
}

// TestAddAFileInPieces: 40 MB in pieces, one lost and sent again, and one
// stopped half way, which leaves nothing in the Volume.
func TestAddAFileInPieces(t *testing.T) {
	d := newDesk(t)
	content := pdfOf(40<<20+7, 1)
	d.send("upload-1", content, 3)
	if d.names() != "" {
		t.Errorf("a stopped upload left %s", d.names())
	}
	if r := d.add("upload-1", "Lease.pdf", len(content), ""); r.Common.Code != 422 || r.Common.ErrorCode != "bad_upload" {
		t.Fatalf("incomplete: %+v", r.Common)
	}
	if d.names() != "" {
		t.Errorf("an incomplete upload left %s", d.names())
	}
	d.send("upload-1", content, 0, 1, 2, 4, 5)
	r := d.add("upload-1", "Lease.pdf", len(content), "")
	if r.Common.Code != 200 || r.File.Name != "Lease" || r.File.Type != "pdf" || r.File.Size != int64(len(content)) {
		t.Fatalf("add: %+v %+v", r.Common, r.File)
	}
	got, _ := os.ReadFile(filepath.Join(d.dir, "Lease.pdf"))
	if !bytes.Equal(got, content) || d.names() != "Lease.pdf" {
		t.Errorf("the file differs, or more is there: %s", d.names())
	}
	if len(d.store.parts) != 0 {
		t.Error("the pieces are still kept")
	}
	if len(d.events) != 1 || d.events[0].Op != volumeservice.FileCreated {
		t.Errorf("events %+v", d.events)
	}
	list := d.s.ListFolder(volumeservice.ListFolderArgs{ServiceArgs: d.args, Path: at("v")})
	if len(list.Files) != 1 || list.Files[0].Size != int64(len(content)) || list.Files[0].Modified.IsZero() {
		t.Errorf("listed %+v", list.Files)
	}
	space := d.s.FileSpace(volumeservice.FileSpaceArgs{ServiceArgs: d.args})
	if space.Files != 1 || space.Bytes != int64(len(content)) || space.MaxFile != 50<<20 {
		t.Errorf("space %+v", space)
	}
	trial.Set(map[uint64]trial.Limits{d.args.Principal.TenantID: {StorageMB: 1}})
	trial.SetStored(func(context.Context, uint64) (int64, error) { return 1 << 20, nil })
	t.Cleanup(func() { trial.Set(nil); trial.SetStored(nil) })
	full := d.s.CreateFile(volumeservice.CreateFileArgs{ServiceArgs: d.args, Path: at("v", "note"), Type: "markdown", Content: "x"})
	if full.Common.Code != 409 || full.Common.ErrorCode != trial.StorageCode {
		t.Errorf("a file in a trial that is full: %+v", full.Common)
	}
	trial.Set(nil)
	big := d.add("upload-1", "Big.pdf", 51<<20, "")
	if big.Common.Code != 413 || !strings.Contains(big.Common.Message, "50 MB") {
		t.Errorf("too large: %+v", big.Common)
	}
}

// TestWhatIsRefused: a file is what its bytes say, and its name stays in the
// folder.
func TestWhatIsRefused(t *testing.T) {
	d := newDesk(t)
	for i, c := range []struct {
		name    string
		content []byte
		says    string
	}{
		{"setup.pdf", []byte("MZ\x90\x00 a program"), "not a PDF"},
		{"sums.docx", docx(t, "xl/workbook.xml"), "not a Word file"},
		{"old.docx", []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), "save it as .docx"},
		{"old.doc", []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), "save it as .docx"},
		{"photo.png", []byte("\x89PNG"), "only PDF and Word files"},
		{"../out.pdf", pdfOf(100, 1), "not a file's name"},
		{`..\out.pdf`, pdfOf(100, 1), "not a file's name"},
		{".hidden.pdf", pdfOf(100, 1), "not a file's name"},
		{".pdf", pdfOf(100, 1), "not a file's name"},
	} {
		upload := "refused-" + string(rune('a'+i))
		d.send(upload, c.content)
		if r := d.add(upload, c.name, len(c.content), ""); r.Common.Code != 422 || !strings.Contains(r.Common.Message, c.says) {
			t.Errorf("%s: %+v", c.name, r.Common)
		}
	}
	if d.names() != "" {
		t.Errorf("left %s", d.names())
	}
	word := docx(t, "word/document.xml")
	d.send("a-word-file", word)
	if r := d.add("a-word-file", "Terms v1.2: draft.DOCX", len(word), ""); r.Common.Code != 200 || r.File.Name != "Terms v1-2 draft" || r.File.Type != "word" {
		t.Errorf("word: %+v %+v", r.Common, r.File)
	}
}

// TestCleanName: a person's file names hold what a Volume's cannot. The
// browser asks about a name that is taken before it sends the file, by the
// same rules (editors/volume/adding.ts), tested with the same table.
func TestCleanName(t *testing.T) {
	raw, err := os.ReadFile("../testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var table []struct{ Name, Base, Type string }
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	for _, c := range table {
		base, typ, err := volumeservice.CleanName(c.Name)
		if c.Base == "" {
			if err == nil {
				t.Errorf("%q became %q", c.Name, base)
			}
		} else if err != nil || base != c.Base || typ.ID != c.Type {
			t.Errorf("%q: %q %s %v, want %q %s", c.Name, base, typ.ID, err, c.Base, c.Type)
		}
	}
}

// TestTheSameName: of two who add one name at once one is asked, and what
// they answer costs no second upload.
func TestTheSameName(t *testing.T) {
	d := newDesk(t)
	mine, theirs := pdfOf(300<<10, 1), pdfOf(300<<10, 2)
	d.send("upload-mine", mine)
	d.send("upload-theirs", theirs)
	codes := make([]uint16, 2)
	var wg sync.WaitGroup
	for i, u := range []string{"upload-mine", "upload-theirs"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = d.add(u, "Plan.pdf", 300<<10, "").Common.Code
		}()
	}
	wg.Wait()
	if codes[0]+codes[1] != 200+409 {
		t.Fatalf("codes %v", codes)
	}
	refused := "upload-mine"
	if codes[1] == 409 {
		refused = "upload-theirs"
	}
	if r := d.add(refused, "Plan.pdf", 300<<10, volumeservice.TakenBoth); r.Common.Code != 200 || r.File.Name != "Plan 2" {
		t.Fatalf("both: %+v %+v", r.Common, r.File)
	}
	d.events = nil
	d.send("upload-third", mine)
	if r := d.add("upload-third", "Plan 2.pdf", 300<<10, volumeservice.TakenReplace); r.Common.Code != 200 || d.names() != "Plan 2.pdf|Plan.pdf" {
		t.Fatalf("replace: %+v %s", r.Common, d.names())
	}
	if got, _ := os.ReadFile(filepath.Join(d.dir, "Plan 2.pdf")); !bytes.Equal(got, mine) {
		t.Error("the file was not replaced")
	}
	if len(d.events) != 1 || d.events[0].Op != volumeservice.FileChanged {
		t.Errorf("events %+v", d.events)
	}
}

// TestLookAfterAFile: rename keeps the bytes and says where it was, delete is
// for good, and reading gives the content.
func TestLookAfterAFile(t *testing.T) {
	d := newDesk(t)
	content := pdfOf(5000, 1)
	for _, n := range []string{"One", "Two"} {
		d.send("upload-"+n, content)
		if r := d.add("upload-"+n, n+".pdf", len(content), ""); r.Common.Code != 200 {
			t.Fatal(r.Common)
		}
	}
	d.events = nil
	rename := func(from, to string) volumeservice.RenameFileResponse {
		return d.s.RenameFile(volumeservice.RenameFileArgs{ServiceArgs: d.args, Path: at("v", from), Type: "pdf", Name: to})
	}
	if r := rename("One", "Two"); r.Common.Code != 409 {
		t.Errorf("onto another: %+v", r.Common)
	}
	if r := rename("One", "../One"); r.Common.Code != 422 {
		t.Errorf("out of the folder: %+v", r.Common)
	}
	if r := rename("One", "One"); r.Common.Code != 200 || len(d.events) != 0 {
		t.Errorf("to itself: %+v %+v", r.Common, d.events)
	}
	if r := rename("One", "First v2.0.pdf"); r.Common.Code != 200 || r.File.Name != "First v2-0" || d.names() != "First v2-0.pdf|Two.pdf" {
		t.Errorf("rename: %+v %+v %s", r.Common, r.File, d.names())
	}
	if len(d.events) != 1 || d.events[0].Op != volumeservice.FileMoved || filepath.Base(d.events[0].From) != "One.pdf" || filepath.Base(d.events[0].File) != "First v2-0.pdf" {
		t.Errorf("events %+v", d.events)
	}
	read := d.s.ReadFile(volumeservice.ReadFileArgs{ServiceArgs: d.args, Path: at("v", "First v2-0"), Type: "pdf"})
	if read.Common.Code != 200 {
		t.Fatal(read.Common)
	}
	got, _ := io.ReadAll(read.Content)
	read.Content.Close()
	if !bytes.Equal(got, content) || read.Name != "First v2-0.pdf" {
		t.Error("read differs")
	}
	del := volumeservice.DeleteFileArgs{ServiceArgs: d.args, Path: at("v", "Two"), Type: "pdf"}
	if r := d.s.DeleteFile(del); r.Common.Code != 200 || d.names() != "First v2-0.pdf" {
		t.Errorf("delete: %+v %s", r.Common, d.names())
	}
	if r := d.s.DeleteFile(del); r.Common.Code != 404 {
		t.Errorf("again: %+v", r.Common)
	}
	// A note is not one of these files, whoever asks
	_ = d.s.CreateFile(volumeservice.CreateFileArgs{ServiceArgs: d.args, Path: at("v", "note"), Type: "markdown", Content: "hi"})
	if r := d.s.DeleteFile(volumeservice.DeleteFileArgs{ServiceArgs: d.args, Path: at("v", "note"), Type: "markdown"}); r.Common.Code != 400 {
		t.Errorf("a note: %+v", r.Common)
	}
	// And one of these is not made empty
	for _, typ := range []string{"pdf", "word"} {
		if r := d.s.CreateFile(volumeservice.CreateFileArgs{ServiceArgs: d.args, Path: at("v", "new"), Type: typ}); r.Common.Code != 400 {
			t.Errorf("made an empty %s: %+v", typ, r.Common)
		}
	}
}

// TestWhoMayAddFiles: without volume.write each is refused; another tenant
// reaches nothing; a read-only Volume takes none and still opens what it holds.
func TestWhoMayAddFiles(t *testing.T) {
	d := newDesk(t)
	content := pdfOf(5000, 1)
	d.send("upload-1", content)
	if r := d.add("upload-1", "Mine.pdf", len(content), ""); r.Common.Code != 200 {
		t.Fatal(r.Common)
	}
	try := func(args features.ServiceArgs) (codes []uint16) {
		p := d.s.UploadPiece(volumeservice.UploadPieceArgs{ServiceArgs: args, Path: at("v"), Upload: "upload-2", Content: bytes.NewReader(content)})
		a := d.s.AddFile(volumeservice.AddFileArgs{ServiceArgs: args, Path: at("v"), Name: "Two.pdf", Upload: "upload-1", Size: int64(len(content))})
		n := d.s.RenameFile(volumeservice.RenameFileArgs{ServiceArgs: args, Path: at("v", "Mine"), Type: "pdf", Name: "Theirs"})
		x := d.s.DeleteFile(volumeservice.DeleteFileArgs{ServiceArgs: args, Path: at("v", "Mine"), Type: "pdf"})
		r := d.s.ReadFile(volumeservice.ReadFileArgs{ServiceArgs: args, Path: at("v", "Mine"), Type: "pdf"})
		if r.Content != nil {
			r.Content.Close()
		}
		return []uint16{p.Common.Code, a.Common.Code, n.Common.Code, x.Common.Code, r.Common.Code}
	}
	want := func(name string, got []uint16, change, read uint16) {
		t.Helper()
		for i, c := range got {
			w := change
			if i == len(got)-1 {
				w = read
			}
			if c != w {
				t.Errorf("%s: %v, want %d and to read %d", name, got, change, read)
				return
			}
		}
	}
	other := d.args
	other.Principal.TenantID = 7
	for i, c := range try(other) {
		if c < 400 {
			t.Errorf("another tenant's call %d: %d", i, c)
		}
	}
	nobody := d.args
	nobody.Principal = features.AnonymousPrincipal()
	nobody.Principal.TenantID = 1
	want("nobody", try(nobody), authz.Status, authz.Status)

	marker, err := volumeservice.ReadMarker(d.dir)
	if err != nil {
		t.Fatal(err)
	}
	marker.Managed = &volumeservice.Managed{}
	raw, _ := json.Marshal(marker)
	if err := os.WriteFile(filepath.Join(d.dir, volumeservice.MarkerFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	want("a managed Library", try(d.args), authz.Status, 200)
	if d.names() != "Mine.pdf" {
		t.Errorf("left %s", d.names())
	}
}

// TestFileTypes: every type is allowed somewhere, and says it in one place.
func TestFileTypes(t *testing.T) {
	for _, ft := range volumeservice.FileTypes {
		if ft.Upload == (ft.Make || ft.Edit) {
			t.Errorf("%s is both kept as it came and made or edited here, or neither", ft.ID)
		}
		if ft.Upload && ft.ContentType == "" {
			t.Errorf("%s has no content type", ft.ID)
		}
		p := kbservice.NewVolumePath().Folder("a").Type(ft.ID)
		file, err := p.Build()
		if err != nil {
			t.Errorf("%s has no extension", ft.ID)
		}
		if _, typ, ok := kbservice.SplitFile(file); !ok || typ != ft.ID {
			t.Errorf("%s is read back as %s", file, typ)
		}
		// What came as it is, is never made empty here
		d := newDesk(t)
		made := d.s.CreateFile(volumeservice.CreateFileArgs{ServiceArgs: d.args, Path: at("v", "new"), Type: ft.ID})
		if (made.Common.Code == 200) != ft.Make {
			t.Errorf("%s made empty: %+v", ft.ID, made.Common)
		}
		if !volumeservice.IsText(ft.ID) {
			t.Errorf("%s has no text", ft.ID)
		}
	}
}

// TestWhatWasReadGoesAlong: what is kept of a file moves and goes with it,
// and reading it again starts from nothing (forge 84b-3).
func TestWhatWasReadGoesAlong(t *testing.T) {
	d := newDesk(t)
	raw := pdfOf(2000, 1)
	d.send("upload-1", raw)
	if r := d.add("upload-1", "Lease.pdf", len(raw), ""); r.Common.Code != 200 || r.File.Reading == nil || r.File.Reading.State != volumeservice.Waiting {
		t.Fatalf("added: %+v %+v", r.Common, r.File)
	}
	file := filepath.Join(d.dir, "Lease.pdf")
	keep := func(state string) {
		info, _ := os.Stat(file)
		sum, err := volumeservice.HashFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := volumeservice.Keep(file, volumeservice.KeptState{Hash: sum, Size: info.Size(), Modified: info.ModTime(), State: state, Pages: 12, Unread: []int{3, 7, 8, 9}},
			&volumeservice.KeptText{Pages: []int{1, 3}, Text: "One\n\nTwo\n"}, []byte("words")); err != nil {
			t.Fatal(err)
		}
	}
	keep(volumeservice.Partly)
	listed := func() volumeservice.FileEntry {
		r := d.s.ListFolder(volumeservice.ListFolderArgs{ServiceArgs: d.args, Path: at("v")})
		if len(r.Files) != 1 {
			t.Fatalf("files: %+v", r)
		}
		return r.Files[0]
	}
	if got := listed().Reading; got.State != volumeservice.Partly || volumeservice.PageList(got.Unread) != "3, 7 to 9" {
		t.Errorf("listed as %+v", got)
	}

	if r := d.s.RenameFile(volumeservice.RenameFileArgs{ServiceArgs: d.args, Path: at("v", "Lease"), Type: "pdf", Name: "Harbor"}); r.Common.Code != 200 || r.File.Reading.State != volumeservice.Partly {
		t.Fatalf("renamed: %+v", r)
	}
	if got := d.names(); got != ".Harbor.pdf.read.json|.Harbor.pdf.text.json|.Harbor.pdf.words|Harbor.pdf" {
		t.Errorf("beside a renamed file: %s", got)
	}
	file = filepath.Join(d.dir, "Harbor.pdf")
	src, err := volumeservice.ReadSource(file)
	if err != nil {
		t.Fatal(err)
	}
	if text, err := volumeservice.TextOf("pdf", src); err != nil || text != "One\n\nTwo\n" {
		t.Errorf("text %q %v", text, err)
	}
	if p := volumeservice.PagesOf("pdf", src); p.At(1) != 1 || p.At(2) != 1 || p.At(3) != 2 {
		t.Errorf("pages %v", p)
	}

	// Restored under another time it is the same file; changed, it is not
	unread := func() string {
		_, err := volumeservice.ReadSource(file)
		var e *volumeservice.NotRead
		if errors.As(err, &e) {
			return e.State
		}
		return fmt.Sprint(err)
	}
	_ = os.Chtimes(file, time.Now(), time.Now().Add(-time.Hour))
	if got := unread(); got != "<nil>" {
		t.Errorf("a restored file: %s", got)
	}
	_ = os.WriteFile(file, pdfOf(2001, 2), 0o644)
	if got := unread(); got != volumeservice.Waiting || listed().Reading.State != volumeservice.Waiting {
		t.Errorf("a file written over: %s, listed %+v", got, listed().Reading)
	}

	d.events = nil
	if r := d.s.ReadAgain(volumeservice.ReadAgainArgs{ServiceArgs: d.args, Path: at("v", "Harbor"), Type: "pdf"}); r.Common.Code != 200 {
		t.Fatalf("read again: %+v", r)
	}
	if _, ok := volumeservice.ReadKept(file); ok || len(d.events) != 1 || d.events[0].Op != volumeservice.FileAgain {
		t.Errorf("read again leaves a state or says nothing: %+v", d.events)
	}
	keep(volumeservice.Ready)
	_ = os.WriteFile(filepath.Join(d.dir, ".Harbor.pdf.index.json"), []byte("{}"), 0o644)
	if r := d.s.DeleteFile(volumeservice.DeleteFileArgs{ServiceArgs: d.args, Path: at("v", "Harbor"), Type: "pdf"}); r.Common.Code != 200 {
		t.Fatalf("deleted: %+v", r)
	}
	if got := d.names(); got != "" {
		t.Errorf("a deleted file leaves %s", got)
	}
}
