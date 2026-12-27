package impl

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/services/recordservice"
)

// UploadPiece keeps one piece of a file too large for one request.
func (s *service) UploadPiece(args recordservice.UploadPieceArgs) recordservice.UploadPieceResponse {
	if err := data.UploadPiece(args.ServiceArgs, s.deps, args.Entity, args.Upload, args.Index, args.Content); err != nil {
		return recordservice.UploadPieceResponse{Common: *args.Fail(uploadStatus(err), err)}
	}
	return recordservice.UploadPieceResponse{Common: features.OK()}
}

// JoinPieces makes the file of an upload's pieces.
func (s *service) JoinPieces(args recordservice.JoinPiecesArgs) recordservice.UploadResponse {
	ref, err := data.JoinPieces(args.ServiceArgs, s.deps, args.Entity, args.Upload, args.Name, args.ContentType, args.Size)
	if err != nil {
		return recordservice.UploadResponse{Common: *args.Fail(uploadStatus(err), err)}
	}
	return recordservice.UploadResponse{Common: features.OK(), File: ref}
}
