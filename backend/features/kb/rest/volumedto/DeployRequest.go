package volumedto

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// DeployFile is one file of a managed Volume's deploy: a page's text, or a
// picture's bytes (base64), or its hash alone when the Volume holds it.
type DeployFile struct {
	Path string `json:"path"`
	Text string `json:"text,omitempty"`
	Data []byte `json:"data,omitempty"`
	Hash string `json:"hash,omitempty"`
}

type DeployRequest struct {
	Name   string       `json:"name"`
	Title  string       `json:"title,omitempty"`
	Global bool         `json:"global,omitempty"`
	Class  string       `json:"class,omitempty"`
	Files  []DeployFile `json:"files"`
	// Apps names the file that documents an application, by app id (forge 170j-8).
	Apps map[string]string `json:"apps,omitempty"`
	// Guides names the applications a guide is about, by its path without the extension (forge 170j-12).
	Guides map[string][]string `json:"guides,omitempty"`
	DryRun bool                `json:"dryRun,omitempty"`
	// Add only adds the files, for pictures sent ahead (forge 170j-11).
	Add bool `json:"add,omitempty"`
}

// ToArgs converts the request to the service's DeployArgs.
func (r DeployRequest) ToArgs(args features.ServiceArgs) volumeservice.DeployArgs {
	files := make([]volumeservice.ManagedFile, len(r.Files))
	for i, f := range r.Files {
		files[i] = volumeservice.ManagedFile{Path: f.Path, Text: f.Text, Data: f.Data, Hash: f.Hash}
	}
	return volumeservice.DeployArgs{
		ServiceArgs: args, Name: r.Name, Title: r.Title, Global: r.Global,
		Class: dataclass.Class(r.Class), Files: files, Apps: r.Apps, Guides: r.Guides, DryRun: r.DryRun, Add: r.Add,
	}
}
