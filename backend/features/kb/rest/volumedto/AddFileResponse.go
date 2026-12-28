package volumedto

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// AddFileResponse carries the file as its folder lists it; RenameFile answers
// with it too.
type AddFileResponse struct {
	rest.Status
	File *FileEntry `json:"file,omitempty"`
}

func AddFileResponseFrom(resp volumeservice.AddFileResponse) AddFileResponse {
	return fileResponse(resp.Common, resp.File)
}

func RenameFileResponseFrom(resp volumeservice.RenameFileResponse) AddFileResponse {
	return fileResponse(resp.Common, resp.File)
}

func fileResponse(common features.ServiceResponse, file volumeservice.FileEntry) AddFileResponse {
	out := AddFileResponse{Status: rest.StatusFrom(common)}
	if file.Name != "" {
		entry := FileEntryFrom(file)
		out.File = &entry
	}
	return out
}
