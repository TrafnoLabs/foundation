package volumeservice

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/SgtFlame/foundation/backend/features/dataclass"
)

// MarkerFile is the file that makes a folder a volume. Folder names cannot
// contain '.', so it never collides with a folder.
const MarkerFile = ".volume.json"

// Marker is the content of a volume's MarkerFile.
type Marker struct {
	ID      uint64    `json:"id,string"`
	Created time.Time `json:"created"`
	// Mirror makes the Volume a read-only copy of a git repository's
	// folder (forge 24e): only the mirror's sync writes it, never a person.
	Mirror *Mirror `json:"mirror,omitempty"`
	// Managed makes the Volume a read-only one that only a deploy writes
	// (forge 170j-6, Managed.go), such as the Axiom Documentation.
	Managed *Managed `json:"managed,omitempty"`
	// Class is how sensitive the Volume's files are (forge 64f-2), which
	// the model policy reads: empty is dataclass.Default (internal).
	Class dataclass.Class `json:"class,omitempty"`
	// Closed closes the Volume to AI (forge 81c-1): what it holds is of the
	// class dataclass.Closed, which no model reads, until it is opened.
	Closed bool `json:"closed,omitempty"`
	// Scans has its scanned PDFs read by an AI model as they arrive (forge
	// 84c-2); nil, when a person asks for each.
	Scans *ScanRule `json:"scans,omitempty"`
}

// Mirror names what a mirrored Volume copies.
type Mirror struct {
	Connection string `json:"connection"`
	Ref        string `json:"ref"`
	Path       string `json:"path,omitempty"`
}

// Managed describes a managed Volume: what its last deploy made.
type Managed struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
	// Global lets every member of every tenant read it (a managed Volume
	// of the global tenant).
	Global     bool      `json:"global,omitempty"`
	Version    string    `json:"version"` // the hash of the deployed files
	DeployedAt time.Time `json:"deployedAt"`
	Files      int       `json:"files"`
	// Apps are the files that document applications, by app id (forge
	// 170j-8): what an app's Documentation link opens (DocumentOf).
	Apps map[string]string `json:"apps,omitempty"`
	// Guides are the applications each guide is about, by the guide's path
	// without its extension (forge 170j-12): it is shown and searched only
	// where one of them is installed (volumeservice.Guides). A guide that is
	// not here is everyone's.
	Guides map[string][]string `json:"guides,omitempty"`
	// Shipped is what the running release last put here by itself
	// (ShipManaged), so a deploy made since stays until a release ships
	// something else.
	Shipped string `json:"shipped,omitempty"`
}

// ReadMarker reads the marker of the volume at dir; the error wraps
// fs.ErrNotExist when dir is not a volume.
func ReadMarker(dir string) (Marker, error) {
	var marker Marker
	data, err := os.ReadFile(filepath.Join(dir, MarkerFile))
	if err != nil {
		return marker, err
	}
	err = json.Unmarshal(data, &marker)
	return marker, err
}
