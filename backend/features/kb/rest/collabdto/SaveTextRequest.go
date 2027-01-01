package collabdto

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/kbdto"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// SaveTextRequest is a markdown file's new text, and the version of the one
// it replaces.
type SaveTextRequest struct {
	Path kbdto.VolumePath `json:"path"`
	Text string           `json:"text"`
	Was  string           `json:"was"`
}

// ToArgs converts the request to the service's SaveTextArgs.
func (r SaveTextRequest) ToArgs(args features.ServiceArgs) collabservice.SaveTextArgs {
	return collabservice.SaveTextArgs{ServiceArgs: args, Path: r.Path.ToVolumePath(), Text: r.Text, Was: r.Was}
}

// SaveTextResponse says whether the file holds the text, and the version of
// what it holds.
type SaveTextResponse struct {
	rest.Status
	Saved   bool   `json:"saved"`
	Version string `json:"version,omitempty"`
}

// SaveTextResponseFrom converts the service's SaveTextResponse; its code is
// carried by the HTTP status rather than the body.
func SaveTextResponseFrom(resp collabservice.SaveTextResponse) SaveTextResponse {
	return SaveTextResponse{Status: rest.StatusFrom(resp.Common), Saved: resp.Saved, Version: resp.Version}
}
