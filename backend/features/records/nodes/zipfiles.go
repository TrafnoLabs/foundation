package recordsnodes

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	recordssettings "github.com/SgtFlame/foundation/backend/features/records/settings"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// ZipFilesID is the Zip files node (forge 55l-2).
const ZipFilesID = "records.zipFiles"

const (
	// maxZipItems bounds one node's work.
	maxZipItems = 10000
	// zipOverhead is kept free for a zip's own bookkeeping of an entry
	zipOverhead = 1 << 10
)

// ZipItem is one file to put in: a text, or a file a record holds.
type ZipItem struct {
	Path string `json:"path"`
	Text string `json:"text"`
	File *struct {
		ID     string      `json:"id"`
		HeldBy data.HeldBy `json:"heldBy"`
	} `json:"file"`
}

func contributeZipFiles(reg *extensions.Registry, deps func() data.Deps) {
	node(reg, 688, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ZipFilesID}, Title: "Zip files",
		Kinds:       []string{livenodes.KindAction, uinodes.KindHandler},
		External:    true, // the object store, which a sandboxed run leaves alone
		Sample:      cognition.Values{"files": []any{map[string]any{"id": "sample", "name": "sample.zip", "size": 0, "contentType": "application/zip"}}, "problems": []any{}},
		Tags:        []string{"zip", "export", "download", "archive", "files", "bundle"},
		Description: "Packs texts, such as Format CSV's, and files that records hold into a zip kept for an entity type's file fields, for an export somebody downloads. When they are more than one file may hold (the records section's maxFileMB) it makes several, name-1.zip, name-2.zip and so on, in the order given, so put what matters most first. The run's principal must read each record whose file it takes (its row rule included). Two items at one path are told apart by a number; a file that is gone or too large is left out and named in problems. Set the references it gives with record.create or record.update. Not in command graphs, which may be decided more than once.",
		Example:     "Zip files of a year's expenses as CSV and their receipts, then Send command record.update {set: {files}}",
		Examples:    cognition.ConfigExample(ZipFilesID, `{"entity":"report"}`),
		Config:      json.RawMessage(`{"type":"object","properties":{` + entityConfig + `},"required":["entity"]}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("name", "Name", "string", "The zip's name, e.g. books-2026.zip"),
				cognition.DataPin("items", "Items", "json", "What goes in: [{path: books/invoices.csv, text}] or [{path, file: {id, heldBy: {entity, record, field}}}]")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("files", "Files", "json", "The zips' references, as a list of files takes them; usually one"),
				cognition.DataPin("problems", "Problems", "json", "Why each file left out is not in it")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Entity string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			name, _ := cognition.Get[string](in, "name")
			items, err := cognition.Get[[]ZipItem](in, "items")
			if err != nil {
				return nil, "", fmt.Errorf("items: %w", err)
			}
			if len(items) > maxZipItems {
				return nil, "", fmt.Errorf("%d files are more than the %d zipped at once", len(items), maxZipItems)
			}
			d := deps()
			limit := int64(recordssettings.Defaults.MaxFileMB) << 20
			if d.Settings != nil {
				limit = int64(d.Settings(x.ServiceArgs).MaxFileMB) << 20
			}
			refs, problems, err := zipFiles(items, name, limit,
				func(it ZipItem) ([]byte, string, error) {
					h := it.File.HeldBy
					_, body, problem, err := data.FileContent(x.ServiceArgs, d, h.Entity, h.Record, h.Field, it.File.ID, limit)
					return body, problem, err
				},
				func(name string, body io.Reader) (records.FileRef, error) {
					return data.Upload(x.ServiceArgs, d, c.Entity, name, "application/zip", body)
				})
			if err != nil {
				return nil, "", err
			}
			files, why := make([]any, len(refs)), make([]any, len(problems))
			for i, r := range refs {
				files[i] = plain(r)
			}
			for i, p := range problems {
				why[i] = p
			}
			return cognition.Values{"files": files, "problems": why}, cognition.Then, nil
		},
	})
}

// zipFiles packs the items into as few zips of at most limit bytes as their
// order allows, reading one file at a time.
func zipFiles(items []ZipItem, name string, limit int64, content func(ZipItem) ([]byte, string, error), keep func(string, io.Reader) (records.FileRef, error)) ([]records.FileRef, []string, error) {
	base := strings.TrimSuffix(strings.TrimSpace(name), ".zip")
	if base == "" {
		base = "files"
	}
	var done []*bytes.Buffer
	var problems []string
	buf, used, count := new(bytes.Buffer), int64(0), 0
	z := zip.NewWriter(buf)
	now := time.Now().UTC()
	finish := func() error {
		if err := z.Close(); err != nil {
			return err
		}
		done = append(done, buf)
		buf, used, count = new(bytes.Buffer), 0, 0
		z = zip.NewWriter(buf)
		return nil
	}
	taken := map[string]bool{}
	for _, it := range items {
		p := zipPath(it.Path, taken)
		body, method := []byte(it.Text), zip.Deflate
		if it.File != nil {
			b, problem, err := content(it)
			if err != nil {
				return nil, nil, err
			}
			if problem != "" {
				problems = append(problems, p+": "+problem)
				continue
			}
			body, method = b, zip.Store // photos and PDFs are packed already
		}
		// What it takes at most: a text that does not shrink grows a little
		size := int64(len(body)) + int64(len(body))/1000 + 2*int64(len(p)) + zipOverhead
		if size > limit {
			problems = append(problems, fmt.Sprintf("%s: larger than %d MB", p, limit>>20))
			continue
		}
		if count > 0 && used+size > limit {
			if err := finish(); err != nil {
				return nil, nil, err
			}
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: p, Method: method, Modified: now})
		if err != nil {
			return nil, nil, err
		}
		if _, err := w.Write(body); err != nil {
			return nil, nil, err
		}
		if err := z.Flush(); err != nil {
			return nil, nil, err
		}
		used, count = int64(buf.Len())+int64(count+1)*zipOverhead, count+1
	}
	if count > 0 || len(done) == 0 {
		if err := finish(); err != nil {
			return nil, nil, err
		}
	}
	refs := make([]records.FileRef, len(done))
	for i, b := range done {
		n := base + ".zip"
		if len(done) > 1 {
			n = fmt.Sprintf("%s-%d.zip", base, i+1)
		}
		ref, err := keep(n, bytes.NewReader(b.Bytes()))
		if err != nil {
			return nil, nil, err
		}
		refs[i] = ref
	}
	return refs, problems, nil
}

// zipPath is a path that stays inside the folder it is unpacked in, on any
// system, and is not taken yet.
func zipPath(p string, taken map[string]bool) string {
	var parts []string
	for _, s := range strings.Split(p, "/") {
		s = strings.Map(func(r rune) rune {
			if r < ' ' || strings.ContainsRune(`\:*?"<>|`, r) || r == utf8.RuneError {
				return ' '
			}
			return r
		}, s)
		s = strings.TrimRight(strings.Join(strings.Fields(s), " "), ". ")
		if s = cutName(s, 120); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		parts = []string{"file"}
	}
	dir, file := parts[:len(parts)-1], parts[len(parts)-1]
	ext := path.Ext(file)
	stem := strings.TrimSuffix(file, ext)
	if stem == "" {
		stem, ext = file, ""
	}
	for n := 1; ; n++ {
		full := path.Join(append(append([]string{}, dir...), file)...)
		if k := strings.ToLower(full); !taken[k] {
			taken[k] = true
			return full
		}
		file = fmt.Sprintf("%s (%d)%s", stem, n+1, ext)
	}
}

// cutName shortens a name to max characters, keeping its extension.
func cutName(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	ext := []rune(path.Ext(s))
	if len(ext) > 10 {
		ext = nil
	}
	return strings.TrimRight(string(r[:max-len(ext)]), ". ") + string(ext)
}
