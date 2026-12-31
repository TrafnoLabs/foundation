package volumeservice

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

// Log is the kb feature's logging and error builder.
var Log = logging.In("kb")

// Resolve builds path under root, creating root if it is missing. With
// requireFolder, a path naming no folder (the root itself, or a tenant or user
// directory) is rejected.
func Resolve(args features.ServiceArgs, root string, path kbservice.VolumePath, requireFolder bool) (string, *features.ServiceResponse) {
	if requireFolder && len(path.Folders()) == 0 {
		return "", args.Fail(http.StatusBadRequest, Log.Code("no_folder").New("path names no folder"))
	}
	rooted := path.Root(root)
	dir, err := rooted.Build()
	if err != nil {
		return "", args.Fail(http.StatusBadRequest, Log.Code("invalid_path").Wrap(err))
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", args.Fail(http.StatusInternalServerError, Log.Wrap(err))
	}
	return dir, nil
}

// StatFolder checks that dir exists and is a directory.
func StatFolder(args features.ServiceArgs, root, dir string) *features.ServiceResponse {
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return args.Fail(http.StatusNotFound, Log.Code("folder_not_found").Errorf("folder %q does not exist", Rel(root, dir)))
	case err != nil:
		return args.Fail(http.StatusInternalServerError, Log.Wrap(err))
	case !info.IsDir():
		return args.Fail(http.StatusBadRequest, Log.Code("not_a_folder").Errorf("%q is not a folder", Rel(root, dir)))
	}
	return nil
}

// InsideVolume reports whether dir is a volume or lies within one.
func InsideVolume(root, dir string) bool {
	for ; ; dir = filepath.Dir(dir) {
		if IsVolume(dir) {
			return true
		}
		if dir == root || dir == filepath.Dir(dir) {
			return false
		}
	}
}

// IsVolume reports whether dir holds a volume marker.
func IsVolume(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, MarkerFile))
	return err == nil
}

// Rel names p relative to root, so that messages do not expose server paths.
func Rel(root, p string) string {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return filepath.Base(p)
	}
	return filepath.ToSlash(rel)
}

// Each calls fn with the folder and marker of every Volume under root (a
// tenant's, kbservice.RootFor), until it returns false. Volumes do not nest.
func Each(root string, fn func(dir string, marker Marker) bool) {
	if root == "" {
		return
	}
	_ = filepath.WalkDir(root, func(dir string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if dir != root && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		marker, err := ReadMarker(dir)
		if err != nil {
			return nil
		}
		if !fn(dir, marker) {
			return filepath.SkipAll
		}
		return filepath.SkipDir
	})
}

// EachFile calls fn with every file of a known type in a Volume's folder and
// the folders in it: not its marker, sidecars or other dotted files.
func EachFile(dir string, fn func(file string)) {
	_ = filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if _, _, known := kbservice.SplitFile(d.Name()); known {
			fn(file)
		}
		return nil
	})
}

// DirOf is the folder of the Volume with this id under root.
func DirOf(root string, id uint64) (dir string, ok bool) {
	Each(root, func(d string, marker Marker) bool {
		if marker.ID == id {
			dir, ok = d, true
		}
		return !ok
	})
	return dir, ok
}

// ClosedVolumes are the Volumes under root that are closed to AI (forge
// 81c-1), by id; nil when none is.
func ClosedVolumes(root string) map[uint64]bool {
	var out map[uint64]bool
	Each(root, func(_ string, marker Marker) bool {
		if marker.Closed {
			if out == nil {
				out = map[uint64]bool{}
			}
			out[marker.ID] = true
		}
		return true
	})
	return out
}

// Place gives the file at from the name to, unless there is a file of that
// name (fs.ErrExist): in one step, so of two who place one name at once one is
// refused.
func Place(from, to string) error {
	err := os.Link(from, to)
	if err == nil {
		return os.Remove(from)
	}
	if errors.Is(err, fs.ErrExist) {
		return err
	}
	// A file system without links: hold the name with an empty file first
	f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	f.Close()
	return os.Rename(from, to)
}

// IsPage tells whether file holds a page of Docs (its PageFile): a document
// in its Volume's folder pages, named by the page's id. The page's record
// names it, so it is neither listed as a file nor renamed or deleted as one.
func IsPage(file string) bool {
	dir := filepath.Dir(file)
	if filepath.Base(dir) != "pages" || !IsVolume(filepath.Dir(dir)) {
		return false
	}
	base, typ, ok := kbservice.SplitFile(filepath.Base(file))
	if !ok || typ != "document" {
		return false
	}
	_, err := strconv.ParseUint(base, 10, 64)
	return err == nil
}
