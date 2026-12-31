package kblive

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// File is one file as kb.files lists it.
type File struct {
	Path     string    `json:"path"` // from the knowledge base root, with '/' and its extension
	Name     string    `json:"name"` // without the extension
	Type     string    `json:"type"`
	Library  string    `json:"library"`          // its Volume's path
	Folder   string    `json:"folder,omitempty"` // from the Volume down
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	Writes   bool      `json:"writes,omitempty"` // the person may change, rename and delete it
}

// Files is what kb.files answers.
type Files struct {
	Files []File `json:"files"`
	More  bool   `json:"more"` // there are others than the MostFiles changed last
}

// EveryFiles is how often kb.files looks at the disk again.
var EveryFiles = 5 * time.Second

// MostFiles is the most files listed besides those asked for by path.
const MostFiles = 300

type filesParams struct {
	Kind   string   `json:"kind"`
	Search string   `json:"search"`
	Paths  []string `json:"paths"`
}

// ContributeFiles registers kb.files (forge 89n), what the workbench's Files
// lists: the files of every Volume the person may read.
func ContributeFiles(reg *extensions.Registry, root func() string) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "kb.files", Source: "kb"}, Title: "Files in Libraries",
		Description: "The files in the Libraries of their tenant the person may read, the last changed first: {files: [{path, name, type, library, folder, size, modified, writes?}], more}. At most 300, with more true when there are others; those named in paths are always among them. Files of a mirrored repository or a managed Library come only when searched for or named, and pages of Docs never.",
		Params: json.RawMessage(`{"type":"object","properties":{
  "kind":{"type":"string","description":"Only files of this type: markdown, document, sheet, pdf or word"},
  "search":{"type":"string","maxLength":200,"description":"Only files with each of these words in their name, Library or folder"},
  "paths":{"type":"array","maxItems":200,"items":{"type":"string"},"description":"Files to list however long ago they changed, by path from the knowledge base root with their extension"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{}`), json.RawMessage(`{"kind":"sheet","search":"budget"}`)},
		Model:    live.ModelNever,
		Run: func(f live.Feed) error {
			var params filesParams
			if err := json.Unmarshal(f.Params(), &params); err != nil {
				return err
			}
			look := func() Files { return filesOf(f.Args(), root(), params) }
			last := look()
			f.Snapshot(last, live.Position{})
			tick := time.NewTicker(EveryFiles)
			defer tick.Stop()
			for {
				select {
				case <-f.Context().Done():
					return nil
				case <-tick.C:
					if v := look(); !reflect.DeepEqual(v, last) {
						last = v
						raw, _ := json.Marshal(v)
						f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
					}
				}
			}
		},
	})
}

func filesOf(args features.ServiceArgs, base string, params filesParams) Files {
	out := Files{Files: []File{}}
	if base == "" {
		return out
	}
	root := kbservice.RootFor(base, args.Principal)
	named := map[string]bool{}
	for _, p := range params.Paths {
		named[p] = true
	}
	words := strings.Fields(strings.ToLower(params.Search))
	var asked, others []File
	for _, v := range Readable(authz.WithoutVouchers(args.Context()), args.Principal, root) {
		dir := filepath.Join(root, filepath.FromSlash(v.Path))
		marker, err := volumeservice.ReadMarker(dir)
		if err != nil {
			continue
		}
		quiet := marker.Mirror != nil || marker.Managed != nil
		if quiet && len(words) == 0 && len(named) == 0 {
			continue
		}
		volumeservice.EachFile(dir, func(file string) {
			name, typ, _ := kbservice.SplitFile(filepath.Base(file))
			if t, ok := volumeservice.FileTypeOf(typ); !ok || params.Kind != "" && params.Kind != t.ID || volumeservice.IsPage(file) {
				return
			}
			e := File{Path: volumeservice.Rel(root, file), Name: name, Type: typ, Library: v.Path, Writes: v.Writes}
			if e.Folder = path.Dir(volumeservice.Rel(dir, file)); e.Folder == "." {
				e.Folder = ""
			}
			said := strings.ToLower(name + " " + v.Path + " " + e.Folder)
			for _, w := range words {
				if !strings.Contains(said, w) {
					return
				}
			}
			wanted := named[e.Path]
			if quiet && !wanted && len(words) == 0 {
				return
			}
			info, err := os.Stat(file)
			if err != nil {
				return
			}
			e.Size, e.Modified = info.Size(), info.ModTime().UTC()
			if wanted {
				asked = append(asked, e)
			} else {
				others = append(others, e)
			}
		})
	}
	newest := func(files []File) {
		sort.SliceStable(files, func(i, j int) bool { return files[i].Modified.After(files[j].Modified) })
	}
	newest(others)
	if len(others) > MostFiles {
		others, out.More = others[:MostFiles], true
	}
	out.Files = append(append(out.Files, asked...), others...)
	newest(out.Files)
	return out
}
