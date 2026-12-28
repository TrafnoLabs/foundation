package volumedto

import (
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

type FileSpaceResponse struct {
	rest.Status
	Files   int   `json:"files"`
	Bytes   int64 `json:"bytes"`
	MaxFile int64 `json:"maxFile"`
}

func FileSpaceResponseFrom(resp volumeservice.FileSpaceResponse) FileSpaceResponse {
	return FileSpaceResponse{Status: rest.StatusFrom(resp.Common), Files: resp.Files, Bytes: resp.Bytes, MaxFile: resp.MaxFile}
}
