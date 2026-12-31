package volumeservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
)

// FileType is a kind of file a Volume holds, and what may be done with one.
// What takes "a file of a known type" to mean something of these asks for
// it by name.
type FileType struct {
	ID     string
	Title  string
	Make   bool // CreateFile makes a new one
	Edit   bool // a collaboration room edits it
	Upload bool // a person adds it as it is, and renames and deletes it (Uploads.go)
	// ContentType is what an uploaded one is served as.
	ContentType string
}

// FileTypes are the kinds: markdown (.md), document (.doc.json, a
// ProseMirror doc, forge 35a-1), sheet (.sheet.json, a workbook, forge
// 80a-4; Documents.go), and pdf (.pdf) and word (.docx), which are kept as
// they came (forge 84b-2). IsText says whose text is read.
var FileTypes = []FileType{
	{ID: "markdown", Title: "Markdown file", Make: true, Edit: true},
	{ID: "document", Title: "document", Make: true, Edit: true},
	{ID: "sheet", Title: "spreadsheet", Make: true, Edit: true},
	{ID: "pdf", Title: "PDF", Upload: true, ContentType: "application/pdf"},
	{ID: "word", Title: "Word file", Upload: true, ContentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
}

// FileTypeOf is the kind with this id.
func FileTypeOf(id string) (FileType, bool) {
	for _, t := range FileTypes {
		if t.ID == id {
			return t, true
		}
	}
	return FileType{}, false
}

// PieceSize is the size of every piece of an upload but the last: each is a
// request of its own, so a dropped connection costs one piece (as records'
// large files, forge 74c-1).
const PieceSize = 8 << 20

// PartSize is the size of the parts Uploads keeps a piece as.
const PartSize = 256 << 10

// Uploads keeps the parts of files on their way into a Volume: the record
// files' store (records/files), where what nobody puts together is gone
// after a day.
type Uploads interface {
	PutPart(ctx context.Context, tenant uint64, upload string, index int, content []byte) error
	GetPart(ctx context.Context, tenant uint64, upload string, index int) ([]byte, error)
	DropParts(ctx context.Context, tenant uint64, upload string, parts int) error
}

// Refusals of a file somebody adds, in words for them.
var (
	ErrOldWord = errors.New("this is an old Word file, or one with a password: open it in Word, save it as .docx without a password, and add that")
	ErrKind    = errors.New("only PDF and Word files are kept here: save it as a PDF or as .docx and add that")
)

// CleanName is what a file is called in a Volume, from its name on its
// person's computer: a name here holds none of /\:*?"<>| and no dot, so those
// become a hyphen, or nothing at the end of a word ("Smith et al. v1.2.pdf" is
// "Smith et al v1-2"). One that names a folder or a hidden file is refused.
func CleanName(name string) (base string, t FileType, err error) {
	if strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return "", t, fmt.Errorf("%q is not a file's name", name)
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".pdf":
		t, _ = FileTypeOf("pdf")
	case ".docx":
		t, _ = FileTypeOf("word")
	case ".doc", ".dot", ".docm":
		return "", t, ErrOldWord
	default:
		return "", t, ErrKind
	}
	base, err = CleanBase(name[:len(name)-len(ext)])
	if err != nil {
		return "", t, err
	}
	return base, t, nil
}

const maxName = 200

// CleanBase is a name without its ending, as a Volume may hold it.
func CleanBase(name string) (string, error) {
	var b strings.Builder
	runes := []rune(strings.TrimSpace(name))
	for i, r := range runes {
		switch {
		case r < 0x20 || r == 0x7f || r == utf8.RuneError:
		case strings.ContainsRune(`:*?"<>|.`, r):
			if i+1 < len(runes) && runes[i+1] != ' ' {
				b.WriteByte('-')
			}
		default:
			b.WriteRune(r)
		}
	}
	base := strings.TrimSpace(b.String())
	for len(base) > maxName { // a file system takes 255 bytes, and sidecars add to a name
		_, n := utf8.DecodeLastRuneInString(base)
		base = strings.TrimSpace(base[:len(base)-n])
	}
	if err := kbservice.ValidateFolder(base); err != nil {
		return "", fmt.Errorf("%q cannot be a file's name here", name)
	}
	return base, nil
}

// CheckKind reads a file somebody added and refuses one whose bytes are not
// what its type says. It looks for marks only, without opening the file:
// what parses one does it in a child process.
func CheckKind(t FileType, r io.Reader) error {
	head := make([]byte, 1024)
	n, err := io.ReadFull(r, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return err
	}
	head = head[:n]
	switch t.ID {
	case "pdf":
		if bytes.Contains(head, []byte("%PDF-")) {
			return nil
		}
		return errors.New("this is not a PDF, whatever its name says")
	case "word":
		if bytes.HasPrefix(head, []byte("\xd0\xcf\x11\xe0")) {
			return ErrOldWord
		}
		// A .docx is a zip, whose entries' names are written as they are
		if bytes.HasPrefix(head, []byte("PK\x03\x04")) {
			found, err := holds(io.MultiReader(bytes.NewReader(head), r), []byte("word/document"))
			if found || err != nil {
				return err
			}
		}
		return errors.New("this is not a Word file, whatever its name says")
	}
	return ErrKind
}

// holds tells whether r holds mark.
func holds(r io.Reader, mark []byte) (bool, error) {
	buf := make([]byte, 0, 64<<10)
	for {
		n, err := r.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if bytes.Contains(buf, mark) {
			return true, nil
		}
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if keep := len(mark) - 1; len(buf) > keep {
			buf = buf[:copy(buf, buf[len(buf)-keep:])]
		}
	}
}

// Entry is a file as a folder's list shows it.
func Entry(file string) (FileEntry, error) {
	base, t, ok := kbservice.SplitFile(filepath.Base(file))
	if !ok {
		return FileEntry{}, fmt.Errorf("%s is not a file of a Library", filepath.Base(file))
	}
	info, err := os.Stat(file)
	if err != nil {
		return FileEntry{}, err
	}
	return entryOf(file, base, t, info), nil
}

// EntryOf is Entry for a file just listed.
func EntryOf(file string, info fs.FileInfo) (FileEntry, bool) {
	base, t, ok := kbservice.SplitFile(info.Name())
	if !ok {
		return FileEntry{}, false
	}
	return entryOf(file, base, t, info), true
}

func entryOf(file, base, t string, info fs.FileInfo) FileEntry {
	e := FileEntry{Name: base, Type: t, Size: info.Size(), Modified: info.ModTime()}
	if isAdded(info.Name()) {
		s := StateOf(file, info)
		e.Reading, e.Scan = &s, progressOf(file, s)
	}
	return e
}

// SettingsID is the settings section of the files people add to Volumes.
const SettingsID = "volumes"

// Settings is that section.
type Settings struct {
	MaxFileMB int `json:"maxFileMB"` // the largest PDF or Word file taken
}

// DefaultSettings are its defaults, also used when it cannot be read.
var DefaultSettings = Settings{MaxFileMB: 50}

// ContributeSettings registers the section.
func ContributeSettings(reg *extensions.Registry) {
	defaults, _ := json.Marshal(DefaultSettings)
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: SettingsID, Order: 150, Source: "kb"},
		Title:       "Files in Libraries",
		Description: "PDF and Word files that people add to Libraries.",
		Category:    []string{"Files and Notes", "Libraries"},
		Scopes:      []string{"app", "tenant"},
		Schema: json.RawMessage(`{"type":"object","properties":{
  "maxFileMB": {"type":"integer","title":"Largest file (MB)","description":"The largest PDF or Word file a Library takes; a larger one is refused. Reading a large file takes longer and more memory.","min":1,"max":200}
}}`),
		Defaults: defaults,
		Version:  1,
	})
}

// progressOf is how a model reads a file's scanned pages, nil when nobody
// asked, or all of them are read.
func progressOf(file string, state KeptState) *ScanProgress {
	if state.Hash == "" {
		return nil
	}
	s := ReadScans(file, state.Hash)
	p := &ScanProgress{Of: len(s.Ask.Pages), Active: s.Active(time.Now()), Message: s.Why}
	for _, page := range s.Ask.Pages {
		if _, ok := s.Texts[page]; ok {
			p.Done++
		} else if why, ok := s.Missed[page]; ok {
			p.Missed = append(p.Missed, page)
			if s.Why == "" {
				p.Message = why
			}
		}
	}
	if p.Done == p.Of {
		return nil
	}
	return p
}
