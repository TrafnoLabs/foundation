package impl

import (
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/kb/pages"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

type service struct {
	root   string
	events volumeservice.FileEvents

	getUploads  func() volumeservice.Uploads // nil: what Late gave
	getSettings func() config.Reader
	viewer      *pages.Viewer         // nil: what LateViewer gave
	scanner     volumeservice.Scanner // nil: what LateScanner gave
}

// The path helpers are shared with other services in volumeservice/Files.go.

func (s *service) resolve(args features.ServiceArgs, path kbservice.VolumePath, requireFolder bool) (string, *features.ServiceResponse) {
	return volumeservice.Resolve(args, kbservice.RootFor(s.root, args.Principal), path, requireFolder)
}

// locate resolves a path to read, which may lie in a global managed Volume
// (forge 170j-10).
func (s *service) locate(args features.ServiceArgs, path kbservice.VolumePath) (string, *features.ServiceResponse) {
	root := volumeservice.Locate(s.root, args.Principal, strings.Join(path.Folders(), "/"))
	return volumeservice.Resolve(args, root, path, false)
}

func (s *service) statFolder(args features.ServiceArgs, dir string) *features.ServiceResponse {
	return volumeservice.StatFolder(args, s.rootOf(dir), dir)
}

func (s *service) insideVolume(dir string) bool {
	return volumeservice.InsideVolume(s.rootOf(dir), dir)
}

func (s *service) rel(dir string) string {
	return volumeservice.Rel(s.rootOf(dir), dir)
}

var (
	log      = volumeservice.Log.Tags("volume")
	isVolume = volumeservice.IsVolume
)

// classOf is the data class a Volume was given; empty for a folder that is
// none. A closed one keeps its class, so this is for showing and choosing
// it; what a Volume's files are to a model is volumeservice.ClassOf.
func classOf(marker volumeservice.Marker, volume bool) dataclass.Class {
	if !volume {
		return ""
	}
	return marker.Class.Or(dataclass.Default)
}

// rootOf is the knowledge base root of the tenant whose files hold p
// (forge 68s-1): the root under which p was resolved.
func (s *service) rootOf(p string) string {
	if _, root, ok := kbservice.TenantOfFile(s.root, p); ok {
		return root
	}
	return s.root
}
