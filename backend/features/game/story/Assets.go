package story

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Asset is a file of a game that is no text of ours (forge 393j-1): a model,
// a picture or a sound. Its bytes are kept beside the game by their hash,
// and as assets/<id>.<type> in a folder or a repository.
type Asset struct {
	ID     string `json:"id"`
	Type   string `json:"type" in:"glb png jpg webp ogg mp3 wav"`
	Title  string `json:"title,omitempty"`
	Credit string `json:"credit,omitempty"` // who made it, and under which license
	// SHA256 and Size are the bytes'. A game taken from files has them
	// worked out, so a file replaced there needs nothing written down.
	SHA256 string `json:"sha256,omitempty"`
	Size   int    `json:"size,omitempty"`
}

// What an asset may be, by its type.
const (
	AssetModel   = "model"
	AssetPicture = "picture"
	AssetSound   = "sound"
)

var assetTypes = map[string]string{
	"glb": AssetModel, "png": AssetPicture, "jpg": AssetPicture, "webp": AssetPicture,
	"ogg": AssetSound, "mp3": AssetSound, "wav": AssetSound,
}

// AssetKind is what a type of file is, "" for one a game does not hold.
func AssetKind(typ string) string { return assetTypes[typ] }

var assetHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Path is where the file itself is, beside the one that tells of it.
func (a *Asset) Path() string { return "assets/" + a.ID + "." + a.Type }

// AssetOf is the asset whose file is at path, for a path that can be one.
func AssetOf(path string) (id, typ string, ok bool) {
	name, found := strings.CutPrefix(path, "assets/")
	id, typ, dot := strings.Cut(name, ".")
	return id, typ, found && dot && assetTypes[typ] != "" && dashedID.MatchString(id)
}

func (p *Package) checkAssets() error {
	for _, id := range sorted(p.Assets) {
		a, file := p.Assets[id], "assets/"+id+".json"
		switch {
		case assetTypes[a.Type] == "":
			return fmt.Errorf("%s: a game holds no %q files: one of %s", file, a.Type, strings.Join(sorted(assetTypes), ", "))
		case a.SHA256 != "" && !assetHash.MatchString(a.SHA256):
			return fmt.Errorf("%s: sha256 is 64 of the digits 0 to 9 and a to f; it is filled in when the file is put in", file)
		case a.Size < 0 || (a.Size > 0) != (a.SHA256 != ""):
			return fmt.Errorf("%s: sha256 and size go together", file)
		}
	}
	for _, id := range sorted(p.Models) {
		if err := p.checkFilesOf("models/"+id+".json", p.Models[id].Parts); err != nil {
			return err
		}
	}
	return nil
}

// checkFilesOf refuses parts that show a file the game does not have, or of
// the wrong sort.
func (p *Package) checkFilesOf(file string, parts []Part) error {
	for _, part := range parts {
		for _, n := range []struct{ id, kind string }{{part.Asset, AssetModel}, {part.Picture, AssetPicture}} {
			if n.id == "" {
				continue
			}
			a := p.Assets[n.id]
			if a == nil {
				return fmt.Errorf("%s: there is no file %q", file, n.id)
			}
			if got := assetTypes[a.Type]; got != n.kind {
				return fmt.Errorf("%s: %q is a %s, not a %s", file, n.id, got, n.kind)
			}
		}
		if err := p.checkFilesOf(file, part.Parts); err != nil {
			return err
		}
	}
	return nil
}


// WithFile is an asset part with the hash and size of its file, or without
// them for "": a folder and a repository leave them out, since the file
// beside the part says both.
func WithFile(part json.RawMessage, sha256 string, size int) (json.RawMessage, error) {
	var fields map[string]any
	if err := json.Unmarshal(part, &fields); err != nil {
		return nil, err
	}
	delete(fields, "sha256")
	delete(fields, "size")
	if sha256 != "" {
		fields["sha256"], fields["size"] = sha256, size
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	return inOrder(raw)
}
