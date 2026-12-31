package impl

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// SuggestDoc applies suggestions to a document file opened as a document
// of a kind (forge 35b-5): through the file's room's writer while someone
// has it open, else to the file, as SuggestDoc's caller (prosemirror.Suggest).
func (s *service) SuggestDoc(args collabservice.SuggestDocArgs) collabservice.SuggestDocResponse {
	sa := args.ServiceArgs
	fail := func(f *features.ServiceResponse) collabservice.SuggestDocResponse {
		return collabservice.SuggestDocResponse{Common: *f}
	}
	if len(args.Edits) == 0 {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("no_edits").New("there are no edits")))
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
	if !isFile || fd.FileType() != "document" {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("not_a_document").Errorf("%s does not take suggestions", d.Name())))
	}
	readOnly, failed := d.Access(sa)
	if failed != nil {
		return fail(failed)
	}
	if readOnly {
		if sg := suggesterOf(d); sg == nil || !sg(sa) {
			return fail(sa.Fail(http.StatusForbidden, log.Code("read_only").Errorf("you may read %s but not suggest changes to it", d.Name())))
		}
	}
	file := fd.File()

	s.mu.Lock()
	r := s.byPath[file]
	if r != nil && r.empty() {
		delete(s.rooms, r.id)
		delete(s.byPath, file)
		r.drop()
		r = nil
	}
	if r == nil {
		// Holding the lock keeps a room from opening on it meanwhile
		defer s.mu.Unlock()
		raw, err := os.ReadFile(file)
		if err != nil {
			return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
		}
		direct := args.Direct && !readOnly
		next, err := suggestFile(raw, args.Edits, args.By, direct)
		if err != nil {
			return fail(sa.Fail(http.StatusConflict, log.Code("edit_failed").Errorf("%s", err)))
		}
		if err := s.fileDoc(file, "document").save(sa, string(next)); err != nil {
			if ref, isRefusal := err.(refusal); isRefusal {
				return fail(&ref.ServiceResponse)
			}
			return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
		}
		return collabservice.SuggestDocResponse{Common: features.OK(), Direct: direct}
	}
	s.mu.Unlock()

	id := strconv.FormatUint(features.NewTSID(), 10)
	done, ok := r.sendSuggest(id, args.Edits, args.By)
	if !ok {
		return fail(sa.Fail(http.StatusConflict, log.Code("doc_opening").Errorf("%s is being opened; try again", d.Name())))
	}
	select {
	case ctl := <-done:
		if ctl.Code != http.StatusOK {
			return fail(sa.Fail(http.StatusConflict, log.Code("edit_failed").Errorf("%s", ctl.Message)))
		}
		return collabservice.SuggestDocResponse{Common: features.OK(), Live: true}
	case <-time.After(editTimeout):
	case <-sa.Context().Done():
	}
	r.forgetEdit(id)
	return fail(sa.Fail(http.StatusGatewayTimeout, log.Code("edit_timeout").Errorf("the editor that has %s open did not apply the suggestions", d.Name())))
}

// suggestFile is a document file with edits suggested in its doc, what it
// keeps beside the doc (page setup, headers and footers) unchanged.
func suggestFile(raw []byte, edits []prosemirror.SuggestEdit, by prosemirror.SuggestedBy, direct bool) ([]byte, error) {
	doc, err := prosemirror.Parse(raw)
	if err != nil {
		return nil, err
	}
	next, err := prosemirror.Suggest(doc, edits, by)
	if err != nil {
		return nil, err
	}
	if direct {
		next = prosemirror.AcceptSuggestions(next, prosemirror.SuggestionsBy(by))
	}
	fields := map[string]json.RawMessage{}
	if json.Unmarshal(raw, &fields) != nil || fields["format"] == nil {
		fields = map[string]json.RawMessage{"format": json.RawMessage(`1`)}
	}
	if fields["doc"], err = json.Marshal(next); err != nil {
		return nil, err
	}
	return json.Marshal(fields)
}
