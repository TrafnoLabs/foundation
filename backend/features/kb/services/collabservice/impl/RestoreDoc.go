package impl

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// RestoreDoc replaces a document file opened as a document of a kind with
// an earlier one (forge 35b-4): through the file's room's writer while
// someone has it open (editors/richtext/content.ts updates the shared
// fragment to it, so later edits by anyone stay theirs), else in the file,
// as RestoreDoc's caller, who must be able to write it. A rich-text
// document of another kind (forge 170j-7: a Nexus lesson's working copy)
// is restored the same way, through its room or, while none is open, by
// its own Save.
func (s *service) RestoreDoc(args collabservice.RestoreDocArgs) collabservice.RestoreDocResponse {
	sa := args.ServiceArgs
	fail := func(f *features.ServiceResponse) collabservice.RestoreDocResponse {
		return collabservice.RestoreDocResponse{Common: *f}
	}
	check := args.Expect != "" && len(args.Doc) == 0 // only whether it changed
	doc, err := prosemirror.Parse(args.Doc)
	if err != nil && !check {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("bad_document").Errorf("the version is not a document: %s", err)))
	}
	var kind collabservice.DocumentKind
	ok := false
	if s.kinds != nil {
		kind, ok = s.kinds(args.Kind)
	}
	if !ok {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("unknown_document_kind").Errorf("there is no document kind %q", args.Kind)))
	}
	d, failed := kind.Open(sa, args.Ref)
	if failed != nil {
		return fail(failed)
	}
	fd, isFile := d.(collabservice.FileDocument)
	if isFile && fd.FileType() != "document" {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("not_a_document").Errorf("%s cannot be restored", d.Name())))
	}
	readOnly, failed := d.Access(sa)
	if failed != nil {
		return fail(failed)
	}
	if readOnly {
		return fail(sa.Fail(http.StatusForbidden, log.Code("read_only").Errorf("you may read %s but not change it", d.Name())))
	}
	// The version's file as it is (its doc and what it keeps beside it), or
	// a bare doc in an envelope
	raw := args.Doc
	var envelope map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil || envelope["format"] == nil {
		docRaw, err := json.Marshal(doc)
		if err != nil {
			return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
		}
		raw, _ = json.Marshal(map[string]json.RawMessage{"format": json.RawMessage(`1`), "doc": docRaw})
	}
	if !isFile && args.Expect != "" {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("not_a_document").Errorf("%s is not a file, so it has no version to expect", d.Name())))
	}
	if !isFile {
		return s.restoreOther(sa, d, raw)
	}
	file := fd.File()

	s.mu.Lock()
	r := s.byPath[file]
	conflict := func() collabservice.RestoreDocResponse {
		s.mu.Unlock()
		return fail(sa.Fail(http.StatusConflict, log.Code("doc_changed").Errorf("%s changed meanwhile; try again", d.Name())))
	}
	// also when whoever typed has just gone: they may be back with it
	if args.Expect != "" && r != nil && r.unsaved() {
		return conflict()
	}
	if r != nil && r.empty() {
		delete(s.rooms, r.id)
		delete(s.byPath, file)
		r.drop()
		r = nil
	}
	if args.Expect != "" && !hasHash(file, args.Expect) {
		return conflict()
	}
	if check {
		s.mu.Unlock()
		return collabservice.RestoreDocResponse{Common: features.OK(), Live: r != nil}
	}
	if r == nil {
		// Holding the lock keeps a room from opening on it meanwhile
		defer s.mu.Unlock()
		if _, err := os.Stat(file); err != nil {
			return fail(sa.Fail(http.StatusNotFound, log.Code("file_not_found").Errorf("%s has no file", d.Name())))
		}
		by := []uint64{}
		if sa.Principal.Kind == features.PrincipalUser {
			by = append(by, sa.Principal.UserID)
		}
		if err := (fileDoc{svc: s, file: file, typ: "document"}).saveBy(sa, string(raw), by); err != nil {
			if ref, isRefusal := err.(refusal); isRefusal {
				return fail(&ref.ServiceResponse)
			}
			return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
		}
		return collabservice.RestoreDocResponse{Common: features.OK()}
	}
	s.mu.Unlock()
	return s.restoreLive(sa, d, r, raw)
}

// hasHash tells whether a file's SHA-256 is hash, in hex.
func hasHash(file, hash string) bool {
	raw, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]) == hash
}

// restoreOther restores a document of a kind that is not a file: through
// its room while it is open, else by its Save as the caller.
func (s *service) restoreOther(sa features.ServiceArgs, d collabservice.Document, raw json.RawMessage) collabservice.RestoreDocResponse {
	doc := otherDoc{d: d}
	s.mu.Lock()
	r := s.byPath[doc.key()]
	if r != nil && r.empty() {
		delete(s.rooms, r.id)
		delete(s.byPath, doc.key())
		r.drop()
		r = nil
	}
	if r == nil {
		// Holding the lock keeps a room from opening on it meanwhile
		defer s.mu.Unlock()
		if err := d.Save(sa, string(raw)); err != nil {
			return collabservice.RestoreDocResponse{Common: *sa.Fail(http.StatusConflict, log.Code("save_refused").Wrap(err))}
		}
		return collabservice.RestoreDocResponse{Common: features.OK()}
	}
	s.mu.Unlock()
	return s.restoreLive(sa, d, r, raw)
}

// restoreLive has the room's writer put raw in place of the document.
func (s *service) restoreLive(sa features.ServiceArgs, d collabservice.Document, r *room, raw json.RawMessage) collabservice.RestoreDocResponse {
	fail := func(f *features.ServiceResponse) collabservice.RestoreDocResponse {
		return collabservice.RestoreDocResponse{Common: *f}
	}
	id := strconv.FormatUint(features.NewTSID(), 10)
	done, ok := r.sendRestore(id, raw, sa.Principal)
	if !ok {
		return fail(sa.Fail(http.StatusConflict, log.Code("doc_opening").Errorf("%s is being opened; try again", d.Name())))
	}
	select {
	case ctl := <-done:
		if ctl.Code != http.StatusOK {
			return fail(sa.Fail(http.StatusConflict, log.Code("restore_failed").Errorf("%s", ctl.Message)))
		}
		return collabservice.RestoreDocResponse{Common: features.OK(), Live: true}
	case <-time.After(editTimeout):
	case <-sa.Context().Done():
	}
	r.forgetEdit(id)
	return fail(sa.Fail(http.StatusGatewayTimeout, log.Code("edit_timeout").Errorf("the editor that has %s open did not restore it", d.Name())))
}
