// Package docs is the Go side of the docs library app (forge 35a-2): the
// nodes its graphs use to reach a Volume (Create page file, Remove page
// file, May use Volume) and the hook that marks a page saved when its
// document file is written. The app itself (entity types, graphs,
// manifest) is docsapp, in features/docs/app.
//
// A page's document is the Volume file pages/<pageId>.doc.json: files stay
// flat and the tree is held in the page records (35a-2 question 1), so
// moving a page never renames a file.
package docs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

// AppID is the docs library app's id.
const AppID = "docs"

// EntityPage is the page entity type's id.
const EntityPage = "docsPage"

// PagesFolder is the folder of a Volume that holds the pages' documents.
const PagesFolder = "pages"

var log = logging.In("docs")

// Deps are what the docs nodes and hooks need from the server.
type Deps struct {
	Root    string // the knowledge base root
	Volumes volumeservice.Service
	// Since forge 35b-4, for versions: the records (pages and versions,
	// read as the docs service), the file bucket keeping versions'
	// documents (records/files) and the rooms a restore goes through
	Records data.Deps
	Files   recordsfiles.Files
	Collab  collabservice.Service
	// Since forge 35d-1, for Word imports: the parse service
	Parse parseservice.Service
}

// File is a volumeFile value: a file in a Volume, path relative to it.
type File struct {
	VolumeID string `json:"volumeId"`
	Path     string `json:"path"`
}

// PageFile is the document file of a page in a Volume.
func PageFile(volumeID, pageID string) File {
	return File{VolumeID: volumeID, Path: PagesFolder + "/" + pageID + ".doc.json"}
}

// VolumeResource is a Volume's access path in p's tenant.
func VolumeResource(p features.Principal, volumeID string) string {
	return authz.Tenant(p) + "/volume:" + volumeID
}

// MayUse tells whether p holds volume.<access> ("read" or "write") on the
// Volume: the floor of every page's access (35a-2 › Access).
func MayUse(ctx context.Context, p features.Principal, volumeID, access string) bool {
	if !validID(volumeID) || (access != "read" && access != "write") {
		return false
	}
	if p.Kind == features.PrincipalApp && p.App == AppID {
		return true // the docs app's own triggers (the purge)
	}
	return authz.Check(ctx, p, "volume."+access, VolumeResource(p, volumeID)).Allowed
}

// VolumeDir finds the folder of the Volume with this id in p's tenant's
// root under base (kbservice.RootFor, forge 68s-1), by its marker;
// Volumes do not nest, and another tenant's are never found.
func VolumeDir(base string, p features.Principal, volumeID string) (string, error) {
	root := ""
	if base != "" {
		root = kbservice.RootFor(base, p)
	}
	id, err := strconv.ParseUint(volumeID, 10, 64)
	if err != nil || root == "" {
		return "", fmt.Errorf("there is no Library %q", volumeID)
	}
	found := ""
	_ = filepath.WalkDir(root, func(dir string, d fs.DirEntry, err error) error {
		if err != nil || found != "" {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			// a file (the root's dotted .tenants marker sorts before every
			// Volume): SkipDir here would skip the rest of its folder
			return nil
		}
		if dir != root && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		if m, err := volumeservice.ReadMarker(dir); err == nil {
			if m.ID == id {
				found = dir
			}
			return filepath.SkipDir
		}
		return nil
	})
	if found == "" {
		return "", fmt.Errorf("there is no Library %q", volumeID)
	}
	return found, nil
}

// folders are dir's folders from root.
func folders(root, dir string) []string {
	rel, _ := filepath.Rel(root, dir)
	if rel == "." || rel == "" {
		return nil
	}
	return strings.Split(filepath.ToSlash(rel), "/")
}

// CreatePageFile makes a page's document file through the volume service as
// args' principal (who needs volume.write), holding content (a document
// file or a bare ProseMirror doc; an empty document when empty), making
// the pages folder first when the Volume has none.
func (d Deps) CreatePageFile(args features.ServiceArgs, volumeID, pageID string, content []byte) (File, error) {
	if !validID(pageID) {
		return File{}, fmt.Errorf("%q is not a page id", pageID)
	}
	if d.Volumes == nil {
		return File{}, errors.New("there are no Libraries here")
	}
	dir, err := VolumeDir(d.Root, args.Principal, volumeID)
	if err != nil {
		return File{}, err
	}
	base := folders(kbservice.RootFor(d.Root, args.Principal), dir)
	if _, err := os.Stat(filepath.Join(dir, PagesFolder)); errors.Is(err, fs.ErrNotExist) {
		resp := d.Volumes.MakeFolder(volumeservice.MakeFolderArgs{ServiceArgs: args, Path: *kbservice.NewVolumePath().Folder(append(base, PagesFolder)...)})
		if resp.Common.Code >= 300 && resp.Common.ErrorCode != "folder_exists" {
			return File{}, errors.New(resp.Common.Message)
		}
	}
	path := kbservice.NewVolumePath().Folder(append(base, PagesFolder, pageID)...)
	resp := d.Volumes.CreateFile(volumeservice.CreateFileArgs{ServiceArgs: args, Path: *path, Type: "document", Content: string(content)})
	if resp.Common.ErrorCode == "file_exists" && len(content) > 0 {
		// A job run again after it made the file and before it added the page
		// (forge 81a-3) finds its own file: the same bytes are not a refusal
		if old, err := os.ReadFile(filepath.Join(dir, PagesFolder, pageID+".doc.json")); err == nil && bytes.Equal(old, content) {
			return PageFile(volumeID, pageID), nil
		}
	}
	if resp.Common.Code >= 300 {
		return File{}, errors.New(resp.Common.Message)
	}
	return PageFile(volumeID, pageID), nil
}

// ReadPageFile reads a page's document file (a template's) as args'
// principal, who needs volume.read on its Volume.
func (d Deps) ReadPageFile(args features.ServiceArgs, f File) ([]byte, error) {
	file, err := d.pagePath(args, f)
	if err != nil {
		return nil, err
	}
	if !MayUse(args.Context(), args.Principal, f.VolumeID, "read") {
		return nil, fmt.Errorf("you may not read Library %s", f.VolumeID)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("the page's document cannot be read")
	}
	volumeservice.Hold(args.Context(), kbservice.RootFor(d.Root, args.Principal), filepath.Dir(file))
	return raw, nil
}

// RemovePageFile deletes a page's document file (the purge of a trashed
// page), as args' principal, who needs volume.write or is the docs app.
// A file already gone is no error, so a purge run twice changes nothing.
func (d Deps) RemovePageFile(args features.ServiceArgs, f File) error {
	file, err := d.pagePath(args, f)
	if err != nil {
		return err
	}
	if !MayUse(args.Context(), args.Principal, f.VolumeID, "write") {
		return fmt.Errorf("you may not change Library %s", f.VolumeID)
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return log.Wrap(err)
	}
	return nil
}

// pagePath is the file of a page's document, refusing any other file.
func (d Deps) pagePath(args features.ServiceArgs, f File) (string, error) {
	id, ok := PageIDOf(f.Path)
	if !ok {
		return "", fmt.Errorf("%q is not a page's document", f.Path)
	}
	dir, err := VolumeDir(d.Root, args.Principal, f.VolumeID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, PagesFolder, id+".doc.json"), nil
}

// PageIDOf is the page id of a page document's path within its Volume
// (pages/<id>.doc.json).
func PageIDOf(path string) (string, bool) {
	rest, ok := strings.CutPrefix(filepath.ToSlash(path), PagesFolder+"/")
	if !ok {
		return "", false
	}
	id, ok := strings.CutSuffix(rest, ".doc.json")
	if !ok || !validID(id) {
		return "", false
	}
	return id, true
}

// Saved is a page's document file as written: its page, the file's hash
// and the pages it links to.
type Saved struct {
	Tenant uint64 // whose root holds the file (forge 68s-1)
	Page   string
	Hash   string
	Links  []string
	By     []uint64 // who edited since the last save, when the room knows (forge 35b-4)
	Words  int      // its words, suggestions left out (forge 81a-1)
	FromAI *FromAI  // what it changed about text a model wrote (forge 81d-1)
}

// SavedPage is the page whose document file an absolute path is, with the
// file's hash and links: false for any other file.
func SavedPage(root, file string) (Saved, bool) {
	tenant := features.LocalTenantID
	if t, r, ok := kbservice.TenantOfFile(root, file); ok {
		tenant, root = t, r
	}
	if filepath.Base(filepath.Dir(file)) != PagesFolder || !volumeservice.InsideVolume(root, filepath.Dir(file)) {
		return Saved{}, false
	}
	id, ok := PageIDOf(PagesFolder + "/" + filepath.Base(file))
	if !ok {
		return Saved{}, false
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return Saved{}, false
	}
	sum := sha256.Sum256(raw)
	s := Saved{Tenant: tenant, Page: id, Hash: hex.EncodeToString(sum[:]), Links: []string{}}
	if doc, err := prosemirror.Parse(raw); err == nil {
		s.Words = Words(doc)
		for _, l := range Links(doc) {
			if l != id {
				s.Links = append(s.Links, l)
			}
		}
	}
	return s, true
}

// validID is a record id: digits only.
func validID(id string) bool {
	if id == "" || len(id) > 20 {
		return false
	}
	for _, c := range id {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// The page roles (forge 35a-3), granted on one page (authz.RecordResource)
// and reaching its subpages through their ancestors.
const (
	RoleMember    = "pageMember"    // reads and changes the page and its subpages, and adds subpages
	RoleCommenter = "pageCommenter" // reads them and comments (35b-3)
	RoleGuest     = "pageGuest"     // reads them
)

// RolesFor are the page roles that give access: read, comment or write.
func RolesFor(access string) []string {
	switch access {
	case "write":
		return []string{RoleMember}
	case "comment":
		return []string{RoleMember, RoleCommenter}
	case "read":
		return []string{RoleMember, RoleCommenter, RoleGuest}
	}
	return nil
}

// PageIDs are a page's id and its ancestors', for authz.HasRole: a role on
// any of them is a role on the page. page is a page record (its _id and
// ancestors); nil gives none.
func PageIDs(page map[string]any) []string {
	if page == nil {
		return nil
	}
	var out []string
	if id := fmt.Sprint(page["_id"]); page["_id"] != nil && validID(id) {
		out = append(out, id)
	}
	switch list := page["ancestors"].(type) {
	case []any:
		for _, a := range list {
			if id := fmt.Sprint(a); validID(id) {
				out = append(out, id)
			}
		}
	case []string:
		for _, id := range list {
			if validID(id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// MayPage tells whether p has access ("read", "comment" or "write") to a
// page of a Volume: through the Volume's grants (the floor, MayUse, where
// comment is read), or through a page role held on the page or one of its
// ancestors. A nil page (a Volume's top level) is the Volume's grants alone.
func MayPage(ctx context.Context, p features.Principal, volumeID string, page map[string]any, access string) bool {
	if access != "read" && authz.HeldFor(ctx, p, AppID) != "" {
		return false // Docs is held: its pages are for reading (forge 88j-3)
	}
	floor := access
	if floor == "comment" {
		floor = "read"
	}
	if MayUse(ctx, p, volumeID, floor) {
		return true
	}
	if page != nil && fmt.Sprint(page["volume"]) != volumeID && page["volume"] != nil {
		return false // a page of another Volume never lends its roles
	}
	ids := PageIDs(page)
	if len(ids) == 0 {
		return false
	}
	for _, role := range RolesFor(access) {
		if authz.HasRole(ctx, p, role, ids) {
			return true
		}
	}
	return false
}

// PageAccess is the most p may do with a page: "write", "comment", "read"
// or "" (nothing).
func PageAccess(ctx context.Context, p features.Principal, volumeID string, page map[string]any) string {
	for _, a := range []string{"write", "comment", "read"} {
		if MayPage(ctx, p, volumeID, page, a) {
			return a
		}
	}
	return ""
}

// SharedAccess is the access a page role held on the page itself gives p
// ("write", "comment", "read" or ""): what is shared with p, not inherited
// from an ancestor or the Volume (the Shared list).
func SharedAccess(ctx context.Context, p features.Principal, page map[string]any) string {
	id := fmt.Sprint(page["_id"])
	if page == nil || !validID(id) {
		return ""
	}
	for _, a := range []string{"write", "comment", "read"} {
		for _, role := range RolesFor(a) {
			if authz.HasRole(ctx, p, role, id) {
				return a
			}
		}
	}
	return ""
}
