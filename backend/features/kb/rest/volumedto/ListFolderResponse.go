package volumedto

import (
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

type ListFolderResponse struct {
	rest.Status
	IsVolume bool   `json:"isVolume"`
	ReadOnly bool   `json:"readOnly,omitempty"` // in a mirrored or managed Volume
	Writes   bool   `json:"writes"`             // whether the caller may add to it
	Class    string `json:"class"`              // the data class of the Volume holding the folder
	Closed   bool   `json:"closed,omitempty"`   // whether that Volume is closed to AI (forge 81c-1)
	// Scans is that Volume's rule to have scans read as they arrive (forge
	// 84c-2)
	Scans   *ScanRule     `json:"scans,omitempty"`
	Folders []FolderEntry `json:"folders"`
	Files   []FileEntry   `json:"files"`
}

// ListFolderResponseFrom converts the service's ListFolderResponse; its code is
// carried by the HTTP status rather than the body.
func ListFolderResponseFrom(resp volumeservice.ListFolderResponse) ListFolderResponse {
	folders := make([]FolderEntry, len(resp.Folders))
	for i, entry := range resp.Folders {
		folders[i] = FolderEntryFrom(entry)
	}
	files := make([]FileEntry, len(resp.Files))
	for i, entry := range resp.Files {
		files[i] = FileEntryFrom(entry)
	}
	var scans *ScanRule
	if r := resp.ScanRule; r != nil {
		scans = &ScanRule{Pages: r.Pages, Read: resp.ScanPages}
	}
	return ListFolderResponse{
		Scans:    scans,
		Status:   rest.StatusFrom(resp.Common),
		IsVolume: resp.IsVolume,
		ReadOnly: resp.ReadOnly,
		Writes:   resp.Writes,
		Class:    string(resp.Class),
		Closed:   resp.Closed,
		Folders:  folders,
		Files:    files,
	}
}
