package socialnodes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/docs"
)

var contentTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

// ImageFile is an image read from a Volume.
type ImageFile struct {
	Name, ContentType string
	Bytes             []byte
}

// Hash is the image's fingerprint, by which an approval knows the image it
// showed (forge 66c-4).
func (f ImageFile) Hash() string {
	sum := sha256.Sum256(f.Bytes)
	return hex.EncodeToString(sum[:])
}

// ReadImage reads a post's image from a Volume of the tenant as p, who must
// be allowed to read it; root is the knowledge base's root. The error says
// what is wrong with the image, to be put after what names it ("image 2").
func ReadImage(ctx context.Context, root string, p features.Principal, f docs.File) (ImageFile, error) {
	name := path.Base(f.Path)
	ct := contentTypes[strings.ToLower(path.Ext(f.Path))]
	if ct == "" {
		return ImageFile{}, fmt.Errorf(", %s, is not a PNG, JPEG, GIF or WebP file", name)
	}
	clean := path.Clean("/" + f.Path)
	if f.VolumeID == "" || clean == "/" || root == "" {
		return ImageFile{}, fmt.Errorf(" cannot be found")
	}
	if !docs.MayUse(ctx, p, f.VolumeID, "read") {
		return ImageFile{}, fmt.Errorf(" is in a Library you may not read")
	}
	dir, err := docs.VolumeDir(root, p, f.VolumeID)
	if err != nil {
		return ImageFile{}, fmt.Errorf(" cannot be found: %v", err)
	}
	file := filepath.Join(dir, filepath.FromSlash(clean))
	st, err := os.Stat(file)
	if err != nil || st.IsDir() {
		return ImageFile{}, fmt.Errorf(", %s, cannot be found", name)
	}
	if st.Size() > MaxImageBytes {
		return ImageFile{}, fmt.Errorf(", %s, is %d bytes; at most %d", name, st.Size(), MaxImageBytes)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return ImageFile{}, fmt.Errorf(", %s, cannot be read", name)
	}
	return ImageFile{Name: name, ContentType: ct, Bytes: b}, nil
}
