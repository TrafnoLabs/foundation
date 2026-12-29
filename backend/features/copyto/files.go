package copyto

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Docs pages, and files of a Volume.

type page struct {
	content     []byte
	words       int
	docKind     string
	set         map[string]any // what goes on its record beside the title
	cover, icon held
}

func readPage(s side, id string) (*thing, error) {
	r, err := s.record(docs.EntityPage, id)
	if err != nil {
		return nil, err
	}
	// What somebody is typing now goes too
	if s.Docs.Collab != nil {
		ref, _ := json.Marshal(map[string]string{"page": id})
		s.Docs.Collab.SettleDoc(collabservice.SettleDocArgs{ServiceArgs: s.ServiceArgs, Kind: docs.DocumentKind, Ref: ref, Within: 3 * time.Second})
	}
	raw, _, _, err := s.Docs.Document(s.ServiceArgs, id, "read") // checks the page's access
	if err != nil {
		return nil, gone
	}
	c := s.cleaner()
	doc, err := c.rich(raw)
	if err != nil {
		return nil, err
	}
	p := &page{words: docs.Words(doc), docKind: text(r["docKind"]), set: pick(r, "icon", "poemForm")}
	if p.content, err = envelope(doc); err != nil {
		return nil, err
	}
	if p.cover, err = s.held(docs.EntityPage, id, "cover", r); err != nil {
		return nil, err
	}
	if p.icon, err = s.held(docs.EntityPage, id, "iconFile", r); err != nil {
		return nil, err
	}
	th := &thing{title: text(r["title"]), is: p, goes: []string{"Its text, " + count(p.words, "word", "words") + ", with the pictures in it"}}
	if th.title == "" {
		th.title = "Untitled"
	}
	if len(p.cover.files)+len(p.icon.files)+len(pick(r, "icon")) > 0 {
		th.goes = append(th.goes, "Its cover and its icon")
	}
	th.stays = append(c.stays(), "Comments, suggestions nobody accepted yet, and earlier versions")
	if n, _ := strconv.ParseFloat(string(r["childCount"]), 64); n > 0 {
		th.stays = append(th.stays, count(int(n), "page under it", "pages under it"))
	}
	if own, err := s.find(data.Query{Entity: "docsDatabase", Where: map[string]json.RawMessage{"page": quoted(id)}, Limit: 1}); err == nil && len(own) > 0 {
		th.stays = append(th.stays, "The databases on it and their rows")
	}
	if text(r["database"]) != "" {
		th.stays = append(th.stays, "Its properties: it is a row of a database here")
	}
	th.stays = append(th.stays, "Who it is shared with and who wrote it")
	th.closed = s.Docs.VolumeClosed(s.Principal, text(r["volume"]))
	return th, nil
}

// eachVolume calls fn with every Volume the person may add to.
func (s side) eachVolume(fn func(root, dir string, m volumeservice.Marker)) {
	root := kbservice.RootFor(s.Docs.Root, s.Principal)
	volumeservice.Each(root, func(dir string, m volumeservice.Marker) bool {
		if volumeservice.May(s.ServiceArgs, root, dir, "write") {
			fn(root, dir, m)
		}
		return true
	})
}

func volumes(s side) ([]Place, error) {
	if !s.mayCreate(docs.EntityPage, map[string]any{"_id": "new"}) {
		return nil, refuse("no_place", "You may not add pages there")
	}
	var out []Place
	s.eachVolume(func(root, dir string, m volumeservice.Marker) {
		out = append(out, Place{ID: num(m.ID), Name: volumeservice.Rel(root, dir), Closed: m.Closed})
	})
	return out, nil
}

func writePage(from, to side, place string, th *thing) (string, []string, error) {
	p, id := th.is.(*page), num(features.NewTSID())
	var refs []records.FileRef
	var left []string
	for field, h := range map[string]held{"cover": p.cover, "iconFile": p.icon} {
		got, not, err := h.bring(from, to)
		refs, left = append(refs, got...), append(left, not...)
		if err != nil {
			to.drop(refs)
			return "", nil, err
		}
		if len(got) > 0 {
			p.set[field] = got[0]
		}
	}
	f, err := to.Docs.CreatePageFile(to.ServiceArgs, place, id, p.content)
	if err != nil {
		to.drop(refs)
		return "", nil, refuse("refused", err.Error())
	}
	args := map[string]any{"volume": place, "file": f, "title": th.title, "words": p.words}
	if p.docKind != "" {
		args["docKind"] = p.docKind
	}
	ops := []live.Op{op("docs.page.add", id, args)}
	if len(p.set) > 0 {
		ops = append(ops, op("record.update", id, map[string]any{"entity": docs.EntityPage, "set": p.set}))
	}
	if err := to.commit(docs.AppID, ops...); err != nil {
		to.drop(refs)
		if rm := to.Docs.RemovePageFile(to.ServiceArgs, f); rm != nil {
			log.Warn(to.Context(), "the file of a page that was not made stays: %v", rm)
		}
		return "", nil, err
	}
	return "workbench:docsPage/" + id, left, nil
}

type file struct {
	at      *kbservice.VolumePath
	kind    volumeservice.FileType
	name    string // without its extension
	content []byte // a file made here, cleaned; one added as it is is read again
}

func readFile(s side, id string) (*thing, error) {
	segs := strings.Split(strings.Trim(id, "/"), "/")
	base, typ, ok := kbservice.SplitFile(segs[len(segs)-1])
	kind, known := volumeservice.FileTypeOf(typ)
	if !ok || !known {
		return nil, gone
	}
	at := kbservice.NewVolumePath().Folder(segs[:len(segs)-1]...).Folder(base).Type(typ)
	rel, err := at.Build()
	if err != nil {
		return nil, gone
	}
	root := volumeservice.Locate(s.Docs.Root, s.Principal, rel)
	abs := filepath.Join(root, rel)
	dir := filepath.Dir(abs)
	if m, in := volumeservice.VolumeOf(root, dir); !in || m.ID == 0 || !volumeservice.May(s.ServiceArgs, root, dir, "read") {
		return nil, gone
	}
	info, err := os.Stat(abs)
	if err != nil || info.IsDir() {
		return nil, gone
	}
	f := &file{at: at, kind: kind, name: base}
	th := &thing{title: base, is: f, closed: volumeservice.ClosedToAI(root, dir)}
	if !kind.Make {
		th.goes = []string{"The file as it is, " + sized(info.Size()) + ", with everything in it"}
		return th, nil
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	c := s.cleaner()
	switch kind.ID {
	case "markdown":
		f.content, th.goes = []byte(c.markdown(string(raw))), []string{"Its text"}
	case "document":
		doc, err := c.rich(raw)
		if err != nil {
			return nil, err
		}
		if f.content, err = envelope(doc); err != nil {
			return nil, err
		}
		th.goes = []string{"Its text, " + count(docs.Words(doc), "word", "words") + ", with the pictures in it"}
		th.stays = []string{"Suggestions nobody accepted yet"}
	case "sheet":
		if f.content, err = c.sheet(raw); err != nil {
			return nil, err
		}
		th.goes = []string{"Its sheets, their formulas, looks and charts"}
	default:
		return nil, fmt.Errorf("a file of the type %s is not copied yet", kind.ID)
	}
	th.stays = append(c.stays(), th.stays...)
	return th, nil
}

func sized(n int64) string {
	if n < 1<<20 {
		return fmt.Sprintf("%d KB", (n+1023)>>10)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// mostFolders bounds what there is to choose from.
const mostFolders = 500

func folders(s side) ([]Place, error) {
	var out []Place
	s.eachVolume(func(root, dir string, m volumeservice.Marker) {
		_ = filepath.WalkDir(dir, func(at string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			// Dotted ones are the server's, and pages are kept by Docs
			if at != dir && (strings.HasPrefix(d.Name(), ".") || at == filepath.Join(dir, docs.PagesFolder)) {
				return filepath.SkipDir
			}
			if len(out) == mostFolders {
				return filepath.SkipAll
			}
			rel := volumeservice.Rel(root, at)
			out = append(out, Place{ID: rel, Name: rel, Closed: m.Closed})
			return nil
		})
	})
	return out, nil
}

func writeFile(from, to side, place string, th *thing) (string, []string, error) {
	f := th.is.(*file)
	in := strings.Split(place, "/")
	link := func(name string) string {
		full := *kbservice.NewVolumePath().Folder(append(in, name)...).Type(f.kind.ID)
		rel, _ := full.Build()
		return "workbench:file/" + url.PathEscape(path.Clean(filepath.ToSlash(rel)))
	}
	if !f.kind.Make {
		name, err := upload(from, to, f, in)
		return link(name), nil, err
	}
	for n := 1; n <= 100; n++ {
		name := f.name
		if n > 1 {
			name = fmt.Sprintf("%s %d", f.name, n)
		}
		r := to.Docs.Volumes.CreateFile(volumeservice.CreateFileArgs{ServiceArgs: to.ServiceArgs, Path: *kbservice.NewVolumePath().Folder(append(in, name)...), Type: f.kind.ID, Content: string(f.content)})
		if r.Common.Code < 300 {
			return link(name), nil, nil
		}
		if r.Common.ErrorCode != "file_exists" {
			return "", nil, answered(r.Common)
		}
	}
	return "", nil, refuse("refused", "There are a hundred files of that name there")
}

func answered(r features.ServiceResponse) error {
	if r.Code < 500 {
		return refuse("refused", r.Message)
	}
	return errors.New(r.Message)
}

// upload puts a PDF or Word file there as somebody adds one, in pieces.
func upload(from, to side, f *file, in []string) (name string, err error) {
	r := from.Docs.Volumes.ReadFile(volumeservice.ReadFileArgs{ServiceArgs: from.ServiceArgs, Path: *f.at, Type: f.kind.ID})
	if r.Common.Code != http.StatusOK {
		return "", answered(r.Common)
	}
	defer r.Content.Close()
	id, folder := num(features.NewTSID()), *kbservice.NewVolumePath().Folder(in...)
	size := r.Entry.Size
	for i := 0; int64(i)*volumeservice.PieceSize < size; i++ {
		p := to.Docs.Volumes.UploadPiece(volumeservice.UploadPieceArgs{ServiceArgs: to.ServiceArgs, Path: folder, Upload: id, Index: i, Content: io.LimitReader(r.Content, volumeservice.PieceSize)})
		if p.Common.Code >= 300 {
			return "", answered(p.Common)
		}
	}
	a := to.Docs.Volumes.AddFile(volumeservice.AddFileArgs{ServiceArgs: to.ServiceArgs, Path: folder, Name: r.Name, Upload: id, Size: size, Taken: volumeservice.TakenBoth})
	if a.Common.Code >= 300 {
		return "", answered(a.Common)
	}
	return a.File.Name, nil
}
