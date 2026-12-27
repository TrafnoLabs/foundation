package volumeservice

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/records/files/kind"
)

// Pictures in a Volume (forge 170j-11): files beside its pages, which the
// pages show with ![what it shows](picture.jpg). A managed Volume's come with
// its deploy, a repository mirror's from the repository. They are no file
// type of their own, so listings, the index and CreateFile leave them out.

// MaxPicture bounds a picture that is shown.
const MaxPicture = 6 << 20

var pictureExtensions = []string{".jpg", ".jpeg", ".png", ".gif", ".webp"}

// IsPicture tells a picture by its name.
func IsPicture(name string) bool {
	return slices.Contains(pictureExtensions, strings.ToLower(path.Ext(name)))
}

// PictureType is the content type of a picture a browser may show, from its
// bytes; "" for anything else, an SVG too, which can hold a script.
func PictureType(data []byte) string {
	switch t := kind.Of("", data[:min(len(data), kind.Head)]); t {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return t
	}
	return ""
}

// ErrNoPicture is a picture that is not there, or none.
var ErrNoPicture = errors.New("there is no such picture")

// ErrPictureTooLarge is a picture over MaxPicture.
var ErrPictureTooLarge = errors.New("the picture is too large to show")

// PictureAt reads the picture rel (with '/') under dir, a folder the caller
// has checked access to. A path leaving dir or naming a dotted entry finds
// nothing.
func PictureAt(dir, rel string) ([]byte, string, error) {
	if !Mirrorable(rel) || strings.Contains(rel, "\\") || !IsPicture(rel) {
		return nil, "", ErrNoPicture
	}
	file := filepath.Join(dir, filepath.FromSlash(rel))
	info, err := os.Stat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist), err == nil && !info.Mode().IsRegular():
		return nil, "", ErrNoPicture
	case err != nil:
		return nil, "", err
	case info.Size() > MaxPicture:
		return nil, "", ErrPictureTooLarge
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, "", err
	}
	t := PictureType(data)
	if t == "" {
		return nil, "", ErrNoPicture
	}
	return data, t, nil
}
