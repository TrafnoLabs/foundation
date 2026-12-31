package collabdto

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/kbdto"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

type RenameFileRequest struct {
	Path kbdto.VolumePath `json:"path"`
	Type string           `json:"type"`
	Name string           `json:"name"`
}

// ToArgs converts the request to the service's RenameFileArgs.
func (r RenameFileRequest) ToArgs(args features.ServiceArgs) collabservice.RenameFileArgs {
	return collabservice.RenameFileArgs{ServiceArgs: args, Path: r.Path.ToVolumePath(), Type: r.Type, Name: r.Name}
}

type RenameFileResponse struct {
	rest.Status
	Name string `json:"name,omitempty"` // as it was given, without its extension
}

func RenameFileResponseFrom(resp collabservice.RenameFileResponse) RenameFileResponse {
	return RenameFileResponse{Status: rest.StatusFrom(resp.Common), Name: resp.Name}
}

type DeleteFileRequest struct {
	Path kbdto.VolumePath `json:"path"`
	Type string           `json:"type"`
}

// ToArgs converts the request to the service's DeleteFileArgs.
func (r DeleteFileRequest) ToArgs(args features.ServiceArgs) collabservice.DeleteFileArgs {
	return collabservice.DeleteFileArgs{ServiceArgs: args, Path: r.Path.ToVolumePath(), Type: r.Type}
}
