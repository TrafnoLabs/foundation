package volumedto

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/kbdto"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

type RenameFileRequest struct {
	Path kbdto.VolumePath `json:"path"` // the file, without its extension
	Type string           `json:"type"`
	Name string           `json:"name"`
}

// ToArgs converts the request to the service's RenameFileArgs.
func (r RenameFileRequest) ToArgs(args features.ServiceArgs) volumeservice.RenameFileArgs {
	return volumeservice.RenameFileArgs{ServiceArgs: args, Path: r.Path.ToVolumePath(), Type: r.Type, Name: r.Name}
}
