package volumedto

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/kbdto"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

type DeleteFileRequest struct {
	Path kbdto.VolumePath `json:"path"` // the file, without its extension
	Type string           `json:"type"`
}

// ToArgs converts the request to the service's DeleteFileArgs.
func (r DeleteFileRequest) ToArgs(args features.ServiceArgs) volumeservice.DeleteFileArgs {
	return volumeservice.DeleteFileArgs{ServiceArgs: args, Path: r.Path.ToVolumePath(), Type: r.Type}
}
