package recorddto

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/records/services/recordservice"
)

// JoinPiecesRequest makes one file of the pieces of an upload.
type JoinPiecesRequest struct {
	Entity      string `json:"entity"`
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"` // the whole file's
}

func (r JoinPiecesRequest) ToArgs(args features.ServiceArgs, upload string) recordservice.JoinPiecesArgs {
	return recordservice.JoinPiecesArgs{ServiceArgs: args, Entity: r.Entity, Upload: upload, Name: r.Name, ContentType: r.ContentType, Size: r.Size}
}
