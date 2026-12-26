package drive

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
)

// What a listed file is.
const (
	KindDocument = "document"
	KindFile     = "file"
	KindOther    = "other"
)

const (
	folderType   = "application/vnd.google-apps.folder"
	shortcutType = "application/vnd.google-apps.shortcut"
	googlePrefix = "application/vnd.google-apps."
	metaFields   = "id,name,mimeType,modifiedTime,size,parents,shortcutDetails(targetId,targetMimeType)"
	// folders asked about in one request: Drive's queries have a length limit
	foldersAtOnce = 25
)

// FolderFile is a file as listFolder gives it.
type FolderFile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Folder   string `json:"folder"`
	Kind     string `json:"kind"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

// Folder is listFolder's result.
type Folder struct {
	ID    string       `json:"id"`
	Name  string       `json:"name"`
	Files []FolderFile `json:"files"`
	More  bool         `json:"more"`
}

// meta is a file as Drive describes it.
type meta struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	MimeType string   `json:"mimeType"`
	Modified string   `json:"modifiedTime"`
	Size     string   `json:"size"`
	Parents  []string `json:"parents"`
	Shortcut struct {
		ID       string `json:"targetId"`
		MimeType string `json:"targetMimeType"`
	} `json:"shortcutDetails"`
}

var (
	inPath = regexp.MustCompile(`/(?:folders|d)/([A-Za-z0-9_-]+)`)
	bareID = regexp.MustCompile(`^[A-Za-z0-9_-]{5,}$`)
)

// ParseLink reads the id, and the resource key an older link carries, from
// a link to a folder or a file as a person copies it, or from an id alone.
func ParseLink(link string) (id, key string, ok bool) {
	link = strings.TrimSpace(link)
	if bareID.MatchString(link) {
		return link, "", true
	}
	if !strings.Contains(link, "://") {
		link = "https://" + link
	}
	u, err := url.Parse(link)
	if err != nil || u.Host != "drive.google.com" && u.Host != "docs.google.com" {
		return "", "", false
	}
	key = u.Query().Get("resourcekey")
	if key != "" && !bareID.MatchString(key) {
		key = ""
	}
	if m := inPath.FindStringSubmatch(u.Path); m != nil {
		return m[1], key, true
	}
	if id = u.Query().Get("id"); bareID.MatchString(id) {
		return id, key, true
	}
	return "", "", false
}

// endings are given to a file whose name has none, by what Drive says
// it is, so that what reads it later knows.
var endings = map[string]string{DocxType: ".docx", "text/plain": ".txt", "text/markdown": ".md", "application/zip": ".zip"}

func (m meta) kind() string {
	switch {
	case m.MimeType == GoogleDocType:
		return KindDocument
	case strings.HasPrefix(m.MimeType, googlePrefix):
		return KindOther
	}
	return KindFile
}

// fileName is a file's name as download stores it.
func (m meta) fileName() string {
	name := strings.TrimSpace(strings.ReplaceAll(m.Name, "/", "-"))
	if name == "" {
		name = "Untitled"
	}
	if m.MimeType == GoogleDocType {
		return name + ".docx"
	}
	if path.Ext(name) == "" {
		name += endings[m.MimeType]
	}
	return name
}

func (s *session) meta(ctx adapter.Context, id string) (meta, error) {
	var m meta
	err := s.getJSON(ctx, "/files/"+url.PathEscape(id)+"?supportsAllDrives=true&fields="+url.QueryEscape(metaFields), &m)
	return m, err
}

// folder lists a folder's files with those of every folder under it, level
// by level. A shortcut stands for what it points at, unless that is in the
// folder too; a folder reached twice, as by a shortcut to one that holds it,
// is looked in once.
func (s *session) folder(ctx adapter.Context, link string) (Folder, error) {
	id, key, ok := ParseLink(link)
	if !ok {
		return Folder{}, connectors.Errorf(connectors.CodeInvalid, "that is not a link to a Google Drive folder: open the folder in Drive and copy its address")
	}
	if key != "" {
		// a session answers several calls at once, so the key is this call's
		with := *s
		with.keys = id + "/" + key
		s = &with
	}
	root, err := s.meta(ctx, id)
	if err == nil && root.MimeType == shortcutType {
		root, err = s.meta(ctx, root.Shortcut.ID)
	}
	if err != nil {
		return Folder{}, err
	}
	out := Folder{ID: root.ID, Name: root.Name, Files: []FolderFile{}}
	add := func(m meta, folder string) {
		size, _ := strconv.ParseInt(m.Size, 10, 64)
		out.Files = append(out.Files, FolderFile{ID: m.ID, Name: m.fileName(), Folder: folder, Kind: m.kind(), Size: size, Modified: m.Modified})
	}
	if root.MimeType != folderType {
		add(root, "")
		return out, nil
	}
	type found struct {
		meta
		in string // the path of the folder it is in
	}
	where := map[string]string{root.ID: ""} // each folder looked in, and its path under the root
	placed := map[string]bool{}
	level := []string{root.ID}
	var pointed []found // shortcuts, taken once all that is really in the folder is
	take := func(m found) bool {
		if m.MimeType == folderType {
			if _, ok := where[m.ID]; !ok {
				where[m.ID] = path.Join(m.in, strings.ReplaceAll(m.Name, "/", "-"))
				level = append(level, m.ID)
			}
			return true
		}
		if placed[m.ID] {
			return true
		}
		if len(out.Files) >= MaxFolderFiles {
			out.More = true
			return false
		}
		placed[m.ID] = true
		add(m.meta, m.in)
		return true
	}
	for len(level) > 0 || len(pointed) > 0 {
		if len(level) == 0 {
			ms := pointed
			pointed = nil
			for _, m := range ms {
				if m.ID, m.MimeType, m.Size = m.Shortcut.ID, m.Shortcut.MimeType, ""; m.ID != "" && !take(m) {
					return out, nil
				}
			}
			continue
		}
		some := level[:min(foldersAtOnce, len(level))]
		level = level[len(some):]
		ms, err := s.in(ctx, some)
		if err != nil {
			return Folder{}, err
		}
		for _, m := range ms {
			i := slices.IndexFunc(m.Parents, func(p string) bool { return slices.Contains(some, p) })
			if i < 0 {
				continue
			}
			f := found{m, where[m.Parents[i]]}
			if m.MimeType == shortcutType {
				pointed = append(pointed, f)
			} else if !take(f) {
				return out, nil
			}
		}
	}
	return out, nil
}

// in lists what is directly in some folders, by name, every page of it.
func (s *session) in(ctx adapter.Context, folders []string) ([]meta, error) {
	q := make([]string, len(folders))
	for i, id := range folders {
		q[i] = "'" + id + "' in parents"
	}
	v := url.Values{"q": {"(" + strings.Join(q, " or ") + ") and trashed = false"}, "orderBy": {"name_natural"}, "pageSize": {"1000"},
		"fields": {"nextPageToken,files(" + metaFields + ")"}, "supportsAllDrives": {"true"}, "includeItemsFromAllDrives": {"true"}}
	var out []meta
	for {
		var page struct {
			Next  string `json:"nextPageToken"`
			Files []meta `json:"files"`
		}
		if err := s.getJSON(ctx, "/files?"+v.Encode(), &page); err != nil {
			return nil, err
		}
		out = append(out, page.Files...)
		if page.Next == "" || len(out) > 2*MaxFolderFiles {
			return out, nil
		}
		v.Set("pageToken", page.Next)
	}
}

// download takes a copy of a file: a Google document as Word, the rest as
// they are.
func (s *session) download(ctx adapter.Context, id string) (Exported, error) {
	if s.o.Files == nil || s.o.Files() == nil {
		return Exported{}, connectors.Errorf(connectors.CodeUnavailable, "there is no file store to keep the file in")
	}
	m, err := s.meta(ctx, id)
	if err != nil {
		return Exported{}, err
	}
	at, ctype, limit := "/files/"+url.PathEscape(m.ID)+"?alt=media&supportsAllDrives=true", m.MimeType, int64(MaxDownloadBytes)
	switch m.kind() {
	case KindDocument:
		at, ctype, limit = "/files/"+url.PathEscape(m.ID)+"/export?mimeType="+url.QueryEscape(DocxType), DocxType, MaxExportBytes
	case KindOther:
		return Exported{}, connectors.Errorf(connectors.CodeInvalid, "%q is neither a document nor a file", m.Name)
	}
	name := m.fileName()
	ref, err := s.keep(ctx, at, name, ctype, limit)
	if err != nil {
		return Exported{}, err
	}
	return Exported{File: ref, Name: name, Modified: m.Modified}, nil
}
