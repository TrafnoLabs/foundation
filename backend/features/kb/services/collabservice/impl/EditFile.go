package impl

import (
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// editTimeout is how long the writer has to apply an edit.
const editTimeout = 10 * time.Second

// EditFile applies args.Edits through the room's writer while the file is
// open, else to the file. An empty room waiting to be dropped is dropped
// first, so the next open seeds from the edited file.
func (s *service) EditFile(args collabservice.EditFileArgs) collabservice.EditFileResponse {
	sa := args.ServiceArgs
	// Find/replace edits are text edits: a document (forge 35a-1) is
	// edited through its editor, or as suggestions (35b-5)
	if args.Type != "markdown" {
		return collabservice.EditFileResponse{Common: *sa.Fail(http.StatusBadRequest, log.Code("unsupported_file_type").Errorf("cannot edit a %q file by find and replace", args.Type))}
	}
	if len(args.Edits) == 0 {
		return collabservice.EditFileResponse{Common: *sa.Fail(http.StatusBadRequest, log.Code("no_edits").New("there are no edits"))}
	}
	common, live := s.changeFile(args.ServiceArgs, args.Path, args.Type,
		func(r *room, id string) (<-chan control, bool) { return r.sendEdit(id, args.Edits) },
		func(content []byte) ([]byte, error) {
			text, err := collabservice.ApplyEdits(string(content), args.Edits)
			return []byte(text), err
		})
	return collabservice.EditFileResponse{Common: common, Live: live}
}

// changeFile makes a tool's change to a Volume file: send asks the room's
// writer for it while the file is open (live), else change gives the file's
// new content.
func (s *service) changeFile(sa features.ServiceArgs, path kbservice.VolumePath, typ string, send func(r *room, id string) (<-chan control, bool), change func(content []byte) ([]byte, error)) (common features.ServiceResponse, live bool) {
	s.files.RLock() // not while it is given another name
	held := true
	letGo := func() {
		if held {
			held = false
			s.files.RUnlock()
		}
	}
	defer letGo()
	path.Type(typ)
	file, failed := volumeservice.Resolve(sa, kbservice.RootFor(s.root, sa.Principal), path, true)
	if failed == nil {
		failed = s.statFile(sa, file)
	}
	if failed == nil && !volumeservice.InsideVolume(s.rootOf(filepath.Dir(file)), filepath.Dir(file)) {
		failed = sa.Fail(http.StatusBadRequest, log.Code("not_in_volume").Errorf("%q is not inside a Library", s.rel(file)))
	}
	if failed == nil {
		failed = volumeservice.Check(sa, s.rootOf(filepath.Dir(file)), filepath.Dir(file), "write")
	}
	if failed != nil {
		return *failed, false
	}

	s.mu.Lock()
	r := s.byPath[file]
	if r != nil && r.empty() {
		delete(s.rooms, r.id)
		delete(s.byPath, file)
		r.drop()
		r = nil
	}
	if r == nil {
		// Holding the lock keeps a room from opening on the file meanwhile
		defer s.mu.Unlock()
		return s.rewriteFile(sa, file, change), false
	}
	s.mu.Unlock()
	letGo() // the editor that has it open saves meanwhile

	id := strconv.FormatUint(features.NewTSID(), 10)
	done, ok := send(r, id)
	if !ok {
		return *sa.Fail(http.StatusConflict, log.Code("file_opening").Errorf("%q is being opened; try again", s.rel(file))), false
	}
	select {
	case ctl := <-done:
		if ctl.Code != http.StatusOK {
			return *sa.Fail(http.StatusConflict, log.Code("edit_failed").Errorf("%s", ctl.Message)), false
		}
		return features.OK(), true
	case <-time.After(editTimeout):
	case <-sa.Context().Done():
	}
	r.forgetEdit(id)
	return *sa.Fail(http.StatusGatewayTimeout, log.Code("edit_timeout").Errorf("the editor that has %q open did not apply the edit", s.rel(file))), false
}

// rewriteFile changes the file on disk, atomically.
func (s *service) rewriteFile(sa features.ServiceArgs, file string, change func(content []byte) ([]byte, error)) features.ServiceResponse {
	content, err := os.ReadFile(file)
	if err != nil {
		return *sa.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	text, err := change(content)
	if err != nil {
		return *sa.Fail(http.StatusConflict, log.Code("edit_failed").Wrap(err))
	}
	tmp := filepath.Join(filepath.Dir(file), "."+filepath.Base(file)+".tmp")
	if err = os.WriteFile(tmp, text, 0o644); err == nil {
		err = os.Rename(tmp, file)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return *sa.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	s.events.Publish(volumeservice.FileEvent{Op: volumeservice.FileChanged, File: file, Was: content})
	return features.OK()
}
