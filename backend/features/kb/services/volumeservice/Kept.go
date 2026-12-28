package volumeservice

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
)

// What a PDF or Word file says is read once, in a child process
// (kb/reading, forge 84b-3), and kept beside it in hidden files. Nobody else
// opens the original: whoever wants its text takes the kept one through
// ReadSource and TextOf, as they take a document's.

// How reading a file stands.
const (
	Waiting = "waiting" // it has not been read, or was replaced since
	Reading = "reading"
	Ready   = "ready"
	Partly  = "partly" // some of its pages could not be read
	Scan    = "scan"   // pictures of pages, without text
	Empty   = "empty"  // it holds no text
	Locked  = "locked" // it asks for a password
	Failed  = "failed"
)

// keptFormat is that of the files kept beside an original.
const keptFormat = 1

// KeptState is the small file that says how reading an original stands.
type KeptState struct {
	Format   int       `json:"format"`
	Hash     string    `json:"hash"` // the original's, as HashFile gives it
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	Reader   int       `json:"reader"` // the version of what read it
	State    string    `json:"state"`
	Message  string    `json:"message,omitempty"` // why it could not be read, for a person
	Pages    int       `json:"pages,omitempty"`   // how many a PDF has
	Unread   []int     `json:"unread,omitempty"`  // those that gave no text though something is on them, from 1
	// Scans are the pages an AI model read (ScanLog.go), taken into the text.
	Scans []int `json:"scans,omitempty"`
}

// HasText tells whether the file's text can be used.
func (s KeptState) HasText() bool { return s.State == Ready || s.State == Partly }

// KeptText is what a file says.
type KeptText struct {
	Format int    `json:"format"`
	Hash   string `json:"hash"`            // of the original it was read from
	Pages  []int  `json:"pages,omitempty"` // the line each page starts at, from 1; none for a Word file
	Text   string `json:"text"`            // as Markdown
	// Scans are the pages whose text an AI model read from their picture.
	Scans []int `json:"scans,omitempty"`
}

const (
	stateSuffix = ".read.json"
	textSuffix  = ".text.json"
	wordsSuffix = ".words"
)

func beside(file, suffix string) string {
	return filepath.Join(filepath.Dir(file), "."+filepath.Base(file)+suffix)
}

// WordsFile is where the words of a PDF and their places are kept, packed
// (pdfread.Unpack), for what shows its pages.
func WordsFile(file string) string { return beside(file, wordsSuffix) }

// keptFor is the original a file is kept beside, "" for any other file.
func keptFor(file string) string {
	base := filepath.Base(file)
	for _, suffix := range []string{stateSuffix, textSuffix, wordsSuffix, scanSuffix} {
		if name, ok := strings.CutSuffix(base, suffix); ok && len(name) > 1 && name[0] == '.' && isAdded(name[1:]) {
			return filepath.Join(filepath.Dir(file), name[1:])
		}
	}
	return ""
}

// isAdded tells whether a file name is a PDF's or Word file's.
func isAdded(name string) bool {
	_, typ, ok := kbservice.SplitFile(name)
	t, _ := FileTypeOf(typ)
	return ok && t.Upload
}

// IsState tells whether a file name is that of how reading a file stands, by
// itself or by a model.
func IsState(name string) bool {
	return (strings.HasSuffix(name, stateSuffix) || strings.HasSuffix(name, scanSuffix)) && keptFor(name) != ""
}

// DropOrphan removes a kept file whose original is gone, and tells whether
// file is a kept one.
func DropOrphan(file string) bool {
	original := keptFor(file)
	if original == "" {
		return false
	}
	if _, err := os.Lstat(original); errors.Is(err, fs.ErrNotExist) {
		_ = os.Remove(file)
	}
	return true
}

// HashFile is the SHA-256 of a file, in hex.
func HashFile(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ReadKept is what is kept about reading file, whether or not file is still
// what was read.
func ReadKept(file string) (KeptState, bool) {
	raw, err := os.ReadFile(beside(file, stateSuffix))
	if err != nil {
		return KeptState{}, false
	}
	var s KeptState
	if json.Unmarshal(raw, &s) != nil || s.Format != keptFormat {
		return KeptState{}, false
	}
	return s, true
}

// Fits tells whether the state is of the file info describes, by its size
// and time.
func (s KeptState) Fits(info fs.FileInfo) bool {
	return s.Size == info.Size() && s.Modified.Equal(info.ModTime())
}

// StateOf is how reading an added file stands, as a list shows it.
func StateOf(file string, info fs.FileInfo) KeptState {
	if s, ok := ReadKept(file); ok && s.Fits(info) {
		return s
	}
	return KeptState{State: Waiting}
}

// Keep writes what reading a file gave. The state comes last: until then
// the text beside it counts for nothing, having another original's hash. A
// state without text takes away the one that was kept; a scan keeps the shape
// of its pages in words.
func Keep(file string, s KeptState, text *KeptText, words []byte) error {
	if text == nil {
		// What has no text now must not go on serving the old one
		if err := KeepState(file, s); err != nil {
			return err
		}
		if len(words) == 0 {
			return errors.Join(remove(beside(file, textSuffix)), remove(WordsFile(file)))
		}
		return errors.Join(remove(beside(file, textSuffix)), writeAtomic(WordsFile(file), words))
	}
	if len(words) > 0 {
		if err := writeAtomic(WordsFile(file), words); err != nil {
			return err
		}
	} else if err := remove(WordsFile(file)); err != nil {
		return err
	}
	text.Format, text.Hash = keptFormat, s.Hash
	raw, err := json.Marshal(text)
	if err != nil {
		return err
	}
	if err := writeAtomic(beside(file, textSuffix), raw); err != nil {
		return err
	}
	return KeepState(file, s)
}

// KeepState writes only how reading a file stands.
func KeepState(file string, s KeptState) error {
	s.Format = keptFormat
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeAtomic(beside(file, stateSuffix), raw)
}

func remove(file string) error {
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// DropKept removes what is kept beside a file, and DropState only how it
// stands, so that it is read again.
func DropKept(file string) error {
	return errors.Join(DropState(file), remove(beside(file, textSuffix)), remove(WordsFile(file)), DropScans(file))
}

func DropState(file string) error { return remove(beside(file, stateSuffix)) }

// MoveKept takes what is kept beside a file to its new name, the state last.
func MoveKept(from, to string) error {
	for _, suffix := range []string{scanSuffix, wordsSuffix, textSuffix, stateSuffix} {
		err := os.Rename(beside(from, suffix), beside(to, suffix))
		if errors.Is(err, fs.ErrNotExist) {
			err = remove(beside(to, suffix)) // another file's, left there
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// NotRead is the answer to who wants the text of a file that has none to
// give, in words for them.
type NotRead struct{ State, Message string }

func (e *NotRead) Error() string {
	switch e.State {
	case Scan:
		return "the file is a scan: pictures of pages, whose text no AI model has read yet"
	case Empty:
		return "the file holds no text"
	case Locked:
		return "the file is locked with a password"
	case Failed:
		if e.Message != "" {
			return "the file could not be read: " + e.Message
		}
		return "the file could not be read"
	}
	return "the file has not been read yet: try again in a minute"
}

// ReadSource is what TextOf takes for a file: its content, or, for a PDF or
// Word file, the text kept beside it. Such a file that has no text to give,
// or was replaced since, answers with a *NotRead.
func ReadSource(file string) ([]byte, error) {
	if !isAdded(filepath.Base(file)) {
		return os.ReadFile(file)
	}
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	s, ok := ReadKept(file)
	if !ok {
		return nil, &NotRead{State: Waiting}
	}
	if !s.Fits(info) {
		// Restored or copied files have other times: what they hold decides
		if hash, err := HashFile(file); err != nil || hash != s.Hash {
			return nil, &NotRead{State: Waiting}
		}
	}
	if !s.HasText() {
		return nil, &NotRead{State: s.State, Message: s.Message}
	}
	raw, err := os.ReadFile(beside(file, textSuffix))
	if err != nil {
		return nil, &NotRead{State: Waiting}
	}
	if t, err := keptText(raw); err != nil || t.Hash != s.Hash {
		return nil, &NotRead{State: Waiting}
	}
	return raw, nil
}

func keptText(raw []byte) (KeptText, error) {
	var t KeptText
	if err := json.Unmarshal(raw, &t); err != nil {
		return t, err
	}
	if t.Format != keptFormat {
		return t, fmt.Errorf("volumeservice: kept text of format %d", t.Format)
	}
	return t, nil
}

// Pages tells which page a line of a file's text is on.
type Pages []int

// PagesOf is the pages of what ReadSource gave; none for a file without.
func PagesOf(fileType string, content []byte) Pages {
	if fileType != "pdf" {
		return nil
	}
	t, _ := keptText(content)
	return t.Pages
}

// ScansOf are the pages of what ReadSource gave whose text an AI model read
// from their picture, so that it may be wrong.
func ScansOf(fileType string, content []byte) Scanned {
	if fileType != "pdf" {
		return nil
	}
	t, _ := keptText(content)
	return t.Scans
}

// Scanned are such pages, in order.
type Scanned []int

// Has tells whether one of the pages from and to is among them.
func (s Scanned) Has(from, to int) bool {
	i, _ := slices.BinarySearch(s, max(1, from))
	return i < len(s) && s[i] <= max(from, to)
}

// At is the page holding a line, both from 1; 0 without pages.
func (p Pages) At(line int) int {
	return sort.Search(len(p), func(i int) bool { return p[i] > line })
}

// PageList writes pages in order as people do: "3, 7 to 9".
func PageList(pages []int) string {
	var out []string
	for i := 0; i < len(pages); i++ {
		from := pages[i]
		for i+1 < len(pages) && pages[i+1] == pages[i]+1 {
			i++
		}
		if pages[i] > from {
			out = append(out, fmt.Sprintf("%d to %d", from, pages[i]))
		} else {
			out = append(out, fmt.Sprint(from))
		}
	}
	return strings.Join(out, ", ")
}
