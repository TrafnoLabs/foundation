package impl

import (
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// ListFolder lists the subfolders and files of args.Path, sorted by name.
// Folders that cannot be used as path folders (hidden or dotted names) and
// files of unknown types are skipped. A global managed Volume's folders
// (forge 170j-6) are listed for whoever reads it, by the path every tenant
// names them with.
func (s *service) ListFolder(args volumeservice.ListFolderArgs) volumeservice.ListFolderResponse {
	sa := args.ServiceArgs
	dir, failed := s.locate(sa, args.Path)
	if failed == nil {
		failed = s.statFolder(sa, dir)
	}
	if failed == nil {
		failed = volumeservice.Check(sa, s.rootOf(dir), dir, "read")
	}
	if failed != nil {
		return volumeservice.ListFolderResponse{Common: *failed}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return volumeservice.ListFolderResponse{Common: *sa.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}

	folders := []volumeservice.FolderEntry{}
	files := []volumeservice.FileEntry{}
	for _, entry := range entries {
		switch {
		case entry.IsDir():
			if kbservice.ValidateFolder(entry.Name()) != nil {
				continue
			}
			marker, err := volumeservice.ReadMarker(filepath.Join(dir, entry.Name()))
			found := err == nil
			folders = append(folders, volumeservice.FolderEntry{
				Name:     entry.Name(),
				IsVolume: isVolume(filepath.Join(dir, entry.Name())),
				Class:    classOf(marker, found),
				Closed:   marker.Closed,
			})
		case entry.Type().IsRegular():
			if _, _, ok := kbservice.SplitFile(entry.Name()); ok {
				info, err := entry.Info()
				if err != nil {
					continue // gone since the folder was read
				}
				if file, ok := volumeservice.EntryOf(filepath.Join(dir, entry.Name()), info); ok {
					files = append(files, file)
				}
			}
		}
	}

	holder, _ := volumeservice.VolumeOf(s.rootOf(dir), dir)
	pages := 0
	if holder.Scans != nil {
		if volume, ok := volumeservice.DirOf(s.rootOf(dir), holder.ID); ok {
			pages = volumeservice.RulePages(volume, time.Now())
		}
	}
	return volumeservice.ListFolderResponse{
		ScanRule: holder.Scans, ScanPages: pages,
		Common:   features.OK(),
		IsVolume: isVolume(dir),
		ReadOnly: volumeservice.ReadOnly(s.rootOf(dir), dir),
		Writes:   volumeservice.May(sa, s.rootOf(dir), dir, "write"),
		Class:    classOf(holder, true),
		Closed:   holder.Closed,
		Folders:  folders,
		Files:    files,
	}
}
