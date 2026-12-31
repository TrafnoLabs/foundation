package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// ErrTooLarge is a file over the records section's maxFileMB.
var ErrTooLarge = errors.New("the file is larger than the records section's maxFileMB")

// Upload keeps a file for an entity type's file fields, as the principal:
// whoever may create or change its records may upload. A record command
// then sets the reference it gives; it takes only a file its sender
// uploaded.
func Upload(args features.ServiceArgs, d Deps, entity, name, contentType string, content io.Reader) (records.FileRef, error) {
	if err := mayUpload(args, d, entity); err != nil {
		return records.FileRef{}, err
	}
	name, err := fileName(name)
	if err != nil {
		return records.FileRef{}, err
	}
	max := d.maxFile(args, entity)
	ref, err := d.Files.Put(args.Context(), args.Principal.TenantID, args.Principal.UserID, name, contentType, content, max)
	return ref, tooLarge(err, name, max)
}

// DropUpload deletes for good a file its principal uploaded and set on no
// record (forge 83b-4), such as one that was only read; one already gone is
// no error.
func DropUpload(args features.ServiceArgs, d Deps, id string) error {
	files, ok := d.Files.(interface {
		Delete(ctx context.Context, tenant uint64, id string) error
	})
	if !ok {
		return log.Code("files_unavailable").Errorf("files are not kept here")
	}
	p := args.Principal
	by, ok, err := d.Files.Uploader(args.Context(), p.TenantID, id)
	if err != nil || !ok {
		return err
	}
	if p.Kind != features.PrincipalUser || by != p.UserID {
		return log.Code("not_yours").Errorf("only who uploaded a file deletes it")
	}
	return files.Delete(args.Context(), p.TenantID, id)
}

// mayUpload tells whether the principal may keep a file for an entity
// type: whoever may create or change its records.
func mayUpload(args features.ServiceArgs, d Deps, entity string) error {
	if !live.ValidToken(entity) {
		return log.Code("bad_entity").Errorf("%q is not an entity type id", entity)
	}
	resource := records.Resource(args.Principal, entity)
	if !authz.Check(args.Context(), args.Principal, "record.create", resource).Allowed {
		if err := authz.Check(args.Context(), args.Principal, "record.update", resource).Err("record.update", resource); err != nil {
			return err
		}
	}
	if d.Files == nil {
		return log.Code("files_unavailable").Errorf("files are not kept here")
	}
	return nil
}

func fileName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 255 || strings.ContainsAny(name, "/\\") {
		return "", log.Code("bad_file_name").Errorf("%q is not a file name", name)
	}
	return name, nil
}

// maxFile is the largest file, in bytes, an upload for entity may be: the
// records section's, or what one of the type's file fields says it takes.
func (d Deps) maxFile(args features.ServiceArgs, entity string) int64 {
	mb := d.settings(args).MaxFileMB
	if d.Projections != nil {
		if e, problems := Entity(args, d.Projections, entity); problems == nil {
			mb = e.MaxFileMB(mb)
		}
	}
	return int64(mb) << 20
}

func tooLarge(err error, name string, max int64) error {
	if errors.Is(err, ErrTooLarge) {
		return log.Code("file_too_large").Errorf("%s is larger than %d MB", name, max>>20)
	}
	return err
}

// HeldBy names the record a file reference is held by, so that whoever may
// read that record may use the file (forge 07n question 3): a connector
// call's argument {id, …, heldBy: {entity, record, field}}.
type HeldBy struct {
	Entity string `json:"entity"`
	Record string `json:"record"`
	Field  string `json:"field"`
}

// HeldFiles are the ids of the file references in a connector call's args
// that name a record holding them (heldBy) which the principal may read:
// the record exists, the principal holds record.read on its type and its
// row rule shows it, and the field holds the file. The connector
// dispatcher vouches for them, so an adapter lets the caller use a file it
// did not upload, such as a draft's attachment sent by the outbox (forge
// 07n). A reference whose holder does not check out is left out, not
// refused: the adapter then refuses the file as it would anyway.
func HeldFiles(deps Deps) func(args features.ServiceArgs, callArgs json.RawMessage) ([]string, error) {
	return func(args features.ServiceArgs, callArgs json.RawMessage) ([]string, error) {
		var v any
		if len(callArgs) == 0 || json.Unmarshal(callArgs, &v) != nil {
			return nil, nil
		}
		type ref struct {
			id string
			by HeldBy
		}
		var refs []ref
		var walk func(x any)
		walk = func(x any) {
			switch t := x.(type) {
			case map[string]any:
				if id, _ := t["id"].(string); id != "" {
					if hb, ok := t["heldBy"].(map[string]any); ok {
						b, _ := json.Marshal(hb)
						var h HeldBy
						if json.Unmarshal(b, &h) == nil && h.Entity != "" && h.Record != "" && h.Field != "" {
							refs = append(refs, ref{id: id, by: h})
						}
					}
				}
				for _, y := range t {
					walk(y)
				}
			case []any:
				for _, y := range t {
					walk(y)
				}
			}
		}
		walk(v)
		var out []string
		seen := map[string]bool{}
		for _, r := range refs {
			if seen[r.id] {
				continue
			}
			resource := records.Resource(args.Principal, r.by.Entity)
			if !live.ValidToken(r.by.Entity) || !authz.Check(args.Context(), args.Principal, "record.read", resource).Allowed {
				continue
			}
			rec, _, err := Get(args, deps, r.by.Entity, r.by.Record)
			if err != nil || rec == nil {
				continue
			}
			e, problems := Entity(args, deps.Projections, r.by.Entity)
			if problems != nil {
				continue
			}
			f, _, ok := e.FieldByID(r.by.Field)
			if !ok || f.Hidden {
				continue
			}
			if slices.ContainsFunc(records.FilesOf(f, rec[f.ID]), func(x records.FileRef) bool { return x.ID == r.id }) {
				seen[r.id] = true
				out = append(out, r.id)
			}
		}
		return out, nil
	}
}

// FileOpener is a file store that also reads files (records/files' Store).
type FileOpener interface {
	Open(ctx context.Context, tenant uint64, id string) (io.ReadCloser, records.FileRef, bool, error)
}

// FileContent reads a file a record's field holds, as the principal, for a
// connector that takes a file's content (the File content node): the
// principal must read the record (row rule included) and the field must
// hold the file. A file that is missing, not held there or larger than max
// bytes gives a problem, not an error; ref is what is known of it.
func FileContent(args features.ServiceArgs, d Deps, entity, record, field, file string, max int64) (ref records.FileRef, body []byte, problem string, err error) {
	ref, r, problem, err := openHeld(args, d, entity, record, field, file, max)
	if err != nil || problem != "" {
		return ref, nil, problem, err
	}
	defer r.Close()
	body, err = io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return ref, nil, "", log.Wrap(err)
	}
	if int64(len(body)) > max {
		return ref, nil, tooLargeToRead(ref, max), nil
	}
	ref.Size = int64(len(body))
	return ref, body, "", nil
}

func tooLargeToRead(ref records.FileRef, max int64) string {
	return fmt.Sprintf("%s is larger than %d KB", ref.Name, max>>10)
}

// openHeld opens a file a record's field holds for whoever may read the
// record. The caller closes it.
func openHeld(args features.ServiceArgs, d Deps, entity, record, field, file string, max int64) (ref records.FileRef, content io.ReadCloser, problem string, err error) {
	if !live.ValidToken(entity) {
		return ref, nil, "", log.Code("bad_entity").Errorf("%q is not an entity type id", entity)
	}
	resource := records.Resource(args.Principal, entity)
	if err := authz.Check(args.Context(), args.Principal, "record.read", resource).Err("record.read", resource); err != nil {
		return ref, nil, "", err
	}
	rec, _, err := Get(args, d, entity, record)
	if err != nil {
		return ref, nil, "", err
	}
	if rec == nil {
		return ref, nil, "there is no record " + record, nil
	}
	e, problems := Entity(args, d.Projections, entity)
	if problems != nil {
		return ref, nil, "", log.Code("bad_entity").Errorf("%s: %s", entity, problems[0].Message)
	}
	f, _, ok := e.FieldByID(field)
	if !ok || f.Hidden {
		return ref, nil, "", log.Code("bad_field").Errorf("%s has no field %q", entity, field)
	}
	i := slices.IndexFunc(records.FilesOf(f, rec[f.ID]), func(x records.FileRef) bool { return x.ID == file })
	if i < 0 {
		return ref, nil, "the record does not hold file " + file, nil
	}
	ref = records.FilesOf(f, rec[f.ID])[i]
	if ref.Size > max {
		return ref, nil, tooLargeToRead(ref, max), nil
	}
	o, ok := d.Files.(FileOpener)
	if !ok {
		return ref, nil, "", log.Code("files_unavailable").Errorf("files are not read here")
	}
	r, stored, found, err := o.Open(args.Context(), args.Principal.TenantID, file)
	if err != nil {
		return ref, nil, "", log.Wrap(err)
	}
	if !found {
		return ref, nil, "file " + file + " is gone", nil
	}
	if stored.Name != "" {
		ref.Name, ref.ContentType = stored.Name, stored.ContentType
	}
	return ref, r, "", nil
}

// CopyFiles copies files a record holds into uploads of the principal's own,
// for another record's file field (forge 7r-1): the principal must read the
// record that holds them (its row rule included) and be able to write the
// entity type they go to. A file that cannot be copied is left out, with why.
// One is as large as the type it goes to takes, and is never held in memory.
func CopyFiles(args features.ServiceArgs, d Deps, from HeldBy, ids []string, entity string) (copied []records.FileRef, problems []string, err error) {
	return CopyFilesTo(args, args, d, from, ids, entity)
}

// CopyFilesTo is CopyFiles into another tenant of the same person's (forge
// 79c-3): read as args, kept as to. What was copied before an error is given
// with it, for the caller to drop.
func CopyFilesTo(args, to features.ServiceArgs, d Deps, from HeldBy, ids []string, entity string) (copied []records.FileRef, problems []string, err error) {
	max := d.maxFile(to, entity)
	for _, id := range ids {
		ref, r, problem, err := openHeld(args, d, from.Entity, from.Record, from.Field, id, max)
		if err != nil {
			return copied, nil, err
		}
		if problem != "" {
			problems = append(problems, problem)
			continue
		}
		ref, err = Upload(to, d, entity, ref.Name, ref.ContentType, r)
		r.Close()
		if err != nil {
			return copied, nil, err
		}
		copied = append(copied, ref)
	}
	return copied, problems, nil
}

// DropKept deletes for good files that a record of an app's own entity type
// held and holds no more (forge 63c-5a), such as the recording of a deleted
// call: a file otherwise stays in the store after its record. Only the app
// that defines the type may, only for files an app kept (never a person's
// upload), and one the record still holds is refused. Those already gone
// are no error. It gives how many were deleted.
func DropKept(args features.ServiceArgs, d Deps, entity, record string, ids []string) (int, error) {
	e, problems := Entity(args, d.Projections, entity)
	if problems != nil {
		return 0, log.Code("entity_not_found").Errorf("%s", problems[0].Message)
	}
	p := args.Principal
	if p.Kind != features.PrincipalApp || e.Owner != "app:"+p.App {
		return 0, log.Code("not_the_app").With("status", http.StatusForbidden).Errorf("only the app that defines %s deletes its files", entity)
	}
	files, ok := d.Files.(interface {
		Delete(ctx context.Context, tenant uint64, id string) error
	})
	if !ok {
		return 0, log.Code("files_unavailable").Errorf("files are not kept here")
	}
	v, there, err := d.Projections.Get(args.Context(), p.TenantID, Projector, Key(entity, record))
	if err != nil {
		return 0, err
	}
	var now Record
	if there && v.Value != nil {
		if err := json.Unmarshal(v.Value, &now); err != nil {
			return 0, err
		}
	}
	n := 0
	for _, id := range ids {
		for _, f := range e.Visible() {
			if item, _ := records.ItemOf(f); f.Type != "file" && item.Type != "file" {
				continue
			}
			if slices.ContainsFunc(records.FilesOf(f, now[f.ID]), func(r records.FileRef) bool { return r.ID == id }) {
				return n, log.Code("still_held").Errorf("the record still holds the file: take it off first")
			}
		}
		by, there, err := d.Files.Uploader(args.Context(), p.TenantID, id)
		if err != nil {
			return n, err
		}
		if !there {
			continue
		}
		if by != 0 {
			return n, log.Code("not_yours").Errorf("a person uploaded the file, so the app does not delete it")
		}
		if err := files.Delete(args.Context(), p.TenantID, id); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
