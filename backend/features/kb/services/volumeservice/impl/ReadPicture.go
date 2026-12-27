package impl

import (
	"errors"
	"net/http"
	"path/filepath"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// ReadPicture reads a picture inside a Volume the caller may read (forge
// 170j-11), a global managed one from any tenant.
func (s *service) ReadPicture(args volumeservice.ReadPictureArgs) volumeservice.ReadPictureResponse {
	sa := args.ServiceArgs
	missing := func(status uint16, code string, err error) volumeservice.ReadPictureResponse {
		return volumeservice.ReadPictureResponse{Common: *sa.Fail(status, log.Code(code).Wrap(err))}
	}
	if !volumeservice.Mirrorable(args.Path) { // no way out of the root, and no dotted entry
		return missing(http.StatusNotFound, "picture_not_found", volumeservice.ErrNoPicture)
	}
	root := volumeservice.Locate(s.root, sa.Principal, args.Path)
	dir := filepath.Dir(filepath.Join(root, filepath.FromSlash(args.Path)))
	if failed := volumeservice.Check(sa, root, dir, "read"); failed != nil {
		return volumeservice.ReadPictureResponse{Common: *failed}
	}
	if !volumeservice.InsideVolume(root, dir) {
		return missing(http.StatusNotFound, "picture_not_found", volumeservice.ErrNoPicture)
	}
	data, t, err := volumeservice.PictureAt(root, args.Path)
	switch {
	case errors.Is(err, volumeservice.ErrNoPicture):
		return missing(http.StatusNotFound, "picture_not_found", err)
	case errors.Is(err, volumeservice.ErrPictureTooLarge):
		return missing(http.StatusRequestEntityTooLarge, "picture_too_large", err)
	case err != nil:
		return volumeservice.ReadPictureResponse{Common: *sa.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	return volumeservice.ReadPictureResponse{Common: features.OK(), Type: t, Data: data}
}
