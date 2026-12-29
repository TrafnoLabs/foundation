package impl

import (
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// Files a person adds to a Volume as they are (forge 84b-2): sent in pieces
// to the object store, then written into the folder through a hidden
// temporary file, so a folder never shows half a file.

const partsPerPiece = volumeservice.PieceSize / volumeservice.PartSize

var uploadPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,40}$`)

// uploadOf is the upload's name in the store: its sender's, so nobody adds
// to or takes another person's.
func uploadOf(args features.ServiceArgs, upload string) (string, *features.ServiceResponse) {
	if !uploadPattern.MatchString(upload) {
		return "", args.Fail(http.StatusBadRequest, log.Code("bad_upload").Errorf("%q is not an upload id", upload))
	}
	return fmt.Sprintf("%d-%s", args.Principal.UserID, upload), nil
}

// maxFile is the largest file taken, in bytes.
func (s *service) maxFile(args features.ServiceArgs) int64 {
	mb := volumeservice.DefaultSettings.MaxFileMB
	if r := s.settings(); r != nil {
		if v, err := config.Read[volumeservice.Settings](r, args, volumeservice.SettingsID); err == nil && v.MaxFileMB > 0 {
			mb = v.MaxFileMB
		}
	}
	return int64(mb) << 20
}

func (s *service) tooLarge(args features.ServiceArgs) *features.ServiceResponse {
	return args.Fail(http.StatusRequestEntityTooLarge, log.Code("file_too_large").Errorf("the file is larger than the %d MB a Library takes", s.maxFile(args)>>20))
}

func (s *service) uploadStore(args features.ServiceArgs) (volumeservice.Uploads, *features.ServiceResponse) {
	if u := s.uploads(); u != nil {
		return u, nil
	}
	return nil, args.Fail(http.StatusServiceUnavailable, log.Code("files_unavailable").New("files cannot be added right now"))
}

// writable resolves a folder inside a Volume that the caller may write.
func (s *service) writable(args features.ServiceArgs, path kbservice.VolumePath) (string, *features.ServiceResponse) {
	dir, failed := s.resolve(args, path, true)
	if failed == nil {
		failed = s.statFolder(args, dir)
	}
	if failed == nil && !s.insideVolume(dir) {
		failed = args.Fail(http.StatusBadRequest, log.Code("not_in_volume").Errorf("folder %q is not inside a Library", s.rel(dir)))
	}
	if failed == nil {
		failed = volumeservice.Check(args, s.rootOf(dir), dir, "write")
	}
	return dir, failed
}

// UploadPiece keeps one piece of a file.
func (s *service) UploadPiece(args volumeservice.UploadPieceArgs) volumeservice.UploadPieceResponse {
	sa := args.ServiceArgs
	fail := func(f *features.ServiceResponse) volumeservice.UploadPieceResponse {
		return volumeservice.UploadPieceResponse{Common: *f}
	}
	if _, failed := s.writable(sa, args.Path); failed != nil {
		return fail(failed)
	}
	id, failed := uploadOf(sa, args.Upload)
	if failed != nil {
		return fail(failed)
	}
	store, failed := s.uploadStore(sa)
	if failed != nil {
		return fail(failed)
	}
	if args.Index < 0 || int64(args.Index)*volumeservice.PieceSize >= s.maxFile(sa) {
		return fail(s.tooLarge(sa))
	}
	buf := make([]byte, volumeservice.PartSize)
	for i := 0; ; i++ {
		n, err := io.ReadFull(args.Content, buf)
		if n > 0 {
			if i == partsPerPiece {
				return fail(sa.Fail(http.StatusBadRequest, log.Code("bad_piece").Errorf("a piece is at most %d bytes", volumeservice.PieceSize)))
			}
			if err := store.PutPart(sa.Context(), sa.Principal.TenantID, id, args.Index*partsPerPiece+i, append([]byte(nil), buf[:n]...)); err != nil {
				if trial.Refused(err) {
					return fail(sa.Fail(http.StatusConflict, err))
				}
				return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
			}
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return volumeservice.UploadPieceResponse{Common: features.OK()}
		}
		if err != nil {
			return fail(sa.Fail(http.StatusBadRequest, log.Code("bad_piece").Wrap(err)))
		}
	}
}

// AddFile makes a file of an upload's pieces.
func (s *service) AddFile(args volumeservice.AddFileArgs) volumeservice.AddFileResponse {
	sa := args.ServiceArgs
	fail := func(f *features.ServiceResponse) volumeservice.AddFileResponse {
		return volumeservice.AddFileResponse{Common: *f}
	}
	dir, failed := s.writable(sa, args.Path)
	if failed != nil {
		return fail(failed)
	}
	base, t, err := volumeservice.CleanName(args.Name)
	if err != nil {
		return fail(sa.Fail(http.StatusUnprocessableEntity, log.Code("unsupported_file_type").Wrap(err)))
	}
	id, failed := uploadOf(sa, args.Upload)
	if failed != nil {
		return fail(failed)
	}
	store, failed := s.uploadStore(sa)
	if failed != nil {
		return fail(failed)
	}
	if args.Size > s.maxFile(sa) {
		return fail(s.tooLarge(sa))
	}
	if args.Size <= 0 {
		return fail(sa.Fail(http.StatusUnprocessableEntity, log.Code("empty_file").New("the file is empty")))
	}
	file, err := typed(dir, base, t.ID)
	if err != nil {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("invalid_path").Wrap(err)))
	}
	taken := func() volumeservice.AddFileResponse {
		return fail(sa.Fail(http.StatusConflict, log.Code("file_exists").Errorf("there is already a %q here", filepath.Base(file))))
	}
	if _, err := os.Lstat(file); err == nil && args.Taken == volumeservice.TakenAsk {
		return taken() // before anything is put together
	}

	parts := int((args.Size + volumeservice.PartSize - 1) / volumeservice.PartSize)
	tmp, failed := s.gather(sa, store, dir, id, parts, args.Size)
	if failed != nil {
		return fail(failed)
	}
	defer os.Remove(tmp) // renamed or linked by then, when it worked
	in, err := os.Open(tmp)
	if err != nil {
		return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	err = volumeservice.CheckKind(t, in)
	in.Close()
	if err != nil {
		s.drop(sa, store, id, parts)
		return fail(sa.Fail(http.StatusUnprocessableEntity, log.Code("not_its_kind").Wrap(err)))
	}

	op := volumeservice.FileCreated
	switch args.Taken {
	case volumeservice.TakenReplace:
		if _, err := os.Lstat(file); err == nil {
			op = volumeservice.FileChanged
		}
		err = os.Rename(tmp, file)
	case volumeservice.TakenBoth:
		for n := 2; ; n++ {
			if err = place(tmp, file); !errors.Is(err, fs.ErrExist) || n > 1000 {
				break
			}
			if file, err = typed(dir, fmt.Sprintf("%s %d", base, n), t.ID); err != nil {
				break
			}
		}
	default:
		// Somebody may have added the name since it was looked for
		if err = place(tmp, file); errors.Is(err, fs.ErrExist) {
			return taken()
		}
	}
	if err != nil {
		return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	s.drop(sa, store, id, parts)
	s.publish(volumeservice.FileEvent{Op: op, File: file, By: by(sa)})
	entry, err := volumeservice.Entry(file)
	if err != nil {
		return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	return volumeservice.AddFileResponse{Common: features.OK(), File: entry}
}

// tempPrefix begins the name of a file being put together, hidden as every
// dotted name is.
const tempPrefix = ".adding-"

// gather writes an upload's parts to a hidden file in dir and gives its name.
func (s *service) gather(args features.ServiceArgs, store volumeservice.Uploads, dir, id string, parts int, size int64) (string, *features.ServiceResponse) {
	sweep(dir)
	out, err := os.CreateTemp(dir, tempPrefix+"*")
	if err != nil {
		return "", args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	incomplete := func() *features.ServiceResponse {
		return args.Fail(http.StatusUnprocessableEntity, log.Code("bad_upload").New("the file arrived incomplete: add it again"))
	}
	failed := func() *features.ServiceResponse {
		var written int64
		for i := 0; i < parts; i++ {
			raw, err := store.GetPart(args.Context(), args.Principal.TenantID, id, i)
			if err != nil {
				if args.Context().Err() == nil {
					log.With("part", i).Info(args.Context(), "an upload's part could not be read: %v", err)
				}
				return incomplete()
			}
			if written += int64(len(raw)); written > size {
				return incomplete()
			}
			if _, err := out.Write(raw); err != nil {
				return args.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
		}
		if written != size {
			return incomplete()
		}
		if err := errors.Join(out.Chmod(0o644), out.Sync()); err != nil {
			return args.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
		return nil
	}()
	if err := out.Close(); err != nil && failed == nil {
		failed = args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if failed != nil {
		_ = os.Remove(out.Name())
		return "", failed
	}
	return out.Name(), nil
}

// sweep removes what a server that stopped half way left in dir.
func sweep(dir string) {
	left, _ := filepath.Glob(filepath.Join(dir, tempPrefix+"*"))
	for _, f := range left {
		if info, err := os.Lstat(f); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			_ = os.Remove(f)
		}
	}
}

// place gives the file at from the name to, unless there is a file of that
// name (fs.ErrExist): in one step, so of two who place one name at once one is
// refused.
func place(from, to string) error {
	err := os.Link(from, to)
	if err == nil {
		return os.Remove(from)
	}
	if errors.Is(err, fs.ErrExist) {
		return err
	}
	// A file system without links: hold the name with an empty file first
	f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	f.Close()
	return os.Rename(from, to)
}

// typed is the file of a type called base in dir.
func typed(dir, base, t string) (string, error) {
	path := kbservice.NewVolumePath().Folder(base).Type(t).Root(dir)
	return path.Build()
}

func (s *service) drop(args features.ServiceArgs, store volumeservice.Uploads, id string, parts int) {
	if err := store.DropParts(args.Context(), args.Principal.TenantID, id, parts); err != nil {
		log.Info(args.Context(), "an upload's parts could not be removed, and go by themselves in a day: %v", err)
	}
}

func (s *service) publish(e volumeservice.FileEvent) {
	if s.events != nil {
		s.events.Publish(e)
	}
}

func by(args features.ServiceArgs) []uint64 {
	if args.Principal.UserID == 0 {
		return nil
	}
	return []uint64{args.Principal.UserID}
}

// added resolves a file a person added, for access "read" or "write".
func (s *service) added(args features.ServiceArgs, path kbservice.VolumePath, typ, access string) (string, *features.ServiceResponse) {
	t, ok := volumeservice.FileTypeOf(typ)
	if !ok || !t.Upload {
		return "", args.Fail(http.StatusBadRequest, log.Code("unsupported_file_type").Errorf("%q files are not kept as they came", typ))
	}
	path.Type(typ)
	var file string
	var failed *features.ServiceResponse
	if access == "read" {
		rel, err := path.Build()
		if err != nil {
			return "", args.Fail(http.StatusBadRequest, log.Code("invalid_path").Wrap(err))
		}
		file, failed = volumeservice.Resolve(args, volumeservice.Locate(s.root, args.Principal, filepath.ToSlash(rel)), path, true)
	} else {
		file, failed = s.resolve(args, path, true)
	}
	if failed != nil {
		return "", failed
	}
	dir := filepath.Dir(file)
	if !s.insideVolume(dir) {
		return "", args.Fail(http.StatusBadRequest, log.Code("not_in_volume").Errorf("folder %q is not inside a Library", s.rel(dir)))
	}
	if failed := volumeservice.Check(args, s.rootOf(dir), dir, access); failed != nil {
		return "", failed
	}
	if info, err := os.Lstat(file); err != nil || !info.Mode().IsRegular() {
		return "", args.Fail(http.StatusNotFound, log.Code("file_not_found").Errorf("there is no %q", s.rel(file)))
	}
	return file, nil
}

// RenameFile gives a file another name in its folder.
func (s *service) RenameFile(args volumeservice.RenameFileArgs) volumeservice.RenameFileResponse {
	sa := args.ServiceArgs
	fail := func(f *features.ServiceResponse) volumeservice.RenameFileResponse {
		return volumeservice.RenameFileResponse{Common: *f}
	}
	from, failed := s.added(sa, args.Path, args.Type, "write")
	if failed != nil {
		return fail(failed)
	}
	// A name typed with its extension, or with a dot in it, is taken as one added is
	ext := filepath.Ext(from)
	name := strings.TrimSpace(args.Name)
	if strings.EqualFold(filepath.Ext(name), ext) {
		name = name[:len(name)-len(ext)]
	}
	base, _, err := volumeservice.CleanName(name + ext)
	if err != nil {
		return fail(sa.Fail(http.StatusUnprocessableEntity, log.Code("invalid_name").Wrap(err)))
	}
	to, err := typed(filepath.Dir(from), base, args.Type)
	if err != nil {
		return fail(sa.Fail(http.StatusUnprocessableEntity, log.Code("invalid_name").Wrap(err)))
	}
	if to != from {
		err := place(from, to)
		if errors.Is(err, fs.ErrExist) {
			return fail(sa.Fail(http.StatusConflict, log.Code("file_exists").Errorf("there is already a %q here", filepath.Base(to))))
		}
		if err != nil {
			return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
		}
		if err := volumeservice.MoveKept(from, to); err != nil {
			log.Info(sa.Context(), "what was read of a renamed file could not be moved, so it is read again: %v", err)
		}
		s.publish(volumeservice.FileEvent{Op: volumeservice.FileMoved, File: to, From: from, By: by(sa)})
	}
	entry, err := volumeservice.Entry(to)
	if err != nil {
		return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	return volumeservice.RenameFileResponse{Common: features.OK(), File: entry}
}

// DeleteFile removes a file for good.
func (s *service) DeleteFile(args volumeservice.DeleteFileArgs) volumeservice.DeleteFileResponse {
	sa := args.ServiceArgs
	file, failed := s.added(sa, args.Path, args.Type, "write")
	if failed != nil {
		return volumeservice.DeleteFileResponse{Common: *failed}
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return volumeservice.DeleteFileResponse{Common: *sa.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	// Beside it too, so that its folder is empty when it was the last
	if err := errors.Join(volumeservice.DropKept(file), volumeservice.DropIndexed(file)); err != nil {
		log.Info(sa.Context(), "what was read of a deleted file could not be removed, and goes when the server next starts: %v", err)
	}
	s.publish(volumeservice.FileEvent{Op: volumeservice.FileDeleted, File: file, By: by(sa)})
	return volumeservice.DeleteFileResponse{Common: features.OK()}
}

// ReadAgain forgets how reading a file went, so that it is read again.
func (s *service) ReadAgain(args volumeservice.ReadAgainArgs) volumeservice.ReadAgainResponse {
	sa := args.ServiceArgs
	file, failed := s.added(sa, args.Path, args.Type, "write")
	if failed != nil {
		return volumeservice.ReadAgainResponse{Common: *failed}
	}
	if err := volumeservice.DropState(file); err != nil {
		return volumeservice.ReadAgainResponse{Common: *sa.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	s.publish(volumeservice.FileEvent{Op: volumeservice.FileAgain, File: file, By: by(sa)})
	return volumeservice.ReadAgainResponse{Common: features.OK()}
}

// ReadFile opens a file, a global managed Volume's from any tenant.
func (s *service) ReadFile(args volumeservice.ReadFileArgs) volumeservice.ReadFileResponse {
	sa := args.ServiceArgs
	file, failed := s.added(sa, args.Path, args.Type, "read")
	if failed != nil {
		return volumeservice.ReadFileResponse{Common: *failed}
	}
	entry, err := volumeservice.Entry(file)
	if err != nil {
		return volumeservice.ReadFileResponse{Common: *sa.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	f, err := os.Open(file)
	if err != nil {
		return volumeservice.ReadFileResponse{Common: *sa.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	return volumeservice.ReadFileResponse{Common: features.OK(), Name: filepath.Base(file), Entry: entry, Content: f}
}

// FileSpace sums the added files in the tenant's Volumes.
func (s *service) FileSpace(args volumeservice.FileSpaceArgs) volumeservice.FileSpaceResponse {
	sa := args.ServiceArgs
	root := kbservice.RootFor(s.root, sa.Principal)
	if failed := volumeservice.Check(sa, root, root, "read"); failed != nil {
		return volumeservice.FileSpaceResponse{Common: *failed}
	}
	out := volumeservice.FileSpaceResponse{Common: features.OK(), MaxFile: s.maxFile(sa)}
	volumeservice.Each(root, func(dir string, _ volumeservice.Marker) bool {
		volumeservice.EachFile(dir, func(file string) {
			_, typ, _ := kbservice.SplitFile(filepath.Base(file))
			if t, _ := volumeservice.FileTypeOf(typ); !t.Upload {
				return
			}
			if info, err := os.Stat(file); err == nil {
				out.Files++
				out.Bytes += info.Size()
			}
		})
		return true
	})
	return out
}
