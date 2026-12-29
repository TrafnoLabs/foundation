package library

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Every is how often the library queries look again: a Volume's files are
// folders and files on disk, which no stream announces, and a space's
// attachments or roles may change.
var Every = 5 * time.Second

// MaxFileBytes bounds a file nexus.space.file shows.
const MaxFileBytes = 2 << 20

// Contribute registers the library's queries.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	ContributeSearch(reg, deps)
	ContributeQuotes(reg, deps)
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "nexus.space.library", Source: "nexus"}, Title: "A space's library",
		Description: "The Volumes a Nexus space attaches, read only (forge 68s-2), for whoever reads the space, guests included: {space, volumes: [{id, title, name}], volume, path, folders: [{name, path}], files: [{name, path, type}], left, refused}. Given volume (one the space attaches) and path (a folder in it, empty for its top), that folder's subfolders and markdown and document files, by name. Of the Axiom Documentation, the guides of applications the reader has not installed in any tenant of theirs are left out unless all is true, and left is how many those are in all the space's Volumes. refused says why there is nothing, such as a space the caller does not read or a Volume it no longer attaches.",
		Params:      json.RawMessage(`{"type":"object","properties":{"space":{"type":"string","description":"The space's id"},"volume":{"type":"string","description":"An attached Volume's id, to list one of its folders"},"path":{"type":"string","description":"A folder in the Volume, with '/', empty for its top"},"all":{"type":"boolean","description":"Also the documentation's guides of applications the reader has not installed (forge 170j-12)"}},"required":["space"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"space":"1797000000000000001","volume":"1797000000000000002","path":"guides"}`)},
		Guests:      true,
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct {
				Space, Volume, Path string
				All                 bool
			}
			_ = json.Unmarshal(f.Params(), &p)
			return poll(f, func(ctx context.Context) any {
				return Library(ctx, deps(), f.Args().Principal, p.Space, p.Volume, p.Path, p.All)
			})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "nexus.space.file", Source: "nexus"}, Title: "A file in a space's library",
		Description: "A saved file of a Volume a Nexus space attaches (forge 68s-2), read only, for whoever reads the space, guests included: {space, volume, path, name, type, text, outline: [{level, title, line}], modifiedAt, source, refused}. text is the file's Markdown (a document's derived Markdown), never the live room's; line counts from 1. The Axiom Documentation's list of guides leaves out those of applications the reader has not installed, unless all is true. refused says why there is no file.",
		Params:      json.RawMessage(`{"type":"object","properties":{"space":{"type":"string","description":"The space's id"},"volume":{"type":"string","description":"An attached Volume's id"},"path":{"type":"string","description":"The file in the Volume, with '/', e.g. guides/welcome.md"},"all":{"type":"boolean","description":"Also the documentation's guides of applications the reader has not installed (forge 170j-12)"}},"required":["space","volume","path"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"space":"1797000000000000001","volume":"1797000000000000002","path":"guides/welcome.md"}`)},
		Guests:      true,
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct {
				Space, Volume, Path string
				All                 bool
			}
			_ = json.Unmarshal(f.Params(), &p)
			return poll(f, func(ctx context.Context) any {
				return File(ctx, deps(), f.Args().Principal, p.Space, p.Volume, p.Path, p.All)
			})
		},
	})
}

// poll sends read's value, then again whenever it changes.
func poll(f live.Feed, read func(ctx context.Context) any) error {
	last := read(f.Context())
	f.Snapshot(last, live.Position{})
	tick := time.NewTicker(Every)
	defer tick.Stop()
	for {
		select {
		case <-f.Context().Done():
			return nil
		case <-tick.C:
			if v := read(f.Context()); !reflect.DeepEqual(v, last) {
				last = v
				raw, _ := json.Marshal(v)
				f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
			}
		}
	}
}

// Entry is a folder or file in a library listing.
type Entry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type,omitempty"`
}

// VolumeRef is an attached Volume.
type VolumeRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Name  string `json:"name"`
}

// Listing is nexus.space.library's value.
type Listing struct {
	Space   string      `json:"space"`
	Volumes []VolumeRef `json:"volumes"`
	Volume  string      `json:"volume,omitempty"`
	Path    string      `json:"path"`
	Folders []Entry     `json:"folders"`
	Files   []Entry     `json:"files"`
	Refused string      `json:"refused,omitempty"`
	// Left is how many of the Volumes' guides are about applications the
	// reader has not got (forge 170j-12), whether or not they are shown.
	Left int `json:"left"`
	// Attach tells whether the caller may attach and detach the space's
	// Volumes (forge 68s-3): its owners or a tenant administrator.
	Attach bool `json:"attach,omitempty"`
}

// opened is a space p reads with its attached Volumes' folders.
type opened struct {
	root    string
	volumes []VolumeRef
	dirs    map[string]string
	attach  bool
}

// open reads the space as p and finds its Volumes in p's tenant's root.
func open(ctx context.Context, d Deps, p features.Principal, space string) (*opened, string) {
	if !live.ValidToken(space) {
		return nil, "there is no such space"
	}
	if d.Records.Bus == nil || d.Root == "" {
		return nil, "libraries are not available here"
	}
	if !mayRead(ctx, d, p, space) {
		return nil, "there is no such space, or you have no role in it"
	}
	r, _, err := data.Get(features.ServiceArgs{Ctx: ctx, Principal: p}, d.Records, entitySpace, space)
	if err != nil || r == nil {
		return nil, "there is no such space"
	}
	o := &opened{root: kbservice.RootFor(d.Root, p), dirs: map[string]string{}, attach: MayAttach(ctx, p, r)}
	ids := Attached(r)
	titles := Titles(r)
	found := volumeDirs(o.root, ids)
	for _, id := range ids {
		dir, ok := found[id]
		if !ok {
			continue // removed from the knowledge base since
		}
		if dataclass.IsForModel(ctx) && volumeservice.ClosedToAI(dir, dir) {
			continue // to a model outside Axiom it is not here (forge 77g-1)
		}
		o.dirs[id] = dir
		title := strings.TrimSpace(titles[id])
		if title == "" {
			title = filepath.Base(dir)
		}
		o.volumes = append(o.volumes, VolumeRef{ID: id, Title: title, Name: filepath.Base(dir)})
	}
	if o.volumes == nil {
		o.volumes = []VolumeRef{}
	}
	return o, ""
}

// volumeDirs finds the folders of these Volume ids under root.
func volumeDirs(root string, ids []string) map[string]string {
	want := map[uint64]string{}
	for _, id := range ids {
		if n, err := strconv.ParseUint(id, 10, 64); err == nil {
			want[n] = id
		}
	}
	out := map[string]string{}
	if len(want) == 0 {
		return out
	}
	_ = filepath.WalkDir(root, func(dir string, e fs.DirEntry, err error) error {
		if err != nil || !e.IsDir() {
			return nil
		}
		if dir != root && strings.HasPrefix(e.Name(), ".") {
			return filepath.SkipDir
		}
		if m, err := volumeservice.ReadMarker(dir); err == nil {
			if id, ok := want[m.ID]; ok {
				out[id] = dir
			}
			return filepath.SkipDir // Volumes do not nest
		}
		return nil
	})
	return out
}

var badSegment = regexp.MustCompile(`^\.|[\\]`)

// inside is rel (with '/') under dir, or false for a path leaving it or
// naming a dotted entry.
func inside(dir, rel string) (string, bool) {
	rel = strings.Trim(rel, "/")
	if rel == "" {
		return dir, true
	}
	clean := path.Clean(rel)
	if clean != rel || strings.HasPrefix(clean, "..") {
		return "", false
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == "" || badSegment.MatchString(seg) {
			return "", false
		}
	}
	return filepath.Join(dir, filepath.FromSlash(clean)), true
}

// Library is nexus.space.library's value for p.
func Library(ctx context.Context, d Deps, p features.Principal, space, volume, folder string, all bool) Listing {
	out := Listing{Space: space, Volumes: []VolumeRef{}, Folders: []Entry{}, Files: []Entry{}, Path: strings.Trim(folder, "/")}
	o, why := open(ctx, d, p, space)
	if o == nil {
		out.Refused = why
		return out
	}
	out.Volumes = o.volumes
	out.Attach = o.attach
	for _, dir := range o.dirs {
		out.Left += len(d.Guides.Under(ctx, p, dir))
	}
	if volume == "" {
		return out
	}
	out.Volume = volume
	dir, ok := o.dirs[volume]
	if !ok {
		out.Refused = "the space does not hold this Volume"
		return out
	}
	at, ok := inside(dir, folder)
	if !ok {
		out.Refused = "there is no such folder"
		return out
	}
	var left []string
	if !all {
		left = d.Guides.Under(ctx, p, dir)
	}
	entries, err := os.ReadDir(at)
	if err != nil {
		out.Refused = "there is no such folder"
		return out
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		rel := path.Join(out.Path, name)
		if out.Path == "" && volumeservice.InGuide(left, name) {
			continue
		}
		if e.IsDir() {
			if _, err := volumeservice.ReadMarker(filepath.Join(at, name)); err == nil {
				continue
			}
			out.Folders = append(out.Folders, Entry{Name: name, Path: rel})
			continue
		}
		if base, t, ok := kbservice.SplitFile(name); ok && volumeservice.IsText(t) {
			out.Files = append(out.Files, Entry{Name: base, Path: rel, Type: t})
		}
	}
	sort.Slice(out.Folders, func(i, j int) bool {
		return strings.ToLower(out.Folders[i].Name) < strings.ToLower(out.Folders[j].Name)
	})
	sort.Slice(out.Files, func(i, j int) bool { return strings.ToLower(out.Files[i].Name) < strings.ToLower(out.Files[j].Name) })
	return out
}

// Heading is one line of a file's outline.
type Heading struct {
	Level int    `json:"level"`
	Title string `json:"title"`
	Line  int    `json:"line"`
}

// Shown is nexus.space.file's value.
type Shown struct {
	Space      string    `json:"space"`
	Volume     string    `json:"volume"`
	Path       string    `json:"path"`
	Name       string    `json:"name,omitempty"`
	Type       string    `json:"type,omitempty"`
	Text       string    `json:"text"`
	Outline    []Heading `json:"outline"`
	ModifiedAt string    `json:"modifiedAt,omitempty"`
	Refused    string    `json:"refused,omitempty"`
	// Source is the link a quote of the file names (forge 68t-1)
	Source string `json:"source,omitempty"`
}

// File is nexus.space.file's value for p: the saved file, never its room.
func File(ctx context.Context, d Deps, p features.Principal, space, volume, file string, all bool) Shown {
	out := Shown{Space: space, Volume: volume, Path: strings.Trim(file, "/"), Outline: []Heading{}}
	o, why := open(ctx, d, p, space)
	if o == nil {
		out.Refused = why
		return out
	}
	dir, ok := o.dirs[volume]
	if !ok {
		out.Refused = "the space does not hold this Volume"
		return out
	}
	at, ok := inside(dir, file)
	base, t, known := kbservice.SplitFile(path.Base(out.Path))
	if !ok || out.Path == "" || !known || !volumeservice.IsText(t) {
		out.Refused = "there is no such file"
		return out
	}
	st, err := os.Stat(at)
	if err != nil || st.IsDir() {
		out.Refused = "there is no such file"
		return out
	}
	content, err := volumeservice.ReadSource(at) // what a PDF or Word file was read to say (forge 84b-3)
	if unread := (*volumeservice.NotRead)(nil); errors.As(err, &unread) {
		out.Name, out.Type, out.Refused = base, t, unread.Error()
		return out
	}
	if len(content) > MaxFileBytes {
		out.Refused = "the file is too large to show"
		return out
	}
	if err != nil {
		out.Refused = "there is no such file"
		return out
	}
	text, err := volumeservice.TextOf(t, content)
	if err != nil {
		log.With("path", out.Path).Info(ctx, "a library file could not be read: %v", err)
		out.Refused = "the file could not be read"
		return out
	}
	if out.Path == volumeservice.IndexFile && !all {
		text = volumeservice.WithoutGuides(text, d.Guides.Under(ctx, p, dir))
	}
	out.Name, out.Type, out.Text = base, t, text
	out.Outline = Outline(text)
	out.ModifiedAt = st.ModTime().UTC().Format(time.RFC3339)
	out.Source = QuoteSourceOf(space, volume, out.Path)
	return out
}

// Outline is the Markdown's ATX headings, outside fenced code.
func Outline(text string) []Heading {
	out := []Heading{}
	fence := ""
	for i, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			if fence == "" {
				fence = t[:3]
			} else if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		if fence != "" || !strings.HasPrefix(t, "#") {
			continue
		}
		level := len(t) - len(strings.TrimLeft(t, "#"))
		if level > 6 || len(t) == level || t[level] != ' ' {
			continue
		}
		if title := strings.TrimSpace(strings.TrimRight(t[level:], "# ")); title != "" {
			out = append(out, Heading{Level: level, Title: title, Line: i + 1})
		}
	}
	return out
}

// MayAttach tells whether p may attach Volumes to the space r, as
// nexus.space.setVolumes decides (forge 68s-2): whoever the space lets
// (space.manageLibrary, every owner's; forge 68x-3), the tenant's Owner or
// an Administrator, never a guest (authz.IsOutsider).
func MayAttach(ctx context.Context, p features.Principal, r data.Record) bool {
	if authz.IsOutsider(p) || p.UserID == 0 {
		return false
	}
	if authz.May(ctx, p, "space.manageLibrary", str(r["_id"])) || authz.IsOwner(ctx, p) {
		return true
	}
	return authz.HoldsRole(ctx, p, "5") || authz.HoldsRole(ctx, p, "6")
}
