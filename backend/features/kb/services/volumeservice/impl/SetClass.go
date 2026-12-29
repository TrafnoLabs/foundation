package impl

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// SetClass sets the data class of the Volume at args.Path (forge 64f-2),
// rewriting its marker through a dotted temp file.
func (s *service) SetClass(args volumeservice.SetClassArgs) volumeservice.SetClassResponse {
	sa := args.ServiceArgs
	fail := func(f *features.ServiceResponse) volumeservice.SetClassResponse {
		return volumeservice.SetClassResponse{Common: *f}
	}
	if !args.Class.Valid() {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("unknown_class").With("class", args.Class).
			Errorf("%q is not a data class: use public, internal, confidential or mnpi", args.Class)))
	}
	dir, failed := s.resolve(sa, args.Path, true)
	if failed == nil {
		failed = s.statFolder(sa, dir)
	}
	if failed != nil {
		return fail(failed)
	}
	marker, err := volumeservice.ReadMarker(dir)
	if err != nil {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("not_volume").Errorf("folder %q is not a Library", s.rel(dir))))
	}
	res := authz.Tenant(sa.Principal) + "/" + authz.Resource("volume", marker.ID)
	if err := authz.Check(sa.Context(), sa.Principal, "volume.classify", res).Err("volume.classify", res); err != nil {
		return fail(sa.Fail(authz.Status, err))
	}
	marker.Class = args.Class
	if marker.Class == dataclass.Default {
		marker.Class = "" // the default is not written
	}
	if err := writeMarker(dir, marker); err != nil {
		return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	log.With("volumeId", marker.ID, "class", args.Class).Info(sa.Context(), "Library %q is now %s", s.rel(dir), args.Class)
	return volumeservice.SetClassResponse{Common: features.OK()}
}

// writeMarker rewrites the marker of the Volume at dir through a dotted
// temp file, so a reader sees the old one or the new one whole.
func writeMarker(dir string, marker volumeservice.Marker) error {
	data, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".volume.json.tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, volumeservice.MarkerFile)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
