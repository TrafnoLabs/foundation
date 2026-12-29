package impl

import (
	"errors"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// CreateFile creates a file of args.Type at args.Path holding args.Content. Files can only be
// created inside a volume, in a folder that exists.
func (s *service) CreateFile(args volumeservice.CreateFileArgs) volumeservice.CreateFileResponse {
	sa := args.ServiceArgs
	if t, ok := volumeservice.FileTypeOf(args.Type); !ok || !t.Make {
		return volumeservice.CreateFileResponse{Common: *sa.Fail(http.StatusBadRequest, log.Code("unsupported_file_type").Errorf("unsupported file type %q", args.Type))}
	}
	path := args.Path
	path.Type(args.Type)
	file, failed := s.resolve(sa, path, true)
	parent := filepath.Dir(file)
	if failed == nil {
		failed = s.statFolder(sa, parent)
	}
	if failed == nil && !s.insideVolume(parent) {
		failed = sa.Fail(http.StatusBadRequest, log.Code("not_in_volume").Errorf("folder %q is not inside a Library", s.rel(parent)))
	}
	if failed == nil {
		failed = volumeservice.Check(sa, s.rootOf(parent), parent, "write")
	}
	content := []byte(args.Content)
	if failed == nil {
		content, failed = volumeservice.StoredFile(sa, args.Type, content)
	}
	if failed == nil {
		if err := trial.Room(sa.Context(), sa.Principal.TenantID, int64(len(content))); err != nil {
			failed = sa.Fail(http.StatusConflict, err)
		}
	}
	if failed != nil {
		return volumeservice.CreateFileResponse{Common: *failed}
	}

	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	switch {
	case errors.Is(err, fs.ErrExist):
		failed = sa.Fail(http.StatusConflict, log.Code("file_exists").Errorf("%q already exists", s.rel(file)))
	case err != nil:
		failed = sa.Fail(http.StatusInternalServerError, log.Wrap(err))
	default:
		_, err = f.Write(content)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			failed = sa.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
	}
	if failed != nil {
		return volumeservice.CreateFileResponse{Common: *failed}
	}
	s.events.Publish(volumeservice.FileEvent{Op: volumeservice.FileCreated, File: file})
	return volumeservice.CreateFileResponse{Common: features.OK()}
}
