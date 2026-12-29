package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// SetClosed closes a Volume to AI or opens it again (forge 81c-1). The
// marker is written first, so nothing asked from then on is given to a
// model; then the index is told to look at every file again, and drops its
// vectors or makes them.
func (s *service) SetClosed(args volumeservice.SetClosedArgs) volumeservice.SetClosedResponse {
	sa := args.ServiceArgs
	fail := func(f *features.ServiceResponse) volumeservice.SetClosedResponse {
		return volumeservice.SetClosedResponse{Common: *f}
	}
	root := kbservice.RootFor(s.root, sa.Principal)
	dir, ok := volumeservice.DirOf(root, args.VolumeID)
	if !ok {
		return fail(sa.Fail(http.StatusNotFound, log.Code("volume_not_found").Errorf("there is no Library %d", args.VolumeID)))
	}
	if f := volumeservice.Check(sa, root, dir, "write"); f != nil {
		return fail(f)
	}
	marker, err := volumeservice.ReadMarker(dir)
	if err != nil {
		return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	if marker.Closed == args.Closed {
		return volumeservice.SetClosedResponse{Common: features.OK()}
	}
	marker.Closed = args.Closed
	if err := writeMarker(dir, marker); err != nil {
		return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	if s.events != nil {
		volumeservice.EachFile(dir, func(file string) {
			s.events.Publish(volumeservice.FileEvent{Op: volumeservice.FileAgain, File: file})
		})
	}
	log.With("volumeId", marker.ID, "closed", args.Closed).Info(sa.Context(), "Library %d is now %s", marker.ID,
		map[bool]string{true: "closed to AI", false: "open to AI"}[args.Closed])
	return volumeservice.SetClosedResponse{Common: features.OK(), Changed: true}
}
