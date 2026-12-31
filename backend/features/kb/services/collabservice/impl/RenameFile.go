package impl

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// made resolves a file made here that the caller may rename or delete.
func (s *service) made(sa features.ServiceArgs, path kbservice.VolumePath, typ string) (string, *features.ServiceResponse) {
	if t, ok := volumeservice.FileTypeOf(typ); !ok || !t.Edit {
		return "", sa.Fail(http.StatusBadRequest, log.Code("unsupported_file_type").Errorf("%q files are not edited here", typ))
	}
	path.Type(typ)
	file, failed := volumeservice.Resolve(sa, kbservice.RootFor(s.root, sa.Principal), path, true)
	if failed != nil {
		return "", failed
	}
	dir := filepath.Dir(file)
	if !volumeservice.InsideVolume(s.rootOf(dir), dir) {
		return "", sa.Fail(http.StatusBadRequest, log.Code("not_in_volume").Errorf("%q is not inside a Library", s.rel(file)))
	}
	if failed := volumeservice.Check(sa, s.rootOf(dir), dir, "write"); failed != nil {
		return "", failed
	}
	if failed := s.statFile(sa, file); failed != nil {
		return "", failed
	}
	if volumeservice.IsPage(file) {
		return "", sa.Fail(http.StatusConflict, log.Code("docs_page").New("this is a page of Docs: rename or delete it there"))
	}
	return file, nil
}

// RenameFile gives a file another name in its folder.
func (s *service) RenameFile(args collabservice.RenameFileArgs) collabservice.RenameFileResponse {
	sa := args.ServiceArgs
	fail := func(f *features.ServiceResponse) collabservice.RenameFileResponse {
		return collabservice.RenameFileResponse{Common: *f}
	}
	s.files.Lock()
	defer s.files.Unlock()
	from, failed := s.made(sa, args.Path, args.Type)
	if failed != nil {
		return fail(failed)
	}
	old, _, _ := kbservice.SplitFile(filepath.Base(from))
	ext := strings.TrimPrefix(filepath.Base(from), old)
	name := strings.TrimSpace(args.Name)
	if n := len(name) - len(ext); n > 0 && strings.EqualFold(name[n:], ext) {
		name = name[:n] // typed with its extension
	}
	base, err := volumeservice.CleanBase(name)
	if err != nil {
		return fail(sa.Fail(http.StatusUnprocessableEntity, log.Code("invalid_name").Wrap(err)))
	}
	to := filepath.Join(filepath.Dir(from), base+ext)
	if to == from {
		return collabservice.RenameFileResponse{Common: features.OK(), Name: base}
	}
	err = volumeservice.Place(from, to)
	if errors.Is(err, fs.ErrExist) {
		return fail(sa.Fail(http.StatusConflict, log.Code("file_exists").Errorf("there is already a file called %q here", base)))
	}
	if err != nil {
		return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	s.mu.Lock()
	if r := s.byPath[from]; r != nil {
		delete(s.byPath, from)
		s.byPath[to] = r
		r.moveTo(to, base)
	}
	s.mu.Unlock()
	s.events.Publish(volumeservice.FileEvent{Op: volumeservice.FileMoved, File: to, From: from, By: people(sa)})
	return collabservice.RenameFileResponse{Common: features.OK(), Name: base}
}

// DeleteFile removes a file for good, closing its room.
func (s *service) DeleteFile(args collabservice.DeleteFileArgs) collabservice.DeleteFileResponse {
	sa := args.ServiceArgs
	s.files.Lock()
	defer s.files.Unlock()
	file, failed := s.made(sa, args.Path, args.Type)
	if failed != nil {
		return collabservice.DeleteFileResponse{Common: *failed}
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return collabservice.DeleteFileResponse{Common: *sa.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	if err := volumeservice.DropIndexed(file); err != nil {
		log.Info(sa.Context(), "what the index kept of a deleted file could not be removed: %v", err)
	}
	s.mu.Lock()
	r := s.byPath[file]
	s.mu.Unlock()
	if r != nil {
		s.closeDeleted(r, file)
	}
	s.events.Publish(volumeservice.FileEvent{Op: volumeservice.FileDeleted, File: file, By: people(sa)})
	return collabservice.DeleteFileResponse{Common: features.OK()}
}

// moveTo has the room save to, and call itself after, the file's new place.
func (r *room) moveTo(path, name string) {
	f, ok := r.doc.(fileDoc)
	if !ok {
		return
	}
	f.at.path.Store(&path)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.renamed = name
	r.broadcast(nil, controlMessage(control{Op: "renamed", Name: name}))
}

// closeDeleted ends the room of a file that is gone, telling everyone in it.
func (s *service) closeDeleted(r *room, file string) {
	if f, ok := r.doc.(fileDoc); ok {
		f.at.gone.Store(true)
	}
	r.mu.Lock()
	clients := slices.Clone(r.clients)
	r.mu.Unlock()
	s.forgetRoom(r)
	for _, c := range clients {
		c.drop(deleted(c.args, file))
	}
}

func deleted(args features.ServiceArgs, file string) *features.ServiceResponse {
	name, _, _ := kbservice.SplitFile(filepath.Base(file))
	return args.Fail(http.StatusGone, log.Code("file_deleted").Errorf("%s was deleted", name))
}

func people(args features.ServiceArgs) []uint64 {
	if args.Principal.UserID == 0 {
		return nil
	}
	return []uint64{args.Principal.UserID}
}
