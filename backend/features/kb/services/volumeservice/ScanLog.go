package volumeservice

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// What an AI model read on the pages of a PDF that are only pictures (forge
// 84c-2) is written down beside it as it comes, a line for each thing that
// happens: somebody asks for pages, a page is read, or given up, or it is
// stopped. Lines are only ever added, so processes need no lock between them,
// and one cut off by a stopped server spoils no other. The file's text takes
// the pages in when the background reader next looks at it (kb/reading).

const scanSuffix = ".scan.jsonl"

func scanFile(file string) string { return beside(file, scanSuffix) }

// ScanAsk is somebody's yes to have pages read by a model.
type ScanAsk struct {
	ID    string `json:"id"`
	By    uint64 `json:"by,string"`
	Pages []int  `json:"pages"`          // from 1
	Auto  bool   `json:"auto,omitempty"` // by the Volume's rule (ScanRule)
}

// ScanLine is a line of the log: an ask, a page, or a stop.
type ScanLine struct {
	Hash string    `json:"hash"` // of the original it is about
	At   time.Time `json:"at"`
	Ask  *ScanAsk  `json:"ask,omitempty"`
	// Of is the ask a page or a stop belongs to.
	Of    string `json:"of,omitempty"`
	Page  int    `json:"page,omitempty"`
	Text  string `json:"text,omitempty"` // what is on the page; empty for a blank one
	Model string `json:"model,omitempty"`
	// Missed is why the page was given up, and Failed that the model did not
	// answer, rather than that what it said could not be used.
	Missed string `json:"missed,omitempty"`
	Failed bool   `json:"failed,omitempty"`
	Stop   bool   `json:"stop,omitempty"`
	Why    string `json:"why,omitempty"` // of a stop nobody pressed
}

// Scans is what a log says of one original.
type Scans struct {
	Hash  string
	Texts map[int]string // by page, from 1
	// Ask is the last one, and Missed its pages that were given up, by why.
	Ask     ScanAsk
	Missed  map[int]string
	Stopped bool
	Why     string
	Last    time.Time // when something last happened
	failing int       // the pages its model did not answer for, one after another
}

// lapsed is how long after anything last happened an ask counts as given up:
// its jobs are gone.
const lapsed = time.Hour

// failingMost is how many pages in a row a model may fail before the ask
// stops: its key is wrong, or the credits are used up.
const failingMost = 3

// Read is the pages that were read, in order.
func (s Scans) Read() []int { return slices.Sorted(maps.Keys(s.Texts)) }

// Left are the ask's pages that are neither read nor given up.
func (s Scans) Left() []int {
	if s.Stopped {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(s.Ask.Pages), func(p int) bool {
		_, read := s.Texts[p]
		_, missed := s.Missed[p]
		return read || missed
	})
}

// Active tells whether pages are being read.
func (s Scans) Active(now time.Time) bool {
	return len(s.Left()) > 0 && now.Sub(s.Last) < lapsed
}

// Wants tells whether an ask still waits for a page.
func (s Scans) Wants(ask string, page int) bool {
	return s.Ask.ID == ask && slices.Contains(s.Left(), page)
}

// Failing tells whether the model fails page after page.
func (s Scans) Failing() bool { return s.failing >= failingMost }

func (s *Scans) take(l ScanLine) {
	if l.At.After(s.Last) {
		s.Last = l.At
	}
	switch {
	case l.Ask != nil:
		s.Ask, s.Missed, s.Stopped, s.Why, s.failing = *l.Ask, map[int]string{}, false, "", 0
	case l.Page > 0 && l.Missed == "":
		// A page that was paid for is kept, whichever ask it was for
		s.Texts[l.Page] = l.Text
		s.failing = 0
	case l.Of != s.Ask.ID:
	case l.Page > 0:
		s.Missed[l.Page] = l.Missed
		if s.failing++; !l.Failed {
			s.failing = 0
		}
	case l.Stop:
		s.Stopped, s.Why = true, l.Why
	}
}

// scansRead keeps the logs last read, since a folder's list asks for each of
// its files' every time it is looked at.
var scansRead = struct {
	sync.Mutex
	of map[string]scansAt
}{of: map[string]scansAt{}}

type scansAt struct {
	size  int64
	at    time.Time
	scans Scans
}

// ReadScans is what a model read of the original whose hash is given: of no
// other that had its name before.
func ReadScans(file, hash string) Scans {
	name := scanFile(file)
	info, err := os.Stat(name)
	if err != nil {
		return Scans{Hash: hash}
	}
	scansRead.Lock()
	c, ok := scansRead.of[name]
	scansRead.Unlock()
	if ok && c.size == info.Size() && c.at.Equal(info.ModTime()) && c.scans.Hash == hash {
		return c.scans
	}
	raw, err := os.ReadFile(name)
	if err != nil {
		return Scans{Hash: hash}
	}
	s := Scans{Hash: hash, Texts: map[int]string{}, Missed: map[int]string{}}
	for line := range bytes.Lines(raw) {
		var l ScanLine
		if line = bytes.TrimSpace(line); len(line) > 0 && json.Unmarshal(line, &l) == nil && l.Hash == hash {
			s.take(l)
		}
	}
	scansRead.Lock()
	if len(scansRead.of) > 500 {
		clear(scansRead.of)
	}
	scansRead.of[name] = scansAt{int64(len(raw)), info.ModTime(), s}
	scansRead.Unlock()
	return s
}

// AddScan writes a line to a file's log.
func AddScan(file string, l ScanLine) error { return addLine(scanFile(file), l) }

// addLine adds v to a file of lines, in one write. It begins with a line's
// end too, so that a line cut off before it stays alone.
func addLine(file string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(append([]byte{'\n'}, raw...), '\n'))
	return errors.Join(err, f.Close())
}

// DropScans removes what a model read of a file.
func DropScans(file string) error { return remove(scanFile(file)) }

// ScanOf is the original in the Volume at dir whose log holds an ask, under
// whatever name it has now.
func ScanOf(dir, ask string) (file string, ok bool) {
	_ = filepath.WalkDir(dir, func(log string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(log, scanSuffix) {
			return nil
		}
		if original := keptFor(log); original != "" {
			if raw, err := os.ReadFile(log); err == nil && bytes.Contains(raw, []byte(`"id":"`+ask+`"`)) {
				file = original
				return filepath.SkipAll
			}
		}
		return nil
	})
	return file, file != ""
}

// ScanRule has a Volume's scans read as they arrive.
type ScanRule struct {
	By    uint64    `json:"by,string"` // whose key or credits pay, who said so
	Pages int       `json:"pages"`     // at most, in a calendar month (UTC)
	Since time.Time `json:"since"`     // what was there before is left alone
}

// ruleFile holds, in a Volume's folder, how many pages its rule had read.
const ruleFile = ".scans.jsonl"

type ruleLine struct {
	Month string `json:"month"`
	Pages int    `json:"pages"`
}

// RulePages is how many pages the rule of the Volume at dir had read in at's
// month, and AddRulePages adds some.
func RulePages(dir string, at time.Time) (sum int) {
	f, err := os.Open(filepath.Join(dir, ruleFile))
	if err != nil {
		return 0
	}
	defer f.Close()
	for s := bufio.NewScanner(f); s.Scan(); {
		var l ruleLine
		if json.Unmarshal(s.Bytes(), &l) == nil && l.Month == month(at) {
			sum += l.Pages
		}
	}
	return sum
}

func AddRulePages(dir string, at time.Time, pages int) error {
	return addLine(filepath.Join(dir, ruleFile), ruleLine{month(at), pages})
}

func month(at time.Time) string { return at.UTC().Format("2006-01") }
