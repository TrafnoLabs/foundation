package volumedto

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/kbdto"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

type AddFileRequest struct {
	Path   kbdto.VolumePath `json:"path"` // the folder
	Name   string           `json:"name"` // with its extension
	Upload string           `json:"upload"`
	Size   int64            `json:"size"`
	Taken  string           `json:"taken,omitempty"` // "", replace or keepBoth
}

// ToArgs converts the request to the service's AddFileArgs.
func (r AddFileRequest) ToArgs(args features.ServiceArgs) volumeservice.AddFileArgs {
	return volumeservice.AddFileArgs{ServiceArgs: args, Path: r.Path.ToVolumePath(), Name: r.Name, Upload: r.Upload, Size: r.Size, Taken: r.Taken}
}
