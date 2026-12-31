package impl

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// OpenFile returns the collaboration room for the file at args.Path, creating
// it if nobody has the file open. The file must exist inside a volume the
// principal may read; without volume.write the file opens read-only.
func (s *service) OpenFile(args collabservice.OpenFileArgs) collabservice.OpenFileResponse {
	sa := args.ServiceArgs
	if t, ok := volumeservice.FileTypeOf(args.Type); !ok || !t.Edit {
		return collabservice.OpenFileResponse{Common: *sa.Fail(http.StatusBadRequest, log.Code("unsupported_file_type").Errorf("unsupported file type %q", args.Type))}
	}
	s.files.RLock() // not while it is given another name
	defer s.files.RUnlock()
	path := args.Path
	path.Type(args.Type)
	// A global managed Volume's file opens where the global tenant keeps it, read only (forge 170j-6)
	locRel, _ := path.Build()
	file, failed := volumeservice.Resolve(sa, volumeservice.Locate(s.root, sa.Principal, locRel), path, true)
	if failed == nil {
		failed = s.statFile(sa, file)
	}
	if failed == nil && !volumeservice.InsideVolume(s.rootOf(filepath.Dir(file)), filepath.Dir(file)) {
		failed = sa.Fail(http.StatusBadRequest, log.Code("not_in_volume").Errorf("%q is not inside a Library", s.rel(file)))
	}
	if failed == nil {
		failed = volumeservice.Check(sa, s.rootOf(filepath.Dir(file)), filepath.Dir(file), "read")
	}
	if failed != nil {
		return collabservice.OpenFileResponse{Common: *failed}
	}
	readOnly := !volumeservice.May(sa, s.rootOf(filepath.Dir(file)), filepath.Dir(file), "write")

	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.byPath[file]
	if !ok {
		dir := filepath.Dir(file)
		r = newRoom(s, features.NewTSID(), s.fileDoc(file, args.Type), func(args features.ServiceArgs) (bool, *features.ServiceResponse) {
			// A room's id reaches no one in another tenant: the file must
			// lie in the joiner's own root (forge 68s-1)
			if !kbservice.Within(kbservice.RootFor(s.root, args.Principal), file) && !volumeservice.GlobalFile(s.root, args.Principal, file) {
				return false, args.Fail(authz.Status, log.Code("other_tenant").Errorf("this file belongs to another tenant"))
			}
			if f := volumeservice.Check(args, s.rootOf(dir), dir, "read"); f != nil {
				return false, f
			}
			return !volumeservice.May(args, s.rootOf(dir), dir, "write"), nil
		})
		r.fileAccess = true
		s.rooms[r.id] = r
		s.byPath[file] = r
	} else if !r.fileAccess {
		// The room was opened as a page (forge 35a-3): the Volume's grants let in too
		dir := filepath.Dir(file)
		r.fileAccess = true
		r.allow(func(args features.ServiceArgs) (bool, *features.ServiceResponse) {
			if !kbservice.Within(kbservice.RootFor(s.root, args.Principal), file) && !volumeservice.GlobalFile(s.root, args.Principal, file) {
				return false, args.Fail(authz.Status, log.Code("other_tenant").Errorf("this file belongs to another tenant"))
			}
			if f := volumeservice.Check(args, s.rootOf(dir), dir, "read"); f != nil {
				return false, f
			}
			return !volumeservice.May(args, s.rootOf(dir), dir, "write"), nil
		})
	}
	return collabservice.OpenFileResponse{Common: features.OK(), FileID: r.id, ReadOnly: readOnly}
}

// OpenDoc returns the room of a document of a contributed kind, opening
// it when nobody has it open.
func (s *service) OpenDoc(args collabservice.OpenDocArgs) collabservice.OpenFileResponse {
	sa := args.ServiceArgs
	var kind collabservice.DocumentKind
	ok := false
	if s.kinds != nil {
		kind, ok = s.kinds(args.Kind)
	}
	if !ok {
		return collabservice.OpenFileResponse{Common: *sa.Fail(http.StatusBadRequest, log.Code("unknown_document_kind").Errorf("there is no document kind %q", args.Kind))}
	}
	d, failed := kind.Open(sa, args.Ref)
	if failed != nil {
		return collabservice.OpenFileResponse{Common: *failed}
	}
	_, isFile := d.(collabservice.FileDocument)
	fg, ok := d.(collabservice.ForGuests)
	guests := ok && fg.Guests() && !isFile
	if sa.Principal.Guest && !guests {
		return collabservice.OpenFileResponse{Common: *notForGuests(sa)}
	}
	readOnly, failed := d.Access(sa)
	if failed != nil {
		return collabservice.OpenFileResponse{Common: *failed}
	}
	suggester := suggesterOf(d)
	suggestOnly := readOnly && suggester != nil && suggester(sa)
	if fd, isFile := d.(collabservice.FileDocument); isFile {
		return s.openFileDoc(fd, readOnly, suggestOnly, suggester)
	}
	doc := otherDoc{d: d}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.byPath[doc.key()]
	if !ok {
		r = newRoom(s, features.NewTSID(), doc, d.Access)
		r.tenant, r.guests = sa.Principal.TenantID, guests
		if suggester != nil {
			r.suggesters = append(r.suggesters, suggester)
		}
		s.rooms[r.id] = r
		s.byPath[doc.key()] = r
	}
	return collabservice.OpenFileResponse{Common: features.OK(), FileID: r.id, ReadOnly: readOnly, SuggestOnly: suggestOnly}
}

// openFileDoc gives a FileDocument the room of its file, adding its access
// to the room's (forge 35a-3).
func (s *service) openFileDoc(d collabservice.FileDocument, readOnly, suggestOnly bool, suggester func(features.ServiceArgs) bool) collabservice.OpenFileResponse {
	file := d.File()
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.byPath[file]
	if !ok {
		r = newRoom(s, features.NewTSID(), s.fileDoc(file, d.FileType()), d.Access)
		r.docKeys = map[string]bool{d.Key(): true}
		if suggester != nil {
			r.suggest(suggester)
		}
		s.rooms[r.id] = r
		s.byPath[file] = r
	} else if !r.docKeys[d.Key()] {
		if r.docKeys == nil {
			r.docKeys = map[string]bool{}
		}
		r.docKeys[d.Key()] = true
		r.allow(d.Access)
		if suggester != nil {
			r.suggest(suggester)
		}
	}
	return collabservice.OpenFileResponse{Common: features.OK(), FileID: r.id, ReadOnly: readOnly, SuggestOnly: suggestOnly}
}

// suggesterOf is how a document says who may suggest (35b-3), or nil: only
// a document of ProseMirror text takes suggestions.
func suggesterOf(d collabservice.Document) func(features.ServiceArgs) bool {
	sg, ok := d.(collabservice.Suggester)
	if !ok {
		return nil
	}
	if fd, isFile := d.(collabservice.FileDocument); isFile && fd.FileType() != "document" {
		return nil
	}
	return sg.SuggestOnly
}

// statFile checks that file exists and is a regular file.
func (s *service) statFile(sa features.ServiceArgs, file string) *features.ServiceResponse {
	info, err := os.Stat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return sa.Fail(http.StatusNotFound, log.Code("file_not_found").Errorf("%q does not exist", s.rel(file)))
	case err != nil:
		return sa.Fail(http.StatusInternalServerError, log.Wrap(err))
	case !info.Mode().IsRegular():
		return sa.Fail(http.StatusBadRequest, log.Code("not_a_file").Errorf("%q is not a file", s.rel(file)))
	}
	return nil
}
