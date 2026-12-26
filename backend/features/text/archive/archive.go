// Package archive takes the files out of a zip a person uploaded (forge
// 81a-3), such as a folder downloaded from Google Drive. A zip comes from
// a stranger and may be built to attack its reader, so a server reads it
// only in a child process (ChildReader), as it does a Word document: the
// child writes what it finds as a stream, a line of JSON for each entry
// and then its bytes, with limits on how many, how large and how long.
package archive

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Limits on a zip.
const (
	MaxBytes   = 64 << 20  // the zip itself
	MaxEntries = 1000      // the files taken out of it
	MaxListed  = 20000     // the entries looked at
	MaxFile    = 32 << 20  // one file
	MaxTotal   = 192 << 20 // all of them together
	maxPath    = 400
)

// Why an entry was left in the zip.
const (
	WhyKind    = "kind"    // not a kind of file asked for
	WhyLarge   = "large"   // more than MaxFile
	WhyBroken  = "broken"  // could not be read
	WhyLocked  = "locked"  // needs a password
	WhyTooMany = "tooMany" // past MaxEntries
)

// ErrNotZip is a file that is no zip.
var ErrNotZip = errors.New("the file is not a zip")

// ErrTooLarge is a zip past a limit.
var ErrTooLarge = errors.New("the zip holds too much to read")

// Entry is a file in a zip: its path with /, and why it was left out (""
// when its bytes follow).
type Entry struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Why  string `json:"why,omitempty"`
	// Modified is when the zip says it last changed, RFC 3339; "" when it
	// does not say
	Modified string `json:"modified,omitempty"`
}

// Read gives emit every file of a zip in the order of its list, those
// with one of extensions (".docx"; every kind when none) with their bytes
// and the others with why not. What a computer adds by itself (__MACOSX,
// .DS_Store, Word's ~$ files) is passed over.
func Read(raw []byte, extensions []string, emit func(Entry, []byte) error) error {
	if len(raw) > MaxBytes {
		return ErrTooLarge
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return ErrNotZip
	}
	if len(z.File) > MaxListed {
		return ErrTooLarge
	}
	taken, total := 0, int64(0)
	for _, f := range z.File {
		p, ok := cleanPath(f.Name)
		if !ok || f.FileInfo().IsDir() || !f.Mode().IsRegular() {
			continue
		}
		e := Entry{Path: p}
		// a zip without dates says 1980 or earlier
		if f.Modified.Year() > 1980 {
			e.Modified = f.Modified.UTC().Format(time.RFC3339)
		}
		skip := func(why string) error { e.Why = why; return emit(e, nil) }
		var body []byte
		switch {
		case len(extensions) > 0 && !slices.Contains(extensions, strings.ToLower(path.Ext(p))):
			err = skip(WhyKind)
		case f.Flags&1 != 0:
			err = skip(WhyLocked)
		case taken >= MaxEntries:
			err = skip(WhyTooMany)
		default:
			var why string
			if body, why = read(f); why != "" {
				err = skip(why)
				break
			}
			if total += int64(len(body)); total > MaxTotal {
				return ErrTooLarge
			}
			taken++
			e.Size = int64(len(body))
			err = emit(e, body)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// read inflates one entry, never trusting the size it claims.
func read(f *zip.File) ([]byte, string) {
	r, err := f.Open()
	if err != nil {
		return nil, WhyBroken
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, MaxFile+1))
	if len(b) > MaxFile {
		return nil, WhyLarge
	}
	if err != nil {
		return nil, WhyBroken
	}
	return b, ""
}

// cleanPath is an entry's path as folders and a name, or false for one
// nobody wrote or that would climb out of the zip.
func cleanPath(name string) (string, bool) {
	if !utf8.ValidString(name) {
		name = strings.ToValidUTF8(name, "_")
	}
	name = strings.ReplaceAll(name, `\`, "/")
	if name == "" || len(name) > maxPath || strings.HasPrefix(name, "/") || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return "", false
	}
	for part := range strings.SplitSeq(strings.TrimSuffix(name, "/"), "/") {
		if part == "" || part == ".." || strings.HasPrefix(part, ".") || part == "__MACOSX" || strings.HasPrefix(part, "~$") {
			return "", false
		}
	}
	return name, true
}
